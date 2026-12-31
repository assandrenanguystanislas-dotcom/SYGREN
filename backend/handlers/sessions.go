package handlers

import (
        "encoding/json"
        "fmt"
        "log"
        "net/http"
        "strings"
        "time"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"

        "github.com/go-chi/chi/v5"
)

// === Sessions de saisie mensuelles (cahier des charges §3 Module 2) ===
//
// Approche A — 1 session par ÉCOLE (pas par classe).
// Toutes les classes actives de l'école participent à la session, sauf celles
// exemptées via la table SessionExemption (par class_id précis ou par niveau
// CP/CE/CM). Cela évite de créer 6 sessions par évaluation (une par classe)
// et centralise le cycle de vie au niveau de l'école.
//
// Cycle de vie complet d'une session :
//
//   draft ──open──► open ──close──► closed ──validate──► validated ──archive──► archived
//     │                  │
//     └──cancel──► cancelled
//                   ▲
//                   └── (cancel autorisé depuis draft librement, depuis open si
//                        0 note saisie — sinon suppression explicite des notes
//                        avec delete_grades=true dans le payload d'annulation)
//
// Statuts terminaux (lecture seule) :
//   - cancelled : session annulée. Les notes sont supprimées au moment de
//     l'annulation. Conservée pour l'audit (qui/quand/pourquoi).
//   - archived  : session validée puis archivée. Les notes sont CONSERVÉES et
//     restent utilisées par le bilan annuel élève + la comparaison inter-annuelle.
//     Masquée de l'UI active par défaut (include_archived=false sur ListSessions).
//     L'archivage peut être manuel (ArchiveSession) ou automatique (cron de
//     fin d'année scolaire dans main.go).
//
// RBAC :
//   - admin, director : peuvent ouvrir/fermer/valider/annuler/archiver les
//     sessions de leur périmètre (director = son école uniquement)
//   - teacher : peut consulter les sessions de son école + saisir si statut=open
//   - inspector : lecture seule

// SessionWithDetails — session enrichie
type SessionWithDetails struct {
        models.EvaluationSession
        SchoolName     string  `json:"school_name,omitempty"`
        ClassCount     int64   `json:"class_count"`
        StudentCount   int64   `json:"student_count"`
        SubjectCount   int64   `json:"subject_count"`
        GradedCount    int64   `json:"graded_count"`
        DraftCount     int64   `json:"draft_count"`
        CompletionRate float64 `json:"completion_rate"`
        ExemptionCount int64   `json:"exemption_count"`
}

// ListSessions returns sessions filtered by user scope.
// Avec l'Approche A, les sessions sont rattachées à une école (school_id).
// Le filtrage par périmètre se fait via JOIN schools (pour l'IEP) ou directement
// par school_id (pour le director/teacher).
const globalExamBlancCond = "(evaluation_sessions.school_id = '' AND evaluation_sessions.eval_type = 'exam_blanc' AND evaluation_sessions.cancelled_at IS NULL)"

func ListSessions(w http.ResponseWriter, r *http.Request) {
        role := ctxRole(r)
        // NB : PAS de JOIN schools au niveau global — les sessions EXAMEN BLANC
        // GLOBALES (« une seule session concerne tous les centres donc toutes
        // les écoles ») ne portent PAS de school_id. Le JOIN n'est ajouté que
        // pour le conseiller (filtrage par secteur via schools.sector_id).
        query := database.DB.Model(&models.EvaluationSession{})

        // global=1 : UNIQUEMENT les sessions Examen Blanc globales (une seule
        // session pour tous les centres) — utilisées par la saisie des notes
        // (sélection de la session sans choisir d'école) et le formulaire de
        // création (avertissement anti-doublon).
        if r.URL.Query().Get("global") == "1" {
                query = query.Where(globalExamBlancCond)
                if role == "teacher" {
                        // L'enseignant ne saisit pas les examens blancs (chef de
                        // centre / directeur uniquement) — liste vide.
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "count": 0})
                        return
                }
        }

        switch role {
        case "director":
                schoolID := ctxSchoolID(r)
                if schoolID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "count": 0})
                        return
                }
                // Saisie des notes du CHEF DE CENTRE : filtre explicite sur une
                // autre école du MÊME centre d'examen (module Écoles) → sessions
                // EXAMEN BLANC de cette école (« toutes les écoles de ce centre
                // s'affichent pour la saisie des notes »). Les compositions
                // restent dans le périmètre de chaque école ; sans filtre
                // explicite (ou école hors centre), comportement historique.
                // Dans les DEUX cas, la session Examen Blanc GLOBALE (unique)
                // est toujours visible : elle concerne toutes les écoles.
                if req := r.URL.Query().Get("school_id"); req != "" && req != schoolID {
                        if sameExamCenter(schoolID, req) {
                                // Même centre d'examen : sessions EXAMEN BLANC de
                                // cette école + session globale (elle concerne
                                // toutes les écoles du centre).
                                query = query.Where(
                                        "(evaluation_sessions.school_id = ? AND evaluation_sessions.eval_type = ?) OR "+globalExamBlancCond,
                                        req, "exam_blanc")
                        } else {
                                // Hors périmètre (école d'un autre centre ou hors
                                // centre) : intersection vide — rien n'est élargi
                                // (comportement historique conservé).
                                query = query.Where("evaluation_sessions.school_id = ?", schoolID)
                                query = query.Where("evaluation_sessions.school_id = ?", req)
                        }
                } else {
                        query = query.Where(
                                "(evaluation_sessions.school_id = ? OR "+globalExamBlancCond+")", schoolID)
                }
        case models.RoleConseiller:
                // v6 (session 34) — le conseiller consulte les sessions des
                // écoles de SON secteur (JOIN schools : filtre sur
                // schools.sector_id). Aucun secteur → liste vide. Les sessions
                // globales (sans école) restent hors de son périmètre.
                sectorID := conseillerSectorID(r)
                if sectorID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "count": 0})
                        return
                }
                query = query.Joins("JOIN schools ON schools.id = evaluation_sessions.school_id").
                        Where("schools.sector_id = ?", sectorID)
        case "teacher":
                // L'enseignant voit les sessions de son école (les examens
                // blancs globaux sont saisis par le chef de centre / directeur)
                schoolID := ctxSchoolID(r)
                if schoolID == "" {
                        // Pas de school_id dans le JWT : fallback via une classe enseignée
                        userID := ctxUserID(r)
                        var cls models.Class
                        if err := database.DB.First(&cls, "teacher_id = ?", userID).Error; err != nil {
                                jsonResponse(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "count": 0})
                                return
                        }
                        schoolID = cls.SchoolID
                }
                query = query.Where("evaluation_sessions.school_id = ?", schoolID)
        case models.RoleCenterPresident:
                // Examens blancs par CENTRE — le président connecté par CODE
                // voit les sessions exam_blanc du groupe (année + numéro) de
                // SON code : la session GLOBALE (elle concerne toutes les
                // écoles) + les sessions par école des écoles de SON centre
                // (compatibilité historique). Aucun autre type de session.
                code := ctxExamCode(r)
                centerID := ctxCenterID(r)
                if code == nil || centerID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "count": 0})
                        return
                }
                groupCond := "(evaluation_sessions.eval_type = ? AND evaluation_sessions.year = ? AND evaluation_sessions.eval_number = ?)"
                if req := r.URL.Query().Get("school_id"); req != "" {
                        // École choisie dans la grille de saisie : sessions
                        // exam_blanc de CETTE école (si elle appartient au
                        // centre) + session globale (elle la concerne aussi).
                        query = query.Where(
                                "(("+globalExamBlancCond+" AND evaluation_sessions.year = ? AND evaluation_sessions.eval_number = ?) OR ("+
                                        groupCond+" AND evaluation_sessions.school_id = ?))",
                                code.SessionYear, code.EvalNumber,
                                "exam_blanc", code.SessionYear, code.EvalNumber, req)
                } else {
                        query = query.Where(
                                "(("+globalExamBlancCond+" AND evaluation_sessions.year = ? AND evaluation_sessions.eval_number = ?) OR ("+
                                        groupCond+" AND evaluation_sessions.school_id IN ?))",
                                code.SessionYear, code.EvalNumber,
                                "exam_blanc", code.SessionYear, code.EvalNumber, centerSchoolIDs(centerID))
                }
        default:
                // admin/inspector : toutes les sessions. Avec un filtre école
                // explicite, la session Examen Blanc GLOBALE reste visible
                // (elle concerne aussi cette école).
                if v := r.URL.Query().Get("school_id"); v != "" {
                        query = query.Where(
                                "(evaluation_sessions.school_id = ? OR "+globalExamBlancCond+")", v)
                }
        }

        // Filtres optionnels : année, mois, école
        if v := r.URL.Query().Get("year"); v != "" {
                query = query.Where("evaluation_sessions.year = ?", v)
        }
        if v := r.URL.Query().Get("month"); v != "" {
                query = query.Where("evaluation_sessions.month = ?", v)
        }
        if v := r.URL.Query().Get("school_id"); v != "" && role != "admin" && role != "inspector" && role != "director" && role != models.RoleCenterPresident {
                // NB : pour admin/inspector, le filtre école a déjà été appliqué
                // dans le switch (avec conservation des sessions globales) ; le
                // directeur idem (périmètre + sessions globales dans le switch) ;
                // le président de centre idem (sessions globales de son code).
                query = query.Where("evaluation_sessions.school_id = ?", v)
        }

        // Filtres de vue : view=active|validated|archived|all
        //   - view=active (défaut) : draft + open + closed (sessions en cours de travail)
        //   - view=validated : validated uniquement (sessions finalisées)
        //   - view=archived : archived uniquement (historique)
        //   - view=all : AUCUN filtre de statut (draft+open+closed+validated+archived+cancelled) —
        //     utilisé par le formulaire de création pour l'avertissement anti-doublon : le
        //     contrôle d'unicité de CreateSession/BulkCreateSessions compte TOUTES les sessions
        //     (tous statuts), l'avertissement doit donc refléter exactement ce périmètre.
        //   - Sans view : rétrocompatibilité (draft+open+closed+validated, sans archived/cancelled)
        view := r.URL.Query().Get("view")
        switch view {
        case "active":
                query = query.Where("evaluation_sessions.status IN ?", []string{"draft", "open", "closed"})
        case "validated":
                query = query.Where("evaluation_sessions.status = ?", "validated")
        case "archived":
                query = query.Where("evaluation_sessions.status = ?", "archived")
        case "all":
                // aucun filtre — miroir exact du contrôle d'unicité (avertissement anti-doublon)
        default:
                query = query.Where("evaluation_sessions.status != ?", "archived")
                query = query.Where("evaluation_sessions.status != ?", "cancelled")
        }

        var sessions []models.EvaluationSession
        if err := query.Order("evaluation_sessions.year DESC, evaluation_sessions.month DESC").Find(&sessions).Error; err != nil {
                middleware.JSONError(w, "erreur récupération sessions", http.StatusInternalServerError)
                return
        }

        result := make([]SessionWithDetails, 0, len(sessions))
        for _, s := range sessions {
                var d SessionWithDetails
                d.EvaluationSession = s
                // Session EXAMEN BLANC GLOBALE (school_id vide — « une seule
                // session concerne tous les centres donc toutes les écoles ») :
                // pas d'école rattachée ; les élèves attendus sont ceux des
                // écoles des centres OUVERTS dans la session (CM2).
                if s.SchoolID == "" {
                        d.SchoolName = "Session globale — tous les centres"
                        schoolIDs := openedCenterSchoolIDs(s.ID)
                        if len(schoolIDs) > 0 {
                                database.DB.Model(&models.Class{}).
                                        Where("school_id IN ? AND active = ?", schoolIDs, true).
                                        Count(&d.ClassCount)
                                database.DB.Model(&models.Student{}).
                                        Joins("JOIN classes ON classes.id = students.class_id").
                                        Where("classes.school_id IN ? AND classes.active = ?", schoolIDs, true).
                                        Count(&d.StudentCount)
                        }
                        database.DB.Model(&models.Subject{}).Count(&d.SubjectCount)
                        database.DB.Model(&models.Grade{}).Where("session_id = ?", s.ID).Count(&d.GradedCount)
                        database.DB.Model(&models.Grade{}).Where("session_id = ? AND is_draft = true", s.ID).Count(&d.DraftCount)
                        database.DB.Model(&models.SessionExemption{}).Where("session_id = ?", s.ID).Count(&d.ExemptionCount)
                        expected := d.StudentCount * d.SubjectCount
                        if expected > 0 {
                                d.CompletionRate = float64(d.GradedCount) / float64(expected) * 100
                        }
                        result = append(result, d)
                        continue
                }
                // Détails de l'école
                var school models.School
                if err := database.DB.First(&school, "id = ?", s.SchoolID).Error; err == nil {
                        d.SchoolName = school.Name
                }
                // Classes actives de l'école
                var classCount, studentCount int64
                database.DB.Model(&models.Class{}).
                        Where("school_id = ? AND active = ?", s.SchoolID, true).Count(&classCount)
                d.ClassCount = classCount
                // Élèves de l'école (via JOIN classes)
                database.DB.Model(&models.Student{}).
                        Joins("JOIN classes ON classes.id = students.class_id").
                        Where("classes.school_id = ? AND classes.active = ?", s.SchoolID, true).
                        Count(&studentCount)
                d.StudentCount = studentCount
                // Comptages
                database.DB.Model(&models.Subject{}).Count(&d.SubjectCount)
                database.DB.Model(&models.Grade{}).Where("session_id = ?", s.ID).Count(&d.GradedCount)
                database.DB.Model(&models.Grade{}).Where("session_id = ? AND is_draft = true", s.ID).Count(&d.DraftCount)
                database.DB.Model(&models.SessionExemption{}).Where("session_id = ?", s.ID).Count(&d.ExemptionCount)

                // Taux de complétion
                expected := d.StudentCount * d.SubjectCount
                if expected > 0 {
                        d.CompletionRate = float64(d.GradedCount) / float64(expected) * 100
                }
                result = append(result, d)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "sessions": result,
                "count":    len(result),
        })
}

// CreateSessionRequest — payload pour créer une session
// Avec l'Approche A, SchoolID remplace ClassID : une session couvre toute
// l'école (les classes CP1, CP2, CE1, CE2, CM1, CM2 participent toutes, sauf
// exemptions explicites via SessionExemption).
type CreateSessionRequest struct {
        SchoolID   string `json:"school_id"`
        Month      int    `json:"month"`
        Year       int    `json:"year"`
        Status     string `json:"status"`
        EvalType   string `json:"eval_type"`
        EvalNumber int    `json:"eval_number"`
        OpenAt     string `json:"open_at"`  // ISO 8601 : "2026-01-15T08:00:00Z"
        CloseAt    string `json:"close_at"` // ISO 8601
        AutoOpen   bool   `json:"auto_open"`
        // === Examens blancs — chef de centre (optionnel à la création) ===
        // Le formulaire complet reste disponible AVANT la saisie des notes
        // (PUT /api/sessions/{id}/chef-centre) ; ces champs permettent de
        // pré-renseigner l'identité dès la création de la session.
        ChefCentreName string `json:"chef_centre_name"`
        ExamCenterID   string `json:"exam_center_id"`
}

// CreateSession creates a new evaluation session for a school.
// RBAC :
//   - admin : toutes les écoles
//   - director : uniquement son école
//   - inspector/teacher : pas de création (403)
//
// EXAMEN BLANC — SESSION GLOBALE (« chaque école ne doit pas avoir sa session
// en ce qui concerne les examens blancs. Une seule session concerne tous les
// centres donc toutes les écoles ») : l'Examen Blanc est créé SANS école
// (school_id = '' — school_id éventuellement fourni ignoré). Unicité globale
// par (année, type, numéro) — une seule session pour tous les centres ; le
// chef de centre ouvre ensuite son centre dans la saisie des notes
// (POST /api/sessions/{id}/open-center) pour enclencher ses écoles.
func CreateSession(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        var req CreateSessionRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.EvalType == "" {
                req.EvalType = "composition"
        }
        if req.EvalType != "composition" && req.EvalType != "exam_blanc" && req.EvalType != "composition_passage" {
                middleware.JSONError(w, "eval_type invalide (composition|exam_blanc|composition_passage)", http.StatusBadRequest)
                return
        }
        // Examen Blanc : session GLOBALE — aucune école n'est rattachée
        // (« chaque école ne doit pas avoir sa session »).
        if req.EvalType == "exam_blanc" {
                req.SchoolID = ""
        }
        if req.Month < 1 || req.Month > 12 || req.Year < 2020 {
                middleware.JSONError(w, "month (1-12) et year requis", http.StatusBadRequest)
                return
        }
        if req.SchoolID == "" && req.EvalType != "exam_blanc" {
                // Seule la session Examen Blanc GLOBALE se crée sans école.
                middleware.JSONError(w, "school_id, month (1-12) et year requis", http.StatusBadRequest)
                return
        }
        if req.EvalNumber < 1 {
                req.EvalNumber = 1
        }
        if req.OpenAt == "" || req.CloseAt == "" {
                middleware.JSONError(w, "open_at et close_at sont obligatoires (format ISO 8601)", http.StatusBadRequest)
                return
        }
        openAt, err := time.Parse(time.RFC3339, req.OpenAt)
        if err != nil {
                middleware.JSONError(w, "open_at invalide (format ISO 8601 attendu, ex: 2026-01-15T08:00:00Z)", http.StatusBadRequest)
                return
        }
        closeAt, err := time.Parse(time.RFC3339, req.CloseAt)
        if err != nil {
                middleware.JSONError(w, "close_at invalide (format ISO 8601 attendu)", http.StatusBadRequest)
                return
        }
        if !closeAt.After(openAt) {
                middleware.JSONError(w, "close_at doit être après open_at", http.StatusBadRequest)
                return
        }

        // Vérifier que l'école existe (sessions rattachées à une école — la
        // session Examen Blanc GLOBALE n'a pas d'école)
        if req.EvalType != "exam_blanc" {
                var school models.School
                if err := database.DB.First(&school, "id = ?", req.SchoolID).Error; err != nil {
                        middleware.JSONError(w, "école introuvable", http.StatusBadRequest)
                        return
                }
        }

        // RBAC : director ne peut créer que pour son école (la session Examen
        // Blanc globale peut être créée par l'admin OU un directeur — elle est
        // unique, l'unicité ci-dessous empêche les doublons)
        role := ctxRole(r)
        if role == "director" && req.EvalType != "exam_blanc" {
                if ctxSchoolID(r) == "" || req.SchoolID != ctxSchoolID(r) {
                        middleware.JSONError(w, "vous ne pouvez créer des sessions que pour votre école", http.StatusForbidden)
                        return
                }
        }
        if role != "admin" && role != "director" {
                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                return
        }

        // Unicité : 1 session par (école, année, type, numéro) — la session
        // Examen Blanc est GLOBALE : unicité par (année, type, numéro) sans
        // école, UNE seule session pour tous les centres/toutes les écoles.
        var count int64
        database.DB.Model(&models.EvaluationSession{}).
                Where("school_id = ? AND year = ? AND eval_type = ? AND eval_number = ?",
                        req.SchoolID, req.Year, req.EvalType, req.EvalNumber).
                Count(&count)
        if count > 0 {
                if req.EvalType == "exam_blanc" {
                        middleware.JSONError(w, fmt.Sprintf("la session %s N°%d %d existe déjà — UNE SEULE session Examen Blanc pour tous les centres : ouvrez votre centre dans la saisie des notes",
                                evalTypeLabel(req.EvalType), req.EvalNumber, req.Year), http.StatusConflict)
                        return
                }
                middleware.JSONError(w, fmt.Sprintf("une session %s N°%d existe déjà pour cette école/année",
                        evalTypeLabel(req.EvalType), req.EvalNumber), http.StatusConflict)
                return
        }

        // Statut : si AutoOpen et openAt dans le futur → draft, sinon open
        status := "open"
        if req.AutoOpen && openAt.After(time.Now()) {
                status = "draft"
        }
        if req.Status != "" {
                status = req.Status
        }

        // Chef de centre (examens blancs uniquement) : identité pré-renseignée
        // à la création ; le centre doit exister.
        chefName := strings.TrimSpace(req.ChefCentreName)
        if chefName != "" && req.EvalType != "exam_blanc" {
                middleware.JSONError(w, "chef_centre_name : réservé aux sessions Examen Blanc", http.StatusBadRequest)
                return
        }
        var centerID *string
        if req.ExamCenterID != "" {
                if req.EvalType != "exam_blanc" {
                        middleware.JSONError(w, "exam_center_id : réservé aux sessions Examen Blanc", http.StatusBadRequest)
                        return
                }
                var center models.ExamCenter
                if err := database.DB.First(&center, "id = ?", req.ExamCenterID).Error; err != nil {
                        middleware.JSONError(w, "centre d'examen introuvable", http.StatusBadRequest)
                        return
                }
                centerID = &req.ExamCenterID
        }

        session := models.EvaluationSession{
                SchoolID:       req.SchoolID,
                Month:          req.Month,
                Year:           req.Year,
                Status:         status,
                EvalType:       req.EvalType,
                EvalNumber:     req.EvalNumber,
                OpenAt:         &openAt,
                CloseAt:        &closeAt,
                AutoOpen:       req.AutoOpen,
                ChefCentreName: chefName,
                ExamCenterID:   centerID,
        }
        if err := database.DB.Create(&session).Error; err != nil {
                middleware.JSONError(w, "erreur création session", http.StatusInternalServerError)
                return
        }

        // Plan d'action IEPP : toute composition active entre automatiquement
        // dans le plan (les brouillons y entreront à leur publication).
        pdaAutoSubscribeSession(&session)

        // Examen Blanc GLOBALE : PAS d'exemptation ici (aucune école rattachée).
        // L'ouverture d'un centre (OpenExamCenter) exemptera automatiquement
        // les classes non-CM2 de TOUTES les écoles du centre ouvert.

        jsonResponse(w, http.StatusCreated, session)
}

// exemptNonCm2Classes — Examen Blanc : exemptation automatique de TOUTES les
// classes actives de l'école dont le nom n'est pas « CM2 » (CP1, CP2, CE1,
// CE2, CM1).
//
// L'exemption est enregistrée PAR CLASSE (ClassID) — le champ Level reste
// VOLONTAIREMENT nil : le CM2 porte le même niveau « CM » que le CM1, et une
// exemption par niveau « CM » frapperait AUSSI les classes CM2
// (isExemptedList ne compare que le niveau) — plus aucune note CM2 ne pouvait
// être saisie sur un examen blanc (constaté en production :
// skipped_exempted=15/15). Le ciblage par NOM (« CM2 ») reste la règle : les
// classes CM2 de la base s'appellent toutes « CM2 », niveau « CM ».
func exemptNonCm2Classes(sessionID, schoolID string) int64 {
        var classes []models.Class
        database.DB.Where("school_id = ? AND active = ? AND name != ?", schoolID, true, "CM2").Find(&classes)
        count := int64(0)
        for _, c := range classes {
                exemption := models.SessionExemption{
                        SessionID: sessionID,
                        ClassID:   &c.ID,
                        Level:     nil, // PAR CLASSE — jamais par niveau (voir ci-dessus)
                        Reason:    "Examen Blanc réservé au CM2 — classe non concernée",
                }
                if err := database.DB.Create(&exemption).Error; err == nil {
                        count++
                }
        }
        if count > 0 {
                log.Printf("[SESSION] Examen Blanc : %d classe(s) exemptée(s) automatiquement (CP1-CM1) — par classe, niveau nil", count)
        }
        return count
}

// ExtendSessionRequest — payload pour prolonger une session
type ExtendSessionRequest struct {
        NewCloseAt string `json:"new_close_at"` // ISO 8601
}

// ExtendSession prolonge la date de clôture d'une session.
// RBAC : admin + director (son école uniquement).
// Avec l'Approche A, la vérification se fait directement sur session.SchoolID
// (pas de lookup classe intermédiaire).
func ExtendSession(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        id := chi.URLParam(r, "id")
        var req ExtendSessionRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        newCloseAt, err := time.Parse(time.RFC3339, req.NewCloseAt)
        if err != nil {
                middleware.JSONError(w, "new_close_at invalide (format ISO 8601)", http.StatusBadRequest)
                return
        }

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }

        // RBAC : director ne peut prolonger que les sessions de son école
        role := ctxRole(r)
        if role == "director" {
                schoolID := ctxSchoolID(r)
                if schoolID == "" || session.SchoolID != schoolID {
                        middleware.JSONError(w, "accès refusé : vous ne pouvez prolonger que les sessions de votre école", http.StatusForbidden)
                        return
                }
        }

        // Validation : la nouvelle date doit être dans le futur ET après l'actuelle
        if !newCloseAt.After(time.Now()) {
                middleware.JSONError(w, "la nouvelle date de clôture doit être dans le futur", http.StatusBadRequest)
                return
        }
        if session.CloseAt != nil && !newCloseAt.After(*session.CloseAt) {
                middleware.JSONError(w, "la nouvelle date doit être après la date de clôture actuelle", http.StatusBadRequest)
                return
        }

        session.CloseAt = &newCloseAt
        session.UpdatedAt = time.Now()
        if err := database.DB.Save(&session).Error; err != nil {
                middleware.JSONError(w, "erreur mise à jour", http.StatusInternalServerError)
                return
        }
        jsonResponse(w, http.StatusOK, session)
}

// ChefCentreRequest — payload du formulaire « Chef de centre » affiché AVANT
// la saisie des notes d'un EXAMEN BLANC. Le chef de centre écrit son nom et
// choisit son centre d'examen parmi les centres de l'IEP.
type ChefCentreRequest struct {
        ChefCentreName string `json:"chef_centre_name"` // nom & prénoms du chef de centre
        ExamCenterID   string `json:"exam_center_id"`   // centre d'examen choisi ("" = aucun)
}

// UpdateChefCentre — PUT /api/sessions/{id}/chef-centre
//
// Enregistre l'identité du chef de centre d'une session EXAMEN BLANC :
//   - son nom & prénoms (obligatoire) ;
//   - son centre d'examen (facultatif — doit exister).
//
// Le nom enregistré s'affiche AUTOMATIQUEMENT dans la case des signatures
// dédiée aux directeurs d'école des documents du module Résultats (synthèses
// et relevés de notes de cette session) — voir synthese.go / reports.go.
//
// RBAC (même convention que la saisie des notes) :
//   - admin : toutes les sessions ;
//   - director : uniquement les sessions de SON école ;
//   - teacher : uniquement les sessions de SON école (il saisit les notes) ;
//   - inspector/conseiller/parent : 403.
//
// Statuts : refusé au-delà de closed (validated/archived = documents figés,
// cancelled = session morte). Le formulaire est destiné à la phase AVANT la
// saisie (draft/open), il reste néanmoins corrigeable tant que la session
// n'est pas validée.
func UpdateChefCentre(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        var req ChefCentreRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        chefName := strings.TrimSpace(req.ChefCentreName)
        if chefName == "" {
                middleware.JSONError(w, "le nom & prénoms du chef de centre sont obligatoires", http.StatusBadRequest)
                return
        }
        if len(chefName) > 120 {
                middleware.JSONError(w, "le nom du chef de centre est trop long (120 caractères max)", http.StatusBadRequest)
                return
        }

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }
        if session.EvalType != "exam_blanc" {
                middleware.JSONError(w, "le chef de centre concerne uniquement les sessions Examen Blanc", http.StatusConflict)
                return
        }
        // Session Examen Blanc GLOBALE (une seule pour tous les centres) : le
        // chef de centre n'est PAS une propriété de la session — il est
        // enregistré par l'OUVERTURE de son centre (POST open-center), avec un
        // chef commun à toutes les écoles du centre ouvert.
        if session.SchoolID == "" {
                middleware.JSONError(w, "session Examen Blanc globale : ouvrez votre centre dans la saisie des notes (choix du centre + nom du chef de centre)", http.StatusConflict)
                return
        }
        switch session.Status {
        case "draft", "open", "closed":
                // OK — phase de travail
        default:
                middleware.JSONError(w, "session "+session.Status+" : l'identité du chef de centre n'est plus modifiable", http.StatusConflict)
                return
        }

        // RBAC
        role := ctxRole(r)
        switch role {
        case "admin":
                // tout
        case "director", "teacher":
                schoolID := ctxSchoolID(r)
                if schoolID == "" || session.SchoolID != schoolID {
                        middleware.JSONError(w, "accès refusé : vous ne pouvez renseigner le chef de centre que pour les sessions de votre école", http.StatusForbidden)
                        return
                }
        default:
                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                return
        }

        // Centre d'examen : doit exister ("" = aucun centre)
        var centerID *string
        if req.ExamCenterID != "" {
                var center models.ExamCenter
                if err := database.DB.First(&center, "id = ?", req.ExamCenterID).Error; err != nil {
                        middleware.JSONError(w, "centre d'examen introuvable", http.StatusBadRequest)
                        return
                }
                centerID = &req.ExamCenterID
        }

        session.ChefCentreName = chefName
        session.ExamCenterID = centerID
        session.UpdatedAt = time.Now()
        if err := database.DB.Save(&session).Error; err != nil {
                middleware.JSONError(w, "erreur enregistrement du chef de centre", http.StatusInternalServerError)
                return
        }

        // Le chef de centre est une propriété du CENTRE : « son nom est inscrit
        // sur tous les relevés de ce centre ». Le nom désigné ici est mémorisé
        // sur exam_centers.chef_centre_name — TOUTES les écoles rattachées à ce
        // centre (module Écoles, schools.exam_center_id) afficheront son nom
        // dans la case « Le Directeur » de leurs relevés et synthèses d'examen
        // blanc, même les sessions créées ensuite ou celles d'autres écoles du
        // centre (voir examBlancDirectorName).
        if centerID != nil && *centerID != "" {
                if err := database.DB.Model(&models.ExamCenter{}).
                        Where("id = ?", *centerID).
                        Update("chef_centre_name", chefName).Error; err != nil {
                        middleware.JSONError(w, "erreur enregistrement du chef au niveau du centre", http.StatusInternalServerError)
                        return
                }
                log.Printf("[SESSION] Chef de centre propagé au CENTRE %s : %s", *centerID, chefName)
        }

        log.Printf("[SESSION] Chef de centre enregistré : %s — session %s (%s N°%d %d)",
                chefName, session.ID, evalTypeLabel(session.EvalType), session.EvalNumber, session.Year)
        jsonResponse(w, http.StatusOK, session)
}

// OpenCenterRequest — payload de l'OUVERTURE d'un centre d'examen dans une
// session Examen Blanc GLOBALE (« l'ouverture d'un centre enclenche toutes
// les écoles d'un centre avec un chef de centre commun à toutes les écoles
// de ce centre »).
type OpenCenterRequest struct {
        ExamCenterID   string `json:"exam_center_id"`   // centre à ouvrir (obligatoire)
        ChefCentreName string `json:"chef_centre_name"` // nom & prénoms du chef (obligatoire)
}

// OpenExamCenter — POST /api/sessions/{id}/open-center
//
// Le chef de centre choisit son centre et écrit son nom : l'ouverture
//   - enregistre la participation (session_exam_centers, unique par
//     session+centre — ré-ouvrir corrige simplement le nom du chef) ;
//   - ENCLENCHE toutes les écoles rattachées au centre : leurs classes
//     non-CM2 sont exemptées automatiquement (seul le CM2 passe l'examen
//     blanc), leurs élèves CM2 deviennent saisissables ;
//   - propage le nom du chef au centre (exam_centers.chef_centre_name) —
//     « son nom est inscrit sur tous les relevés de ce centre ».
//
// RBAC : admin (tous les centres) ; director dont l'école est rattachée AU
// CENTRE ouvert (le chef de centre est un directeur du centre). Les
// enseignants/inspecteurs/conseillers ne peuvent pas ouvrir un centre.
func OpenExamCenter(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache()
        id := chi.URLParam(r, "id")
        var req OpenCenterRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        chefName := strings.TrimSpace(req.ChefCentreName)
        if req.ExamCenterID == "" || chefName == "" {
                middleware.JSONError(w, "exam_center_id et chef_centre_name sont obligatoires", http.StatusBadRequest)
                return
        }
        if len(chefName) > 120 {
                middleware.JSONError(w, "le nom du chef de centre est trop long (120 caractères max)", http.StatusBadRequest)
                return
        }

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }
        // L'ouverture ne concerne que la session Examen Blanc GLOBALE
        // (« une seule session concerne tous les centres donc toutes les
        // écoles ») — les sessions rattachées à une école gardent le
        // formulaire historique « Chef de centre » (PUT chef-centre).
        if session.EvalType != "exam_blanc" || session.SchoolID != "" {
                middleware.JSONError(w, "l'ouverture d'un centre concerne uniquement la session Examen Blanc GLOBALE", http.StatusConflict)
                return
        }
        switch session.Status {
        case "draft", "open", "closed":
                // OK — phase de travail
        default:
                middleware.JSONError(w, "session "+session.Status+" : l'ouverture d'un centre n'est plus possible", http.StatusConflict)
                return
        }

        // RBAC
        role := ctxRole(r)
        switch role {
        case "admin":
                // tous les centres
        case "director":
                // Le chef de centre est un directeur du centre qu'il ouvre :
                // son école doit être rattachée à CE centre (module Écoles).
                if ctxSchoolID(r) == "" || schoolExamCenterID(ctxSchoolID(r)) != req.ExamCenterID {
                        middleware.JSONError(w, "accès refusé : vous ne pouvez ouvrir que le centre d'examen de votre école", http.StatusForbidden)
                        return
                }
        default:
                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                return
        }

        // Le centre doit exister
        var center models.ExamCenter
        if err := database.DB.First(&center, "id = ?", req.ExamCenterID).Error; err != nil {
                middleware.JSONError(w, "centre d'examen introuvable", http.StatusBadRequest)
                return
        }

        // Participation : création ou mise à jour du nom du chef (ré-ouvrir un
        // centre déjà ouvert corrige simplement l'identité du chef).
        var sec models.SessionExamCenter
        if err := database.DB.First(&sec, "session_id = ? AND exam_center_id = ?",
                session.ID, req.ExamCenterID).Error; err != nil {
                sec = models.SessionExamCenter{
                        SessionID:      session.ID,
                        ExamCenterID:   req.ExamCenterID,
                        ChefCentreName: chefName,
                        OpenedAt:       time.Now(),
                        OpenedBy:       ctxUserID(r),
                }
                if err := database.DB.Create(&sec).Error; err != nil {
                        middleware.JSONError(w, "erreur ouverture du centre", http.StatusInternalServerError)
                        return
                }
                log.Printf("[SESSION] CENTRE OUVERT %s (%s) dans la session Examen Blanc globale %s par %s",
                        center.Name, center.ID, session.ID, chefName)
        } else {
                sec.ChefCentreName = chefName
                sec.OpenedBy = ctxUserID(r)
                sec.UpdatedAt = time.Now()
                if err := database.DB.Save(&sec).Error; err != nil {
                        middleware.JSONError(w, "erreur mise à jour de l'ouverture", http.StatusInternalServerError)
                        return
                }
                log.Printf("[SESSION] CENTRE %s (%s) : chef de centre mis à jour (%s) — session %s",
                        center.Name, center.ID, chefName, session.ID)
        }

        // Le chef de centre est une propriété du CENTRE : son nom est inscrit
        // sur tous les relevés de ce centre (exam_blancDirectorName) — même
        // convention que le formulaire historique PUT chef-centre.
        if err := database.DB.Model(&models.ExamCenter{}).
                Where("id = ?", req.ExamCenterID).
                Update("chef_centre_name", chefName).Error; err != nil {
                middleware.JSONError(w, "erreur enregistrement du chef au niveau du centre", http.StatusInternalServerError)
                return
        }

        // ENCLENCHEMENT des écoles du centre : exemptation automatique des
        // classes non-CM2 de CHAQUE école rattachée (seul le CM2 passe
        // l'examen blanc) — leurs élèves CM2 deviennent saisissables.
        var schools []models.School
        database.DB.Where("exam_center_id = ?", req.ExamCenterID).Order("name ASC").Find(&schools)
        exempted := int64(0)
        for _, sc := range schools {
                exempted += exemptNonCm2Classes(session.ID, sc.ID)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "session_exam_center": sec,
                "exam_center": map[string]interface{}{
                        "id":               center.ID,
                        "name":             center.Name,
                        "chef_centre_name": chefName,
                },
                "schools":          schools,
                "exempted_classes": exempted,
        })
}

// ListSessionCenters — GET /api/sessions/{id}/centers
//
// Centres d'examen OUVERTS dans une session (sessions Examen Blanc globales)
// avec le chef de centre commun et leurs écoles. Utilisé par la saisie des
// notes (affichage des centres ouverts + écoles enclenchées) et le module
// Évaluations (suivi de la session globale).
//
// RBAC : hérité de getSessionForUser (admin/inspector = accès total,
// director = son école ou centre ouvert dans la session, teacher = son école).
func ListSessionCenters(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        session, err := getSessionForUser(r, id)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }

        var participations []models.SessionExamCenter
        if err := database.DB.Where("session_id = ?", session.ID).
                Order("opened_at ASC").Find(&participations).Error; err != nil {
                middleware.JSONError(w, "erreur récupération des centres ouverts", http.StatusInternalServerError)
                return
        }

        type OpenedCenter struct {
                ID             string             `json:"id"`
                ExamCenterID   string             `json:"exam_center_id"`
                ExamCenterName string             `json:"exam_center_name"`
                ChefCentreName string             `json:"chef_centre_name"`
                OpenedAt       time.Time          `json:"opened_at"`
                OpenedBy       string             `json:"opened_by"`
                Schools        []map[string]string `json:"schools"`
                SchoolCount    int                `json:"school_count"`
        }
        result := make([]OpenedCenter, 0, len(participations))
        for _, p := range participations {
                var center models.ExamCenter
                _ = database.DB.First(&center, "id = ?", p.ExamCenterID).Error
                var schools []models.School
                database.DB.Where("exam_center_id = ?", p.ExamCenterID).
                        Order("name ASC").Find(&schools)
                schoolList := make([]map[string]string, 0, len(schools))
                for _, sc := range schools {
                        schoolList = append(schoolList, map[string]string{
                                "id":   sc.ID,
                                "name": sc.Name,
                                "code": sc.Code,
                        })
                }
                result = append(result, OpenedCenter{
                        ID:             p.ID,
                        ExamCenterID:   p.ExamCenterID,
                        ExamCenterName: center.Name,
                        ChefCentreName: p.ChefCentreName,
                        OpenedAt:       p.OpenedAt,
                        OpenedBy:       p.OpenedBy,
                        Schools:        schoolList,
                        SchoolCount:    len(schoolList),
                })
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "centers": result,
                "count":   len(result),
        })
}

// BulkCreateSessionRequest — payload pour créer des sessions en masse
// Scope : "all" (toutes les écoles) ou "school" (une école par code)
// Pour "school", SchoolCode doit être fourni (lookup par code unique)
//
// Avec l'Approche A, on crée 1 session par ÉCOLE (au lieu d'1 par classe).
// Cela réduit drastiquement le nombre de sessions : 6 classes → 1 session.
type BulkCreateSessionRequest struct {
        Scope      string `json:"scope"`       // "all" | "school"
        SchoolCode string `json:"school_code"` // requis si scope="school"
        Month      int    `json:"month"`
        Year       int    `json:"year"`
        EvalType   string `json:"eval_type"`
        EvalNumber int    `json:"eval_number"`
        OpenAt     string `json:"open_at"`
        CloseAt    string `json:"close_at"`
        AutoOpen   bool   `json:"auto_open"`
}

// BulkCreateSessions crée 1 session par école dans le scope.
// admin : scope "all" (toutes écoles) ou "school" (une école par code)
// director : scope forcé à "school" (son école, code ignoré)
// Returns : nombre de sessions créées + liste des écoles pour lesquelles une
// session existe déjà (skipped) ou dont la création a échoué (failed).
func BulkCreateSessions(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        var req BulkCreateSessionRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.Month < 1 || req.Month > 12 || req.Year < 2020 {
                middleware.JSONError(w, "month (1-12) et year requis", http.StatusBadRequest)
                return
        }
        if req.EvalType == "" {
                req.EvalType = "composition"
        }
        if req.EvalType != "composition" && req.EvalType != "exam_blanc" && req.EvalType != "composition_passage" {
                middleware.JSONError(w, "eval_type invalide (composition|exam_blanc|composition_passage)", http.StatusBadRequest)
                return
        }
        // « chaque école ne doit pas avoir sa session en ce qui concerne les
        // examens blancs. Une seule session concerne tous les centres donc
        // toutes les écoles » : la création EN MASSE (1 session par école) est
        // impossible pour l'Examen Blanc — passer par CreateSession (session
        // GLOBALE unique, sans école).
        if req.EvalType == "exam_blanc" {
                middleware.JSONError(w, "l'Examen Blanc est une session GLOBALE unique (tous les centres, toutes les écoles) — créez-la via « Nouvelle session » sans périmètre d'école", http.StatusBadRequest)
                return
        }
        if req.EvalNumber < 1 {
                req.EvalNumber = 1
        }
        if req.OpenAt == "" || req.CloseAt == "" {
                middleware.JSONError(w, "open_at et close_at sont obligatoires", http.StatusBadRequest)
                return
        }
        openAt, err := time.Parse(time.RFC3339, req.OpenAt)
        if err != nil {
                middleware.JSONError(w, "open_at invalide (ISO 8601)", http.StatusBadRequest)
                return
        }
        closeAt, err := time.Parse(time.RFC3339, req.CloseAt)
        if err != nil {
                middleware.JSONError(w, "close_at invalide (ISO 8601)", http.StatusBadRequest)
                return
        }
        if !closeAt.After(openAt) {
                middleware.JSONError(w, "close_at doit être après open_at", http.StatusBadRequest)
                return
        }

        role := ctxRole(r)

        // Déterminer le périmètre des écoles
        var schools []models.School
        query := database.DB

        switch role {
        case "admin":
                if req.Scope == "school" {
                        if req.SchoolCode == "" {
                                middleware.JSONError(w, "school_code requis quand scope=school", http.StatusBadRequest)
                                return
                        }
                        // Lookup école par code
                        query = query.Where("code = ?", req.SchoolCode)
                }
                // scope="all" → pas de filtre supplémentaire (toutes les écoles)
        case "director":
                // Director forcé à son école, scope ignoré
                schoolID := ctxSchoolID(r)
                if schoolID == "" {
                        middleware.JSONError(w, "vous n'êtes rattaché à aucune école", http.StatusForbidden)
                        return
                }
                query = query.Where("id = ?", schoolID)
        default:
                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                return
        }

        if err := query.Order("name ASC").Find(&schools).Error; err != nil {
                middleware.JSONError(w, "erreur récupération écoles", http.StatusInternalServerError)
                return
        }

        // Statut initial
        status := "open"
        if req.AutoOpen && openAt.After(time.Now()) {
                status = "draft"
        }

        created := 0
        skipped := []string{}
        failed := []string{}

        for _, sch := range schools {
                // Unicité : 1 session par (école, année, type, numéro)
                var count int64
                database.DB.Model(&models.EvaluationSession{}).
                        Where("school_id = ? AND year = ? AND eval_type = ? AND eval_number = ?",
                                sch.ID, req.Year, req.EvalType, req.EvalNumber).
                        Count(&count)
                if count > 0 {
                        skipped = append(skipped, sch.Name)
                        continue
                }

                session := models.EvaluationSession{
                        SchoolID:   sch.ID,
                        Month:      req.Month,
                        Year:       req.Year,
                        Status:     status,
                        EvalType:   req.EvalType,
                        EvalNumber: req.EvalNumber,
                        OpenAt:     &openAt,
                        CloseAt:    &closeAt,
                        AutoOpen:   req.AutoOpen,
                }
                if err := database.DB.Create(&session).Error; err != nil {
                        failed = append(failed, sch.Name)
                        continue
                }

                // Plan d'action IEPP : auto-abonnement des compositions actives.
                pdaAutoSubscribeSession(&session)

                // Examen Blanc : exempter automatiquement les classes non-CM2
                if req.EvalType == "exam_blanc" {
                        exemptNonCm2Classes(session.ID, sch.ID)
                }

                created++
        }

        jsonResponse(w, http.StatusCreated, map[string]interface{}{
                "status":        "ok",
                "created":       created,
                "skipped":       skipped,
                "failed":        failed,
                "total_schools": len(schools),
        })
}

// === Exemptions — dispenser des classes/niveaux d'une session ===
//
// Une exemption permet d'exclure une classe précise (ClassID) ou un niveau
// entier (Level = CP|CE|CM) d'une session. Par exemple, pour un Examen Blanc
// réservé au CM2, on peut exempter les niveaux CP et CE + la classe CM1.
//
// Le helper isExempted(sessionID, classID, level) est utilisé par les handlers
// de notes et de calcul pour ignorer les élèves exemptés.

// ExemptionWithDetails — exemption enrichie du nom de la classe (si applicable)
type ExemptionWithDetails struct {
        models.SessionExemption
        ClassName string `json:"class_name,omitempty"` // rempli si ClassID défini
}

// ListExemptions returns all exemptions for a session.
// GET /api/sessions/{id}/exemptions
func ListExemptions(w http.ResponseWriter, r *http.Request) {
        sessionID := chi.URLParam(r, "id")
        if sessionID == "" {
                middleware.JSONError(w, "id de session requis", http.StatusBadRequest)
                return
        }
        // Vérifier l'accès à la session (RBAC par périmètre)
        if _, err := getSessionForUser(r, sessionID); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        var exemptions []models.SessionExemption
        if err := database.DB.Where("session_id = ?", sessionID).
                Order("created_at DESC").Find(&exemptions).Error; err != nil {
                middleware.JSONError(w, "erreur récupération exemptions", http.StatusInternalServerError)
                return
        }
        result := make([]ExemptionWithDetails, 0, len(exemptions))
        for _, e := range exemptions {
                ed := ExemptionWithDetails{SessionExemption: e}
                if e.ClassID != nil && *e.ClassID != "" {
                        var cls models.Class
                        if err := database.DB.First(&cls, "id = ?", *e.ClassID).Error; err == nil {
                                ed.ClassName = cls.Name
                        }
                }
                result = append(result, ed)
        }
        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "exemptions": result,
                "count":      len(result),
        })
}

// CreateExemptionRequest — payload pour créer une exemption
// Au moins un de class_id / level doit être fourni. Les deux peuvent être
// cumulés pour exempter une classe précise ET documenter le niveau concerné.
type CreateExemptionRequest struct {
        ClassID *string `json:"class_id,omitempty"` // optionnel : exemption d'une classe précise
        Level   *string `json:"level,omitempty"`    // optionnel : exemption d'un niveau (CP|CE|CM)
        Reason  string  `json:"reason"`
}

// CreateExemption creates a new exemption for a session.
// POST /api/sessions/{id}/exemptions
// RBAC : admin + director (son école).
func CreateExemption(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture exemption → invalidate cache dashboard
        sessionID := chi.URLParam(r, "id")
        if sessionID == "" {
                middleware.JSONError(w, "id de session requis", http.StatusBadRequest)
                return
        }
        var req CreateExemptionRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        classIDProvided := req.ClassID != nil && *req.ClassID != ""
        levelProvided := req.Level != nil && *req.Level != ""
        if !classIDProvided && !levelProvided {
                middleware.JSONError(w, "class_id ou level est requis", http.StatusBadRequest)
                return
        }
        if levelProvided {
                switch *req.Level {
                case "CP", "CE", "CM":
                        // OK
                default:
                        middleware.JSONError(w, "level invalide (CP|CE|CM)", http.StatusBadRequest)
                        return
                }
        }

        // Vérifier l'accès à la session (RBAC par périmètre)
        session, err := getSessionForUser(r, sessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        // Vérifier que la classe (si fournie) appartient bien à l'école de la session
        if classIDProvided {
                var cls models.Class
                if err := database.DB.First(&cls, "id = ?", *req.ClassID).Error; err != nil {
                        middleware.JSONError(w, "classe introuvable", http.StatusBadRequest)
                        return
                }
                // Session GLOBALE : la classe doit appartenir à une école d'un
                // centre ouvert (directeur : SON centre uniquement).
                if session.SchoolID == "" {
                        if !globalSessionSchoolAllowed(ctxRole(r), ctxSchoolID(r), ctxCenterID(r), session.ID, cls.SchoolID) {
                                middleware.JSONError(w, "la classe n'appartient pas à un centre d'examen ouvert pour cette session", http.StatusBadRequest)
                                return
                        }
                } else if cls.SchoolID != session.SchoolID {
                        middleware.JSONError(w, "la classe doit appartenir à l'école de la session", http.StatusBadRequest)
                        return
                }
        }

        // Vérifier l'unicité : pas de doublon (session_id, class_id, level)
        dupeQuery := database.DB.Model(&models.SessionExemption{}).Where("session_id = ?", sessionID)
        if classIDProvided {
                dupeQuery = dupeQuery.Where("class_id = ?", *req.ClassID)
        } else {
                dupeQuery = dupeQuery.Where("class_id IS NULL")
        }
        if levelProvided {
                dupeQuery = dupeQuery.Where("level = ?", *req.Level)
        } else {
                dupeQuery = dupeQuery.Where("level IS NULL")
        }
        var count int64
        dupeQuery.Count(&count)
        if count > 0 {
                middleware.JSONError(w, "cette exemption existe déjà", http.StatusConflict)
                return
        }

        exemption := models.SessionExemption{
                SessionID: sessionID,
                ClassID:   req.ClassID,
                Level:     req.Level,
                Reason:    req.Reason,
        }
        if err := database.DB.Create(&exemption).Error; err != nil {
                middleware.JSONError(w, "erreur création exemption", http.StatusInternalServerError)
                return
        }
        jsonResponse(w, http.StatusCreated, exemption)
}

// DeleteExemption removes an exemption from a session.
// DELETE /api/sessions/{id}/exemptions/{eid}
// RBAC : admin + director (son école).
func DeleteExemption(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture exemption → invalidate cache dashboard
        sessionID := chi.URLParam(r, "id")
        exemptionID := chi.URLParam(r, "eid")
        if sessionID == "" || exemptionID == "" {
                middleware.JSONError(w, "id de session et eid requis", http.StatusBadRequest)
                return
        }
        // Vérifier l'accès à la session (RBAC par périmètre)
        if _, err := getSessionForUser(r, sessionID); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        var exemption models.SessionExemption
        if err := database.DB.First(&exemption, "id = ? AND session_id = ?", exemptionID, sessionID).Error; err != nil {
                middleware.JSONError(w, "exemption introuvable", http.StatusNotFound)
                return
        }
        if err := database.DB.Delete(&exemption).Error; err != nil {
                middleware.JSONError(w, "erreur suppression exemption", http.StatusInternalServerError)
                return
        }
        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// isExempted vérifie si une classe (par classID ou level) est exemptée d'une
// session. Une exemption peut porter sur :
//   - une classe précise (ClassID non nil) → exemption si *ClassID == classID
//   - un niveau (Level non nil) → exemption si *Level == level
//
// Les deux conditions sont évaluées en OU logique sur l'ensemble des
// exemptions de la session (n'importe quelle exemption qui match suffit).
// isExemptedList vérifie si une classe/niveau est exempté à partir d'une liste
// d'exemptions DÉJÀ CHARGÉE (pas de requête DB). Utilisé par computeSessionResults
// (Fix D) qui charge les exemptions 1× par session au lieu de 1× par classe.
func isExemptedList(exemptions []models.SessionExemption, classID, level string) bool {
        for _, e := range exemptions {
                // Exemption PAR CLASSE (ClassID renseigné) : ne matcher QUE la
                // classe. Le niveau copié à la création ne doit JAMAIS servir
                // au match — CM1 et CM2 partagent le niveau « CM » : matcher
                // par niveau exclurait à tort TOUS les élèves CM2 des examens
                // blancs (bug découvert par le test E2E : « la classe de cet
                // élève est exemptée » sur toute saisie CM2).
                if e.ClassID != nil && classID != "" && *e.ClassID == classID {
                        return true
                }
                // Exemption PAR NIVEAU (ClassID nil) : s'applique à toutes les
                // classes du niveau concerné.
                if e.ClassID == nil && e.Level != nil && level != "" && *e.Level == level {
                        return true
                }
        }
        return false
}

func isExempted(sessionID, classID, level string) bool {
        var exemptions []models.SessionExemption
        if err := database.DB.Where("session_id = ?", sessionID).Find(&exemptions).Error; err != nil {
                return false
        }
        return isExemptedList(exemptions, classID, level)
}

// evalTypeLabel retourne le label lisible d'un type d'évaluation.
// « composition_passage » = Composition de passage : évaluation de fin
// d'année qui alimente la « Moyenne de la composition de passage » du
// document « RESULTATS DE FIN D'ANNEE » (moyenne annuelle = (moyenne des
// compositions + 2 × moyenne de passage) / 3).
func evalTypeLabel(t string) string {
        switch t {
        case "exam_blanc":
                return "Examen Blanc"
        case "composition_passage":
                return "Composition de passage"
        default:
                return "Composition"
        }
}

// UpdateSessionStatus changes the status of a session.
// Transitions valides : draft→open→closed→validated (pas de retour arrière).
// Les statuts terminaux "cancelled" et "archived" ne sont pas atteignables
// via cet endpoint — ils passent par CancelSession / ArchiveSession dédiés
// (qui portent leur propre métadonnée : raison, auteur, horodatage).
func UpdateSessionStatus(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        id := chi.URLParam(r, "id")
        var req struct {
                Status string `json:"status"`
        }
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }

        // Les statuts terminaux ne peuvent plus évoluer via cet endpoint.
        // Pour sortir de cancelled/archived, il n'y a pas de retour arrière
        // (ce sont des états finaux). L'admin doit recréer une session si besoin.
        if session.Status == "cancelled" {
                middleware.JSONError(w, "session annulée — modification impossible (statut terminal)", http.StatusConflict)
                return
        }
        if session.Status == "archived" {
                middleware.JSONError(w, "session archivée — modification impossible (statut terminal)", http.StatusConflict)
                return
        }

        // Vérifier la transition
        validNext := map[string]string{
                "draft":  "open",
                "open":   "closed",
                "closed": "validated",
        }
        expected, canTransition := validNext[session.Status]
        if !canTransition {
                middleware.JSONError(w, "session déjà validée, modification impossible", http.StatusConflict)
                return
        }
        if req.Status != expected {
                middleware.JSONError(w, "transition invalide : "+session.Status+" → "+req.Status+" (attendu : "+expected+")", http.StatusBadRequest)
                return
        }

        session.Status = req.Status
        session.UpdatedAt = time.Now()
        if err := database.DB.Save(&session).Error; err != nil {
                middleware.JSONError(w, "erreur mise à jour", http.StatusInternalServerError)
                return
        }

        // Publication d'un brouillon : la composition entre automatiquement dans
        // le plan d'action (l'auto-abonnement exclut les brouillons à la création).
        if req.Status == "open" && session.EvalType == "composition" {
                pdaAutoSubscribeSession(&session)
        }

        // Si validation : marquer toutes les notes comme non-brouillon
        if req.Status == "validated" {
                database.DB.Model(&models.Grade{}).
                        Where("session_id = ?", session.ID).
                        Update("is_draft", false)
        }

        jsonResponse(w, http.StatusOK, session)
}

// DeleteSession removes a session and its grades + exemptions (admin only).
func DeleteSession(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        id := chi.URLParam(r, "id")
        // Supprimer d'abord les notes et exemptions associées
        database.DB.Where("session_id = ?", id).Delete(&models.Grade{})
        database.DB.Where("session_id = ?", id).Delete(&models.SessionExemption{})
        if err := database.DB.Delete(&models.EvaluationSession{}, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "erreur suppression", http.StatusInternalServerError)
                return
        }
        // Cascade PDA : si la composition était suivie par le plan d'action,
        // l'évaluation liée est retirée (plus d'entrée orpheline).
        pdaUnsubscribeSession(id)
        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// === Suppression de session (hard delete) ===
//
// L'annulation d'une session supprime DÉFINITIVEMENT la session + ses notes +
// exemptions + moyennes précalculées (student_session_results). La session
// n'est plus visible et ne surcharge plus le système. Le soft-cancel
// précédent gardait les sessions en base (même masquées de l'UI) — l'utilisateur
// a demandé le hard delete pour éviter la surcharge inutile.
//
// Règles :
//   - Autorisé depuis "draft" et "open" (session non terminée).
//   - Refusé depuis "closed"/"validated" (utiliser l'archivage — les notes
//     validées doivent être conservées pour le bilan annuel).
//   - Refusé depuis "archived" (déjà terminal, notes conservées).

// CancelSessionRequest — payload pour supprimer une session (hard delete)
type CancelSessionRequest struct {
        Reason       string `json:"reason"`        // optionnel (non stocké — session supprimée)
        DeleteGrades bool   `json:"delete_grades"` // ignoré (toujours supprimé en hard delete)
}

// CancelSession supprime DÉFINITIVEMENT une session (hard delete).
// PUT /api/sessions/{id}/cancel
// RBAC : admin + director (son école).
func CancelSession(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache()
        id := chi.URLParam(r, "id")
        // Le body est optionnel (reason n'est plus requis — la session est supprimée)
        var req CancelSessionRequest
        _ = json.NewDecoder(r.Body).Decode(&req)
        _ = req // reason + delete_grades ignorés (hard delete = tout supprimé)

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }

        // RBAC : director ne peut supprimer que les sessions de son école
        role := ctxRole(r)
        if role == "director" {
                schoolID := ctxSchoolID(r)
                if schoolID == "" || session.SchoolID != schoolID {
                        middleware.JSONError(w, "accès refusé : vous ne pouvez supprimer que les sessions de votre école", http.StatusForbidden)
                        return
                }
        }

        // Vérifier le statut courant
        switch session.Status {
        case "closed", "validated":
                middleware.JSONError(w,
                        "suppression impossible : session déjà "+session.Status+
                                " (utilisez l'archivage pour les sessions validées)", http.StatusConflict)
                return
        case "cancelled":
                middleware.JSONError(w, "session déjà annulée (supprimée)", http.StatusConflict)
                return
        case "archived":
                middleware.JSONError(w, "session déjà archivée — suppression impossible (utilisez l'archivage)", http.StatusConflict)
                return
        case "draft", "open":
                // OK — autorisé
        default:
                middleware.JSONError(w, "statut inattendu : "+session.Status, http.StatusBadRequest)
                return
        }

        // HARD DELETE : supprime notes + exemptions + moyennes précalculées + session
        userID := ctxUserID(r)
        database.DB.Where("session_id = ?", id).Delete(&models.Grade{})
        database.DB.Where("session_id = ?", id).Delete(&models.SessionExemption{})
        database.DB.Where("session_id = ?", id).Delete(&models.StudentSessionResult{})
        if err := database.DB.Delete(&models.EvaluationSession{}, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "erreur suppression session: "+err.Error(), http.StatusInternalServerError)
                return
        }
        log.Printf("[CANCEL→DELETE] Session %s supprimée par %s (%s) — hard delete (notes+exemptions+moyennes supprimées)",
                id, userID, role)
        // Cascade PDA : retrait de l'évaluation du plan d'action liée à la session.
        pdaUnsubscribeSession(id)
        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ArchiveSession archive une session validée (statut terminal lecture seule).
// PUT /api/sessions/{id}/archive
// RBAC : admin + director (son école).
//
// Règles :
//   - Autorisé uniquement depuis "validated". Une session draft/open/closed
//     n'est pas archivable (elle n'est pas terminée — la valider d'abord).
//   - Refusé depuis "cancelled" (annulée ≠ archivée) et "archived" (déjà fait).
//   - Les notes sont CONSERVÉES. Elles continuent de nourrir le bilan annuel
//     élève et la comparaison inter-annuelle.
//   - L'archivage est aussi déclenché automatiquement par le cron de fin
//     d'année scolaire (main.go) pour les sessions validated de l'année N-1.
func ArchiveSession(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: écriture session → invalidate cache dashboard
        id := chi.URLParam(r, "id")
        var req struct {
                Reason string `json:"reason"` // optionnel pour archive manuel (audit)
        }
        // Le body est optionnel pour archive (reason facultatif)
        _ = json.NewDecoder(r.Body).Decode(&req)

        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "session introuvable", http.StatusNotFound)
                return
        }

        // RBAC : director ne peut archiver que les sessions de son école
        role := ctxRole(r)
        if role == "director" {
                schoolID := ctxSchoolID(r)
                if schoolID == "" || session.SchoolID != schoolID {
                        middleware.JSONError(w, "accès refusé : vous ne pouvez archiver que les sessions de votre école", http.StatusForbidden)
                        return
                }
        }

        switch session.Status {
        case "validated":
                // OK — seul chemin autorisé vers archived
        case "cancelled":
                middleware.JSONError(w, "session annulée — archivage non applicable", http.StatusConflict)
                return
        case "archived":
                middleware.JSONError(w, "session déjà archivée", http.StatusConflict)
                return
        case "draft", "open", "closed":
                middleware.JSONError(w,
                        "archivage impossible : session non validée (statut="+session.Status+
                                "). Validez d'abord la session avant de l'archiver.", http.StatusConflict)
                return
        default:
                middleware.JSONError(w, "statut inattendu : "+session.Status, http.StatusBadRequest)
                return
        }

        now := time.Now()
        userID := ctxUserID(r)
        session.Status = "archived"
        session.ArchivedAt = &now
        session.ArchivedBy = &userID
        session.UpdatedAt = now
        if err := database.DB.Save(&session).Error; err != nil {
                middleware.JSONError(w, "erreur archivage session", http.StatusInternalServerError)
                return
        }
        log.Printf("[ARCHIVE] Session %s archivée par %s (%s)", session.ID, userID, role)
        jsonResponse(w, http.StatusOK, session)
}

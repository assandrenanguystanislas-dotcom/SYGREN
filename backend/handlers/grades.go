package handlers

import (
        "encoding/json"
        "fmt"
        "net/http"
        "time"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"

        "github.com/go-chi/chi/v5"
)

// === Grades — Saisie des notes mensuelles ===
//
// Cahier des charges §3 Module 2 :
//   - Grille de saisie type tableur (saisie rapide au clavier)
//   - Mode brouillon automatique (prévenir la perte de données)
//
// Approche A — La session est rattachée à une ÉCOLE (session.SchoolID).
// Chaque note est liée à un élève (Grade.StudentID), qui appartient à une
// classe (Student.ClassID), qui appartient à une école (Class.SchoolID).
// Le barème (max_score) dépend du niveau de la classe de l'élève.
//
// RBAC :
//   - teacher : saisit/modifie les notes des élèves de son école si session=open
//   - director : consultation + peut saisir si session=open (supervision)
//   - admin : tout
//   - inspector : lecture seule
//
// Une note est valide si min_score ≤ value ≤ max_score (déterminés
// dynamiquement selon le niveau de la classe de l'élève et la matière).

// GradeWithDetails — note enrichie
type GradeWithDetails struct {
        models.Grade
        StudentName      string `json:"student_name,omitempty"`
        StudentMatricule string `json:"student_matricule,omitempty"`
        SubjectName      string `json:"subject_name,omitempty"`
}

// ListGrades returns grades for a session, filtered by user scope.
// Query params: session_id (required), student_id (optional), subject_id (optional)
func ListGrades(w http.ResponseWriter, r *http.Request) {
        sessionID := r.URL.Query().Get("session_id")
        if sessionID == "" {
                middleware.JSONError(w, "session_id est requis", http.StatusBadRequest)
                return
        }

        // Vérifier l'accès à la session
        session, err := getSessionForUser(r, sessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }

        query := database.DB.Model(&models.Grade{}).Where("session_id = ?", session.ID)
        if v := r.URL.Query().Get("student_id"); v != "" {
                query = query.Where("student_id = ?", v)
        }
        if v := r.URL.Query().Get("subject_id"); v != "" {
                query = query.Where("subject_id = ?", v)
        }

        var grades []models.Grade
        if err := query.Find(&grades).Error; err != nil {
                middleware.JSONError(w, "erreur récupération notes", http.StatusInternalServerError)
                return
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "grades": grades,
                "count":  len(grades),
        })
}

// getSessionForUser vérifie que l'utilisateur a accès à la session
// (la session doit appartenir à son périmètre : son école, ou son IEP).
//
// Avec l'Approche A, la session est rattachée directement à une école via
// session.SchoolID. Plus besoin de lookup classe intermédiaire.
//
// SESSIONS EXAMEN BLANC GLOBALES (session.SchoolID = "" — « une seule session
// concerne tous les centres donc toutes les écoles ») : l'accès passe par
// l'OUVERTURE des centres (session_exam_centers) :
//   - admin/inspector : accès total ;
//   - director : son école doit appartenir à un centre OUVERT dans la session
//     (le chef de centre travaille dans son centre) ;
//   - enseignant/conseiller/parent : refusés (la saisie de l'examen blanc
//     est faite par le chef de centre / le directeur).
func getSessionForUser(r *http.Request, sessionID string) (*models.EvaluationSession, error) {
        role := ctxRole(r)
        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", sessionID).Error; err != nil {
                return nil, fmt.Errorf("session introuvable")
        }

        // === Session EXAMEN BLANC GLOBALE (aucune école rattachée) ===
        if session.SchoolID == "" {
                if session.EvalType != "exam_blanc" {
                        return nil, fmt.Errorf("accès refusé")
                }
                switch role {
                case "admin", "inspector":
                        return &session, nil
                case "director":
                        // « l'ouverture d'un centre enclenche toutes les écoles
                        // d'un centre » : le directeur d'une école rattachée à un
                        // centre OUVERT dans la session accède à la session
                        // (saisie des notes de toutes les écoles de son centre).
                        if ctxSchoolID(r) != "" {
                                if _, ok := schoolOpenedCenterForSession(session.ID, ctxSchoolID(r)); ok {
                                        return &session, nil
                                }
                        }
                        return nil, fmt.Errorf("accès refusé : votre centre d'examen n'est pas ouvert pour cette session")
                case models.RoleConseiller:
                        return nil, fmt.Errorf("accès refusé : la session Examen Blanc globale n'est pas rattachée à un secteur")
                case "teacher":
                        return nil, fmt.Errorf("accès refusé : la saisie de l'examen blanc est faite par le chef de centre / le directeur")
                case models.RoleCenterPresident:
                        // Examens blancs par CENTRE — le président connecté par
                        // CODE saisit la session GLOBALE du groupe (année +
                        // numéro) de SON code, pour SON centre OUVERT dans la
                        // session (« une fois le centre choisi nous recevons à
                        // l'écran un nouveau code qui permettra à chaque
                        // président de centre d'avoir accès à son centre »).
                        code := ctxExamCode(r)
                        centerID := ctxCenterID(r)
                        if code == nil || centerID == "" {
                                return nil, fmt.Errorf("code invalide ou révoqué — reconnectez-vous")
                        }
                        if session.Year != code.SessionYear || session.EvalNumber != code.EvalNumber {
                                return nil, fmt.Errorf("accès refusé : cette session ne concerne pas votre code d'accès")
                        }
                        if _, ok := sessionCenterOpened(session.ID, centerID); !ok {
                                return nil, fmt.Errorf("accès refusé : votre centre d'examen n'est pas ouvert pour cette session")
                        }
                        return &session, nil
                default:
                        return nil, fmt.Errorf("accès refusé")
                }
        }

        // Récupérer l'école de la session
        var school models.School
        if err := database.DB.First(&school, "id = ?", session.SchoolID).Error; err != nil {
                return nil, fmt.Errorf("école introuvable")
        }

        switch role {
        case "admin", "inspector":
                // accès total (inspector : écoles de son IEP — la session porte
                // school_id, le périmètre IEP est déjà appliqué en amont)
        case "director":
                if session.SchoolID == ctxSchoolID(r) {
                        return &session, nil
                }
                // Chef de centre — EXAMEN BLANC : « lorsque le chef de centre
                // choisit le centre et écrit son nom, toutes les écoles de ce
                // centre s'affichent pour la saisie des notes » — le directeur
                // d'une école rattachée à un centre d'examen (module Écoles)
                // accède aussi aux sessions EXAMEN BLANC des autres écoles du
                // MÊME centre. Les compositions restent dans le périmètre de
                // chaque école (résolution vide hors exam_blanc).
                if session.EvalType == "exam_blanc" && sameExamCenter(ctxSchoolID(r), session.SchoolID) {
                        return &session, nil
                }
                return nil, fmt.Errorf("accès refusé")
        case models.RoleConseiller:
                // v6 (session 34) — consultation des documents de SON secteur : la
                // session doit appartenir à une école du secteur du conseiller
                // (users.sector_id, résolu serveur). default-deny conservé.
                sectorID := conseillerSectorID(r)
                if sectorID == "" || school.SectorID == nil || *school.SectorID != sectorID {
                        return nil, fmt.Errorf("accès refusé : cette session appartient à une école hors de votre secteur")
                }
        case "teacher":
                // L'enseignant doit appartenir à l'école de la session.
                // Le JWT contient school_id si l'utilisateur en a un ; sinon on vérifie
                // via les classes qu'il enseigne (au cas où le JWT n'est pas à jour).
                schoolID := ctxSchoolID(r)
                if schoolID != "" && session.SchoolID == schoolID {
                        return &session, nil
                }
                // Fallback (v26) : chercher une classe enseignée par cet utilisateur
                // dans l'école de la session — même résolution que le scoping des
                // classes/élèves (teacher_id OU cours tenu du dossier, cf.
                // teacherClassCondition).
                cond, condArgs := teacherClassCondition(ctxUserID(r))
                var count int64
                database.DB.Model(&models.Class{}).
                        Where("school_id = ? AND "+cond, append([]interface{}{session.SchoolID}, condArgs...)...).
                        Count(&count)
                if count == 0 {
                        return nil, fmt.Errorf("accès refusé : vous n'êtes pas adjoint(e) au directeur dans cette école")
                }
        case models.RoleCenterPresident:
                // Examens blancs par CENTRE — le président connecté par CODE ne
                // touche qu'aux sessions exam_blanc du groupe (année + numéro) de
                // SON code, pour les écoles rattachées à SON centre. Le statut
                // « session ouverte » est contrôlé en amont par les écritures
                // (statut open obligatoire) — code inutilisable dès la clôture.
                code := ctxExamCode(r)
                centerID := ctxCenterID(r)
                if code == nil || centerID == "" {
                        return nil, fmt.Errorf("code invalide ou révoqué — reconnectez-vous")
                }
                if session.EvalType != "exam_blanc" ||
                        session.Year != code.SessionYear ||
                        session.EvalNumber != code.EvalNumber ||
                        school.ExamCenterID == nil || *school.ExamCenterID != centerID {
                        return nil, fmt.Errorf("accès refusé : cette session ne concerne pas votre centre d'examen")
                }
        default:
                // v2 : default-deny (le rôle PARENT passe par le portail dédié)
                return nil, fmt.Errorf("accès refusé")
        }
        return &session, nil
}

// UpsertGradeRequest — payload pour créer/modifier une note (single)
type UpsertGradeRequest struct {
        StudentID string  `json:"student_id"`
        SubjectID string  `json:"subject_id"`
        SessionID string  `json:"session_id"`
        Value     float64 `json:"value"` // MinScore à MaxScore (dépend du niveau + matière)
}

// UpsertGrade crée ou met à jour une note (mode brouillon par défaut).
// La note est validée dynamiquement selon le barème de la matière+niveau de
// la classe de l'élève (cahier des charges §3 Module 2 : CP=/10, CE=/30,
// CM=/50 ; exceptions Dictée CE=/10, Dictée CM=/20, EPS CM=/20).
func UpsertGrade(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: saisie note → invalidate cache dashboard
        var req UpsertGradeRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.StudentID == "" || req.SubjectID == "" || req.SessionID == "" {
                middleware.JSONError(w, "student_id, subject_id et session_id requis", http.StatusBadRequest)
                return
        }

        // Vérifier l'accès à la session + que la saisie est possible (open ou
        // closed — verrou définitif uniquement à la validation)
        session, err := getSessionForUser(r, req.SessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        if !sessionWritable(session.Status) {
                middleware.JSONError(w, "saisie fermée : statut session = "+session.Status, http.StatusForbidden)
                return
        }

        // Récupérer l'élève puis sa classe pour déterminer le barème (niveau)
        var student models.Student
        if err := database.DB.First(&student, "id = ?", req.StudentID).Error; err != nil {
                middleware.JSONError(w, "élève introuvable", http.StatusBadRequest)
                return
        }
        var cls models.Class
        if err := database.DB.First(&cls, "id = ?", student.ClassID).Error; err != nil {
                middleware.JSONError(w, "classe de l'élève introuvable", http.StatusBadRequest)
                return
        }
        // Vérifier que l'élève appartient bien à l'école de la session — ou,
        // pour une session EXAMEN BLANC GLOBALE, à une école d'un centre OUVERT
        // dans la session (le directeur est en outre limité à SON centre).
        if session.SchoolID == "" {
                if !globalSessionSchoolAllowed(ctxRole(r), ctxSchoolID(r), ctxCenterID(r), session.ID, cls.SchoolID) {
                        middleware.JSONError(w, "l'école de l'élève n'est pas dans un centre d'examen ouvert pour cette session", http.StatusBadRequest)
                        return
                }
        } else if cls.SchoolID != session.SchoolID {
                middleware.JSONError(w, "l'élève n'appartient pas à l'école de la session", http.StatusBadRequest)
                return
        }
        // Vérifier que la classe de l'élève n'est pas exemptée
        if isExempted(session.ID, cls.ID, cls.Level) {
                middleware.JSONError(w, "la classe de cet élève est exemptée de cette session", http.StatusForbidden)
                return
        }

        // v26 — « chaque enseignant donne des notes à SES élèves » : l'adjoint(e)
        // au directeur ne saisit que dans SA classe (teacher_id ou repli cours
        // tenu du dossier — cf. teacherOwnsClass). Le directeur garde TOUTE son
        // école (contrôle élève ∈ école de la session ci-dessus), l'admin tout.
        if ctxRole(r) == "teacher" && !teacherOwnsClass(ctxUserID(r), cls) {
                middleware.JSONError(w, "accès refusé : vous ne saisissez que les notes des élèves de votre classe", http.StatusForbidden)
                return
        }

        minScore, maxScore := getGradeScale(cls.Level, req.SubjectID)
        if req.Value < float64(minScore) || req.Value > float64(maxScore) {
                middleware.JSONError(w, fmt.Sprintf("la note doit être comprise entre %d et %d (barème %s)", minScore, maxScore, cls.Level), http.StatusBadRequest)
                return
        }

        // Upsert : chercher une note existante
        var grade models.Grade
        result := database.DB.Where(
                "student_id = ? AND subject_id = ? AND session_id = ?",
                req.StudentID, req.SubjectID, req.SessionID,
        ).First(&grade)

        // En mode brouillon (sauf si session validated où on force is_draft=false)
        isDraft := session.Status != "validated"

        if result.Error != nil {
                // Création
                grade = models.Grade{
                        StudentID: req.StudentID,
                        SubjectID: req.SubjectID,
                        SessionID: req.SessionID,
                        Value:     req.Value,
                        IsDraft:   isDraft,
                        UpdatedAt: time.Now(),
                }
                if err := database.DB.Create(&grade).Error; err != nil {
                        middleware.JSONError(w, "erreur création note", http.StatusInternalServerError)
                        return
                }
        } else {
                // Mise à jour
                grade.Value = req.Value
                grade.IsDraft = isDraft
                grade.UpdatedAt = time.Now()
                if err := database.DB.Save(&grade).Error; err != nil {
                        middleware.JSONError(w, "erreur mise à jour note", http.StatusInternalServerError)
                        return
                }
        }

        // Fix E : recompute la moyenne précalculée de l'élève pour la session (sync).
        _ = recomputeStudentSessionResult(req.StudentID, req.SessionID)

        jsonResponse(w, http.StatusOK, grade)
}

// BulkGradeItem — un item du bulk save
type BulkGradeItem struct {
        StudentID string  `json:"student_id"`
        SubjectID string  `json:"subject_id"`
        Value     float64 `json:"value"`
}

// BulkGradeRequest — payload pour sauvegarder plusieurs notes d'un coup
// (optimisé pour la grille tableur — sauvegarde automatique)
type BulkGradeRequest struct {
        SessionID string          `json:"session_id"`
        Grades    []BulkGradeItem `json:"grades"`
}

// BulkUpsertGrades sauvegarde un lot de notes en une seule transaction.
// C'est l'endpoint utilisé par l'auto-save de la grille tableur.
//
// La réponse inclut les notes TELLES QU'ENREGISTRÉES (avec leurs ID réels) :
// le frontend les fusionne dans son cache local — la moyenne de la grille
// reste juste sans rechargement (moyenne « au fur et à mesure » de la saisie).
//
// Avec l'Approche A, les élèves peuvent appartenir à différentes classes de
// l'école (CP1, CP2, CE1, ...). Le barème est déterminé par le niveau de la
// classe de chaque élève. Les élèves dont la classe est exemptée sont ignorés
// (skipped_exempted).
func BulkUpsertGrades(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: saisie note → invalidate cache dashboard
        var req BulkGradeRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.SessionID == "" {
                middleware.JSONError(w, "session_id requis", http.StatusBadRequest)
                return
        }

        // Vérifier l'accès + saisie possible (open ou closed — verrou à la
        // validation uniquement)
        session, err := getSessionForUser(r, req.SessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        if !sessionWritable(session.Status) {
                middleware.JSONError(w, "saisie fermée : statut = "+session.Status, http.StatusForbidden)
                return
        }

        // Récupérer la classe de chaque élève (cache pour éviter les requêtes
        // redondantes). On valide en passant : barème + exemption + école.
        type studentCtx struct {
                class    models.Class
                exempted bool
        }
        studentCache := make(map[string]studentCtx, len(req.Grades))
        for _, g := range req.Grades {
                if g.StudentID == "" || g.SubjectID == "" {
                        middleware.JSONError(w, "student_id et subject_id requis pour chaque note", http.StatusBadRequest)
                        return
                }
                if _, ok := studentCache[g.StudentID]; ok {
                        continue
                }
                var st models.Student
                if err := database.DB.First(&st, "id = ?", g.StudentID).Error; err != nil {
                        middleware.JSONError(w, fmt.Sprintf("élève introuvable: %s", g.StudentID), http.StatusBadRequest)
                        return
                }
                var c models.Class
                if err := database.DB.First(&c, "id = ?", st.ClassID).Error; err != nil {
                        middleware.JSONError(w, fmt.Sprintf("classe introuvable pour l'élève: %s", g.StudentID), http.StatusBadRequest)
                        return
                }
                // École de l'élève : école de la session — ou, pour une session EXAMEN
                // BLANC GLOBALE, école d'un centre OUVERT (directeur : SON centre).
                if session.SchoolID == "" {
                        if !globalSessionSchoolAllowed(ctxRole(r), ctxSchoolID(r), ctxCenterID(r), session.ID, c.SchoolID) {
                                middleware.JSONError(w, fmt.Sprintf("l'école de l'élève %s n'est pas dans un centre d'examen ouvert pour cette session", g.StudentID), http.StatusBadRequest)
                                return
                        }
                } else if c.SchoolID != session.SchoolID {
                        middleware.JSONError(w, fmt.Sprintf("l'élève %s n'appartient pas à l'école de la session", g.StudentID), http.StatusBadRequest)
                        return
                }
                // v26 — « chaque enseignant donne des notes à SES élèves » : comme
                // UpsertGrade, l'adjoint(e) au directeur ne note que les élèves de
                // sa classe (le directeur garde toute l'école, l'admin tout).
                if ctxRole(r) == "teacher" && !teacherOwnsClass(ctxUserID(r), c) {
                        middleware.JSONError(w, fmt.Sprintf("accès refusé : l'élève %s n'est pas de votre classe", g.StudentID), http.StatusForbidden)
                        return
                }
                studentCache[g.StudentID] = studentCtx{
                        class:    c,
                        exempted: isExempted(session.ID, c.ID, c.Level),
                }
        }

        // Valider toutes les notes AVANT de commencer la transaction
        // (validation dynamique selon le barème de chaque matière + niveau de
        // la classe de l'élève). On ignore les élèves exemptés à ce stade.
        for _, g := range req.Grades {
                ctx := studentCache[g.StudentID]
                if ctx.exempted {
                        continue // sera ignoré dans la transaction
                }
                minScore, maxScore := getGradeScale(ctx.class.Level, g.SubjectID)
                if g.Value < float64(minScore) || g.Value > float64(maxScore) {
                        middleware.JSONError(w, fmt.Sprintf("note invalide : %v (doit être %d-%d, barème %s)", g.Value, minScore, maxScore, ctx.class.Level), http.StatusBadRequest)
                        return
                }
        }

        // Transaction : tout ou rien
        tx := database.DB.Begin()
        if tx.Error != nil {
                middleware.JSONError(w, "erreur initialisation transaction", http.StatusInternalServerError)
                return
        }

        isDraft := session.Status != "validated"
        now := time.Now()
        saved := 0
        updated := 0
        skippedExempted := 0
        affected := make([]models.Grade, 0, len(req.Grades))

        for _, g := range req.Grades {
                ctx := studentCache[g.StudentID]
                if ctx.exempted {
                        skippedExempted++
                        continue
                }

                var existing models.Grade
                result := tx.Where(
                        "student_id = ? AND subject_id = ? AND session_id = ?",
                        g.StudentID, g.SubjectID, req.SessionID,
                ).First(&existing)

                if result.Error != nil {
                        // Création
                        grade := models.Grade{
                                StudentID: g.StudentID,
                                SubjectID: g.SubjectID,
                                SessionID: req.SessionID,
                                Value:     g.Value,
                                IsDraft:   isDraft,
                                UpdatedAt: now,
                        }
                        if err := tx.Create(&grade).Error; err != nil {
                                tx.Rollback()
                                middleware.JSONError(w, "erreur création note", http.StatusInternalServerError)
                                return
                        }
                        saved++
                        affected = append(affected, grade)
                } else {
                        // Mise à jour (uniquement si la valeur a changé)
                        if existing.Value != g.Value {
                                existing.Value = g.Value
                                existing.IsDraft = isDraft
                                existing.UpdatedAt = now
                                if err := tx.Save(&existing).Error; err != nil {
                                        tx.Rollback()
                                        middleware.JSONError(w, "erreur mise à jour note", http.StatusInternalServerError)
                                        return
                                }
                                updated++
                        }
                        affected = append(affected, existing)
                }
        }

        if err := tx.Commit().Error; err != nil {
                middleware.JSONError(w, "erreur commit transaction", http.StatusInternalServerError)
                return
        }

        // Fix E : recompute les moyennes précalculées pour la session (toutes les
        // notes de la session sont impactées — batch recompute).
        // OPTIM STOCKAGE NEON : recompute SEULEMENT si au moins une note a
        // réellement été créée ou modifiée — un appel sans changement (valeur
        // identique, appel réseau redondant) ne réécrit plus la session entière.
        if saved > 0 || updated > 0 {
                _ = recomputeSessionResults(req.SessionID)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "status":           "ok",
                "session_id":       req.SessionID,
                "total_received":   len(req.Grades),
                "created":          saved,
                "updated":          updated,
                "skipped_exempted": skippedExempted,
                "skipped":          len(req.Grades) - saved - updated - skippedExempted,
                "grades":           affected,
        })
}

// DeleteGrade removes a single grade.
func DeleteGrade(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: saisie note → invalidate cache dashboard
        id := chi.URLParam(r, "id")
        var grade models.Grade
        if err := database.DB.First(&grade, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "note introuvable", http.StatusNotFound)
                return
        }
        // Vérifier l'accès à la session
        if _, err := getSessionForUser(r, grade.SessionID); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        // Session GLOBALE : la note doit appartenir à un élève d'une école d'un
        // centre ouvert (directeur : SON centre uniquement).
        if gsession, gerr := getSessionForUser(r, grade.SessionID); gerr == nil && gsession.SchoolID == "" {
                var st models.Student
                if err := database.DB.First(&st, "id = ?", grade.StudentID).Error; err == nil {
                        if !globalSessionSchoolAllowed(ctxRole(r), ctxSchoolID(r), ctxCenterID(r), gsession.ID, schoolOfStudent(st)) {
                                middleware.JSONError(w, "note hors des centres d'examen ouverts pour cette session", http.StatusForbidden)
                                return
                        }
                }
        }
        // Vérifier le statut de la session (open ou closed — verrou à la
        // validation uniquement)
        session, _ := getSessionForUser(r, grade.SessionID)
        if !sessionWritable(session.Status) {
                middleware.JSONError(w, "suppression impossible : session "+session.Status, http.StatusForbidden)
                return
        }
        if err := database.DB.Delete(&grade).Error; err != nil {
                middleware.JSONError(w, "erreur suppression", http.StatusInternalServerError)
                return
        }
        // Fix E : recompute la moyenne de l'élève (la note supprimée impacte sa moyenne).
        _ = recomputeStudentSessionResult(grade.StudentID, grade.SessionID)
        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// BulkDeleteGrades supprime EN MASSE les notes d'une session — « permettre
// d'effacer complètement les notes quand la saisie est erronée » (demande
// utilisateur). Complète l'effacement cellule par cellule (DeleteGrade) :
//
//   - une ligne entière (toutes les matières d'un élève) ;
//   - toute une classe ;
//   - toute la session (toutes les classes de l'école).
//
// Filtres optionnels (query params, combinables) :
//   - class_id   : uniquement les élèves de cette classe
//   - student_id : uniquement cet élève (efface SA ligne)
//   - subject_id : uniquement cette matière
//
// RBAC : accès session (getSessionForUser) + saisie possible (open ou closed —
// verrou définitif à la validation) ; l'enseignant est limité aux élèves de SA
// classe (teacherClassCondition — même scoping que la saisie). Les moyennes
// précalculées sont recalculées.
func BulkDeleteGrades(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache()
        sessionID := chi.URLParam(r, "sessionID")
        if sessionID == "" {
                middleware.JSONError(w, "session_id requis", http.StatusBadRequest)
                return
        }

        // Vérifier l'accès + saisie possible (open ou closed — verrou à la
        // validation uniquement)
        session, err := getSessionForUser(r, sessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }
        if !sessionWritable(session.Status) {
                middleware.JSONError(w, "suppression impossible : session "+session.Status, http.StatusForbidden)
                return
        }

        query := database.DB.Model(&models.Grade{}).Where("session_id = ?", session.ID)

        // Filtre classe : vérifier qu'elle appartient à l'école de la session
        if classID := r.URL.Query().Get("class_id"); classID != "" {
                var cls models.Class
                if err := database.DB.First(&cls, "id = ?", classID).Error; err != nil {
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
                        middleware.JSONError(w, "la classe n'appartient pas à l'école de la session", http.StatusBadRequest)
                        return
                }
                query = query.Where("student_id IN (SELECT id FROM students WHERE class_id = ?)", classID)
        }

        // Filtre élève : vérifier qu'il appartient à l'école de la session
        if studentID := r.URL.Query().Get("student_id"); studentID != "" {
                var st models.Student
                if err := database.DB.First(&st, "id = ?", studentID).Error; err != nil {
                        middleware.JSONError(w, "élève introuvable", http.StatusBadRequest)
                        return
                }
                var cls models.Class
                if err := database.DB.First(&cls, "id = ?", st.ClassID).Error; err != nil {
                        middleware.JSONError(w, "l'élève n'appartient pas à l'école de la session", http.StatusBadRequest)
                        return
                }
                // Session GLOBALE : l'élève doit appartenir à une école d'un
                // centre ouvert (directeur : SON centre uniquement).
                if session.SchoolID == "" {
                        if !globalSessionSchoolAllowed(ctxRole(r), ctxSchoolID(r), ctxCenterID(r), session.ID, cls.SchoolID) {
                                middleware.JSONError(w, "l'élève n'appartient pas à un centre d'examen ouvert pour cette session", http.StatusBadRequest)
                                return
                        }
                } else if cls.SchoolID != session.SchoolID {
                        middleware.JSONError(w, "l'élève n'appartient pas à l'école de la session", http.StatusBadRequest)
                        return
                }
                query = query.Where("student_id = ?", studentID)
        }

        // Session GLOBALE + directeur (« Tout effacer » sans filtre) : limiter
        // la suppression aux écoles de SON centre ouvert — un chef de centre
        // ne peut jamais effacer la saisie des AUTRES centres.
        if session.SchoolID == "" && ctxRole(r) == "director" {
                centerSchoolIDs := []string{}
                if own := schoolExamCenterID(ctxSchoolID(r)); own != "" {
                        database.DB.Model(&models.School{}).Where("exam_center_id = ?", own).
                                Pluck("id", &centerSchoolIDs)
                }
                if len(centerSchoolIDs) == 0 {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"status": "ok", "deleted": int64(0)})
                        return
                }
                query = query.Where(
                        "student_id IN (SELECT s.id FROM students s JOIN classes c ON s.class_id = c.id WHERE c.school_id IN ?)",
                        centerSchoolIDs)
        }

        // Filtre matière
        if subjectID := r.URL.Query().Get("subject_id"); subjectID != "" {
                query = query.Where("subject_id = ?", subjectID)
        }

        // « chaque enseignant donne des notes à SES élèves » : même scoping que
        // la saisie — l'adjoint(e) au directeur ne peut effacer que les notes des
        // élèves de SA classe (teacher_id OU cours tenu du dossier). La condition
        // référence classes.* : JOIN sans alias pour que la clause résolve.
        if ctxRole(r) == "teacher" {
                cond, condArgs := teacherClassCondition(ctxUserID(r))
                args := append([]interface{}{session.SchoolID}, condArgs...)
                query = query.Where(
                        "student_id IN (SELECT s.id FROM students s JOIN classes ON s.class_id = classes.id WHERE classes.school_id = ? AND "+cond+")",
                        args...,
                )
        }

        res := query.Delete(&models.Grade{})
        if res.Error != nil {
                middleware.JSONError(w, "erreur suppression", http.StatusInternalServerError)
                return
        }

        // Les moyennes précalculées changent → recompute pour toute la session
        // (idempotent — couvre les filtres classe et élève).
        // OPTIM STOCKAGE NEON : recompute SEULEMENT si au moins une note a été
        // supprimée — une suppression sans cible ne déclenche plus de réécriture.
        if res.RowsAffected > 0 {
                _ = recomputeSessionResults(sessionID)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "status":  "ok",
                "deleted": res.RowsAffected,
        })
}

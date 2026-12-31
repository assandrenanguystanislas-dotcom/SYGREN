package handlers

import (
        "encoding/json"
        "net/http"
        "strconv"
        "strings"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"
)

// jsonResponse writes a JSON response with the given status code.
func jsonResponse(w http.ResponseWriter, status int, data interface{}) {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(status)
        _ = json.NewEncoder(w).Encode(data)
}

// readQueryPagination extracts page & pageSize from query string.
// Defaults: page=1, pageSize=20. Max pageSize=100.
type Pagination struct {
        Page     int
        PageSize int
        Offset   int
}

func readQueryPagination(r *http.Request) Pagination {
        p := Pagination{Page: 1, PageSize: 20}
        if v := r.URL.Query().Get("page"); v != "" {
                if n, err := strconv.Atoi(v); err == nil && n > 0 {
                        p.Page = n
                }
        }
        if v := r.URL.Query().Get("pageSize"); v != "" {
                if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
                        p.PageSize = n
                }
        }
        p.Offset = (p.Page - 1) * p.PageSize
        return p
}

// ctxUserID extracts the authenticated user ID from the request context.
func ctxUserID(r *http.Request) string {
        if v, ok := r.Context().Value(middleware.CtxUserID).(string); ok {
                return v
        }
        return ""
}

// ctxRole extracts the authenticated user's role.
func ctxRole(r *http.Request) string {
        if v, ok := r.Context().Value(middleware.CtxRole).(string); ok {
                return v
        }
        return ""
}

// sessionWritable — la saisie des notes (ajout, modification, suppression)
// reste possible tant que la session n'est pas VALIDÉE : « la saisie des
// notes soit fermée qu'après validation » (demande utilisateur).
//   - open / closed : saisie possible (la clôture prépare la validation,
//     elle ne bloque plus la saisie) ;
//   - draft         : saisie pas encore ouverte ;
//   - validated     : verrouillée DÉFINITIVEMENT pour tout le monde (y
//     compris l'admin — cohérent avec le bandeau frontend) ;
//   - archived / cancelled : clôturées.
func sessionWritable(status string) bool {
        return status == "open" || status == "closed"
}

// ctxSchoolID extracts the school scope (director/teacher).
func ctxSchoolID(r *http.Request) string {
        if v, ok := r.Context().Value(middleware.CtxSchoolID).(string); ok {
                return v
        }
        return ""
}

// ctxIEPID extracts the IEP scope (inspector).
func ctxIEPID(r *http.Request) string {
        if v, ok := r.Context().Value(middleware.CtxIEPID).(string); ok {
                return v
        }
        return ""
}

// conseillerSectorID — v6 (session 34) : résout le SECTEUR D'ECOLES du
// conseiller courant (users.sector_id, lookup serveur — même convention que
// ConseillerStaff). Le périmètre sectoriel n'est JAMAIS lu depuis le JWT :
// une réaffectation est donc effective immédiatement, sans reconnexion.
//
// Retourne "" si le rôle n'est PAS conseiller ou si aucun secteur n'est
// affecté — les handlers doivent alors renvoyer une réponse vide ou un 403
// (jamais un périmètre élargi).
func conseillerSectorID(r *http.Request) string {
        if ctxRole(r) != models.RoleConseiller {
                return ""
        }
        var me models.User
        if err := database.DB.Select("sector_id").First(&me, "id = ?", ctxUserID(r)).Error; err != nil {
                return ""
        }
        if me.SectorID == nil {
                return ""
        }
        return *me.SectorID
}

// conseillerSectorSchoolIDs — IDs des écoles DU SECTEUR du conseiller
// courant ([] vide si rôle autre, secteur non affecté ou secteur sans
// école). Utilisé par les handlers dont le périmètre est une LISTE d'écoles
// (PDA : examens du plan rattachés à une école).
func conseillerSectorSchoolIDs(r *http.Request) []string {
        sectorID := conseillerSectorID(r)
        if sectorID == "" {
                return []string{}
        }
        var ids []string
        if err := database.DB.Model(&models.School{}).
                Where("sector_id = ?", sectorID).Pluck("id", &ids).Error; err != nil {
                return []string{}
        }
        if ids == nil {
                ids = []string{}
        }
        return ids
}

// matriculeOrNA retourne la valeur du matricule s'il est non nil,
// sinon "N/A". Utilisé pour les réponses JSON destinées à l'affichage.
func matriculeOrNA(m *string) string {
        if m == nil || strings.TrimSpace(*m) == "" {
                return "N/A"
        }
        return *m
}

// monthLabelFR retourne le nom français du mois (1-12) pour les
// libellés de session/évaluation. Historiquement défini dans
// report_cards.go (supprimé lors du passage 100 % impression A5) —
// déplacé ici car dashboard.go l'utilise.
func monthLabelFR(month int) string {
        months := []string{
                "Janvier", "Février", "Mars", "Avril", "Mai", "Juin",
                "Juillet", "Août", "Septembre", "Octobre", "Novembre", "Décembre",
        }
        if month >= 1 && month <= 12 {
                return months[month-1]
        }
        return "—"
}

// resolveClassTeacherName retourne le nom du TENANT DU COURS d'une classe
// — partagé par le document officiel « Resultats de fin d'année » (Le
// tenant du cours), le bulletin individuel (Le Maître chargé du cours) et
// les relevés/bulletins A5 (Appréciation et Visa du Maître) :
//  1. PRIORITÉ : l'utilisateur affecté à la classe (classes.teacher_id —
//     quel que soit son rôle : un directeur peut tenir une classe, RBAC) ;
//  2. REPLI (v25 — 4 classes sur 582 seulement ont un teacher_id) :
//     l'enseignant ACTIF de la même école dont le COURS TENU (users.cours,
//     bande déroulante CP1..CM2 du dossier personnel, cf.
//     handlers/personnel.go) correspond au nom de la classe (ex :
//     cours='CM2' pour la classe CM2).
//
// Noms nettoyés (TrimSpace) ; champs existants : AUCUNE migration Neon.
func resolveClassTeacherName(cls models.Class) string {
        teacherName := ""
        if cls.TeacherID != nil && *cls.TeacherID != "" {
                var t models.User
                if err := database.DB.Select("full_name").First(&t, "id = ?", *cls.TeacherID).Error; err == nil {
                        teacherName = strings.TrimSpace(t.FullName)
                }
        }
        if strings.TrimSpace(teacherName) != "" {
                return teacherName
        }
        var t models.User
        if err := database.DB.Select("full_name").
                Where("school_id = ? AND role = ? AND active = ? AND UPPER(cours) = ?",
                        cls.SchoolID, models.RoleTeacher, true,
                        strings.ToUpper(strings.TrimSpace(cls.Name))).
                Order("created_at ASC").First(&t).Error; err == nil {
                teacherName = strings.TrimSpace(t.FullName)
        }
        return teacherName
}

// === Scoping « les élèves de MON cours » (adjoints au directeur) ===
//
// Demande utilisateur : « permettre à ce que les adjoints au directeur
// aient leurs élèves afin que lors des saisies des notes, chaque
// enseignant soit capable de donner des notes à ses élèves — l'enseignant
// de CP1 a ses élèves et ainsi de suite — le directeur a tous les élèves
// de l'école ».
//
// Dans SYGREN le rôle teacher = l'adjoint(e) au directeur. Or la vraie
// affectation d'un adjoint à son cours vit dans le DOSSIER (users.cours,
// bande déroulante CP1..CM2 — cf. handlers/personnel.go) : sur Neon,
// 4 classes actives sur 754 seulement ont un teacher_id affecté, contre
// 286 enseignants actifs dont le cours tenu correspond au nom d'une
// classe active de leur école. Le scoping des classes/élèves/notes suit
// donc la MÊME résolution que resolveClassTeacherName ci-dessus :
//  1. PRIORITÉ : affectation explicite (classes.teacher_id = utilisateur) ;
//  2. REPLI : classe ACTIVE de la MÊME école dont le nom correspond au
//     cours tenu du dossier (UPPER(classes.name) = UPPER(users.cours)).
//
// Aucune migration Neon (champs existants, 100 % lecture du dossier).

// teacherCoursScope retourne le cours tenu (users.cours, nettoyé) et
// l'école (users.school_id) du dossier de l'utilisateur — "" si absents.
func teacherCoursScope(userID string) (cours, schoolID string) {
        if strings.TrimSpace(userID) == "" {
                return "", ""
        }

        var u models.User
        if err := database.DB.Select("cours, school_id").First(&u, "id = ?", userID).Error; err != nil {
                return "", ""
        }

        if u.Cours != nil {
                cours = strings.TrimSpace(*u.Cours)
        }
        if u.SchoolID != nil {
                schoolID = strings.TrimSpace(*u.SchoolID)
        }
        return cours, schoolID
}

// teacherClassCondition construit la condition SQL « classes enseignées
// par cet utilisateur » (priorité teacher_id, repli cours tenu du dossier
// dans la même école). La clause est parenthésée : elle s'enchîne sans
// ambiguïté avec les autres filtres (AND). École ou cours absents du
// dossier → repli impossible → teacher_id seul (comportement historique).
func teacherClassCondition(userID string) (string, []interface{}) {
        cours, schoolID := teacherCoursScope(userID)
        if cours != "" && schoolID != "" {
                return "(classes.teacher_id = ? OR (classes.school_id = ? AND UPPER(TRIM(classes.name)) = UPPER(?)))",
                        []interface{}{userID, schoolID, strings.ToUpper(cours)}
        }
        return "classes.teacher_id = ?", []interface{}{userID}
}

// teacherOwnsClass — contrôle EN MÉMOIRE (handlers de saisie des notes) :
// l'enseignant ne note que les élèves de SA classe (teacher_id ou repli
// cours tenu dans la même école). Le directeur/admin ne passe PAS ici.
func teacherOwnsClass(userID string, cls models.Class) bool {
        if cls.TeacherID != nil && *cls.TeacherID == userID {
                return true
        }
        cours, schoolID := teacherCoursScope(userID)
        return cours != "" && schoolID != "" && cls.SchoolID == schoolID &&
                strings.EqualFold(strings.TrimSpace(cls.Name), cours)
}

// schoolOfStudent — école d'un élève (via sa classe). "" si introuvable.
// Utilisé par les contrôles des sessions EXAMEN BLANC GLOBALES (la note est
// rattachée à un élève ; son école doit appartenir à un centre ouvert).
func schoolOfStudent(st models.Student) string {
        var cls models.Class
        if err := database.DB.Select("school_id").
                First(&cls, "id = ?", st.ClassID).Error; err != nil {
                return ""
        }
        return cls.SchoolID
}

// examBlancDirectorName — nom inscrit dans la case « Le Directeur » des
// relevés de notes et synthèses d'une session EXAMEN BLANC (« le centre
// regroupe un ensemble d'écoles... son nom est inscrit sur tous les
// relevés de ce centre ») :
//
//  1. nom recueilli par le formulaire « Chef de centre » de CETTE session
//     (evaluation_sessions.chef_centre_name) — prioritaire ;
//  2. sinon OUVERTURE du centre de l'école dans CETTE session
//     (session_exam_centers.chef_centre_name — sessions EXAMEN BLANC
//     GLOBALES : le chef de centre ouvre son centre et son nom enclenche
//     toutes les écoles du centre) ;
//  3. sinon chef désigné au niveau du CENTRE auquel l'école est rattachée
//     (module Écoles, schools.exam_center_id → exam_centers.chef_centre_name) :
//     TOUTES les écoles du centre affichent le même chef, même si seule une
//     session du centre a servi à le désigner ;
//  4. sinon repli sur le centre choisi sur la session
//     (evaluation_sessions.exam_center_id) ;
//  5. sinon "" — les documents restent signés par le directeur de l'école
//     (comportement historique).
//
// Le résultat est VIDE hors exam_blanc : les compositions continuent d'être
// signées par le directeur de l'école, sans exception.
func examBlancDirectorName(session *models.EvaluationSession, school *models.School) string {
        if session == nil || session.EvalType != "exam_blanc" {
                return ""
        }
        if n := strings.TrimSpace(session.ChefCentreName); n != "" {
                return n
        }
        if school != nil && school.ExamCenterID != nil && *school.ExamCenterID != "" {
                // 2. Ouverture du centre de l'école dans CETTE session (sessions
                // globales — « l'ouverture d'un centre enclenche toutes les
                // écoles d'un centre avec un chef de centre commun »).
                var sec models.SessionExamCenter
                if err := database.DB.Select("chef_centre_name").
                        First(&sec, "session_id = ? AND exam_center_id = ? AND chef_centre_name != ''",
                                session.ID, *school.ExamCenterID).Error; err == nil {
                        if n := strings.TrimSpace(sec.ChefCentreName); n != "" {
                                return n
                        }
                }
                // 3. Chef mémorisé au niveau du centre.
                var ec models.ExamCenter
                if err := database.DB.Select("chef_centre_name").
                        First(&ec, "id = ?", *school.ExamCenterID).Error; err == nil {
                        if n := strings.TrimSpace(ec.ChefCentreName); n != "" {
                                return n
                        }
                }
        }
        if session.ExamCenterID != nil && *session.ExamCenterID != "" {
                var ec models.ExamCenter
                if err := database.DB.Select("chef_centre_name").
                        First(&ec, "id = ?", *session.ExamCenterID).Error; err == nil {
                        if n := strings.TrimSpace(ec.ChefCentreName); n != "" {
                                return n
                        }
                }
        }
        return ""
}

// sessionCenterOpened — participation d'un CENTRE dans une session
// (session_exam_centers) : vrai si le centre a été OUVERT dans la session
// (« l'ouverture d'un centre enclenche toutes les écoles d'un centre »).
// Renvoie la participation (nom du chef commun) quand elle existe.
func sessionCenterOpened(sessionID, centerID string) (*models.SessionExamCenter, bool) {
        if sessionID == "" || centerID == "" {
                return nil, false
        }
        var sec models.SessionExamCenter
        if err := database.DB.First(&sec, "session_id = ? AND exam_center_id = ?",
                sessionID, centerID).Error; err != nil {
                return nil, false
        }
        return &sec, true
}

// schoolExamCenterID — centre d'examen de rattachement d'une école
// (schools.exam_center_id, module Écoles). "" si l'école est hors centre.
func schoolExamCenterID(schoolID string) string {
        if schoolID == "" {
                return ""
        }
        var s models.School
        if err := database.DB.Select("exam_center_id").
                First(&s, "id = ?", schoolID).Error; err != nil {
                return ""
        }
        if s.ExamCenterID == nil {
                return ""
        }
        return *s.ExamCenterID
}

// schoolOpenedCenterForSession — école OUVERTE pour une session GLOBALE :
// l'école est rattachée à un centre qui a été ouvert dans la session
// (session_exam_centers). C'est la porte d'entrée de la saisie des examens
// blancs globaux — une école d'un centre non ouvert ne participe pas.
func schoolOpenedCenterForSession(sessionID, schoolID string) (*models.SessionExamCenter, bool) {
        return sessionCenterOpened(sessionID, schoolExamCenterID(schoolID))
}

// openedCenterSchoolIDs — écoles des centres OUVERTS dans une session
// (base du calcul des résultats des sessions globales : les classes de ces
// écoles participent à la session).
func openedCenterSchoolIDs(sessionID string) []string {
        var centerIDs []string
        database.DB.Model(&models.SessionExamCenter{}).
                Where("session_id = ?", sessionID).
                Pluck("exam_center_id", &centerIDs)
        if len(centerIDs) == 0 {
                return nil
        }
        var ids []string
        database.DB.Model(&models.School{}).
                Where("exam_center_id IN ?", centerIDs).
                Pluck("id", &ids)
        return ids
}

// globalSessionSchoolAllowed — périmètre d'une école dans une session
// EXAMEN BLANC GLOBALE : l'école doit appartenir à un centre OUVERT dans la
// session ; le directeur est en outre limité aux écoles de SON centre
// (admin/inspection : tous les centres ouverts). L'enseignant est refusé.
// Examens blancs par CENTRE : userCenterID est le centre porté par le code
// du président connecté (rôle center_president — "" pour les autres rôles).
func globalSessionSchoolAllowed(role, userSchoolID, userCenterID, sessionID, schoolID string) bool {
        if schoolID == "" {
                return false
        }
        sec, ok := schoolOpenedCenterForSession(sessionID, schoolID)
        if !ok {
                return false // école d'un centre non ouvert (ou hors centre)
        }
        if role == "admin" || role == "inspector" {
                return true
        }
        if role == "director" {
                // Le chef de centre ne travaille que dans SON centre.
                return userSchoolID != "" && schoolExamCenterID(userSchoolID) == sec.ExamCenterID
        }
        if role == models.RoleCenterPresident {
                // Le président (code) ne travaille que dans le centre de SON code,
                // ouvert dans la session — « le code permettra à chaque président
                // de centre d'avoir accès à son centre ».
                return userCenterID != "" && schoolExamCenterID(schoolID) == userCenterID &&
                        sec.ExamCenterID == userCenterID
        }
        return false
}

// sameExamCenter — vrai si les DEUX écoles sont distinctes et rattachées au
// MÊME centre d'examen (module Écoles, schools.exam_center_id). Base de
// l'extension « chef de centre » de la saisie des notes : « lorsque le chef
// de centre choisit le centre et écrit son nom, toutes les écoles de ce
// centre s'affichent pour la saisie des notes » — le directeur d'une école
// d'un centre accède aux examens blancs des autres écoles du même centre.
// Deux faux sécurisent les cas limites : école inconnue, sans centre, ou
// identique (déjà couverte par le périmètre propre de l'école).
func sameExamCenter(schoolA, schoolB string) bool {
        if schoolA == "" || schoolB == "" || schoolA == schoolB {
                return false
        }
        var a, b models.School
        if err := database.DB.Select("exam_center_id").
                First(&a, "id = ?", schoolA).Error; err != nil {
                return false
        }
        if err := database.DB.Select("exam_center_id").
                First(&b, "id = ?", schoolB).Error; err != nil {
                return false
        }
        return a.ExamCenterID != nil && *a.ExamCenterID != "" &&
                b.ExamCenterID != nil && *a.ExamCenterID == *b.ExamCenterID
}

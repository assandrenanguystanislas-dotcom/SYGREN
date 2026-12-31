package handlers

// === Palmarès — TOP 10 des meilleurs élèves par niveau (CP1..CM2),
// sexe par sexe (1 tableau FILLES + 1 tableau GARÇONS), après chaque
// COMPOSITION et EXAMEN BLANC (Task 70) ===
//
// Principe : les moyennes PRÉCALCULÉES de student_session_results
// (recomputeStudentSessionResult — Fix E) sont agrégées sur TOUTES les
// sessions terminées d'un même événement d'évaluation
// (eval_type + eval_number + year), puis classées PAR NIVEAU FIN (nom de
// la classe : CP1, CP2, ..., CM2) et PAR SEXE, dans le périmètre ÉCOLE de
// l'utilisateur :
//   - admin / inspector  : toute la DREN (toutes les écoles)
//   - conseiller         : les écoles de SON secteur (users.sector_id)
//   - director / teacher : SON école
//
// SESSIONS GLOBALES (Examen Blanc réseau — school_id = '') : la session
// couvre TOUTES les écoles des centres ouverts. Elle est incluse dans
// l'événement pour TOUS les rôles dès que l'utilisateur a un périmètre
// représenté dans les résultats, mais le classement reste limité aux
// écoles DU PÉRIMÈTRE (filtrage classe → école) : « chaque école doit être
// capable de consulter et voir les résultats de l'examen blanc de son
// école respective » — le directeur voit le top 10 de SON école (rangs
// recalculés dans son périmètre), le conseiller les écoles de son secteur,
// l'admin/l'inspection le classement réseau complet. Le compteur « N
// écoles » reflète le périmètre (1 pour un directeur, réseau pour admin).
//
// Barèmes : échelle par niveau à la source (formule école — CP : Moyenne =
// Σ notes / Σ coefficients → /10 ; CE et CM : Σ notes / (Σ coefficients / 2)
// → /20) : le classement compare des moyennes homogènes (même échelle
// au sein d'un niveau).
//
// Rangs PARTAGÉS en cas d'égalité de moyenne (convention des
// classements officiels : 1, 2, 2, 4...) ; seuls les rangs <= 10 sont
// retenus — les ex-æquo de la 10e place sont donc inclus.
// Départage à moyenne égale : ordre alphabétique (déterministe).
//
// EPS : déjà gérée en amont (exam_blanc CM2 uniquement) par le calcul
// des moyennes — ce palmarès ne fait que lire student_session_results.
//
// RBAC : lecture pour tous les rôles authentifiés (même convention que
// /api/computation/session/{id} — « Read-only for all authed, RBAC par
// périmètre dans le handler ») ; default-deny conservé (le rôle PARENT
// passe par le portail dédié et n'accède pas à ces routes).

import (
        "fmt"
        "math"
        "net/http"
        "sort"
        "strconv"
        "strings"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"

        "gorm.io/gorm"
)

// palmaresEntry — une ligne du palmarès (colonnes demandées :
// MATRICULE ; ECOLE ; SECTEUR ; NOM ET PRENOMS ; MOYENNE ; RANG).
type palmaresEntry struct {
        Rank         int     `json:"rank"`
        Matricule    string  `json:"matricule"`
        School       string  `json:"school"`
        Sector       string  `json:"sector"`
        FullName     string  `json:"full_name"` // NOM + prénoms (convention de l'appli)
        Average      float64 `json:"average"`
        AverageScale int     `json:"average_scale"` // 10 (CP) ou 20 (CE/CM)
}

// palmaresLevel — les deux tableaux d'un niveau (FILLES / GARÇONS).
type palmaresLevel struct {
        Level   string          `json:"level"`
        Filles  []palmaresEntry `json:"filles"`
        Garcons []palmaresEntry `json:"garcons"`
}

// palmaresEvent — un événement d'évaluation classable
// (type + numéro + année ; 1 ligne = N sessions, 1 par école).
type palmaresEvent struct {
        EvalType   string `json:"eval_type"`
        EvalNumber int    `json:"eval_number"`
        Year       int    `json:"year"`
        Schools    int64  `json:"schools"`
}

// palmaresEventInfo — événement du palmarès renvoyé.
type palmaresEventInfo struct {
        EvalType   string `json:"eval_type"`
        EvalNumber int    `json:"eval_number"`
        Year       int    `json:"year"`
        Schools    int    `json:"schools"`
        Students   int    `json:"students"` // élèves classés (avec moyenne) avant top 10
}

// palmaresStatuses — sessions terminées uniquement : une évaluation ne
// produit un palmarès qu'une fois clôturée (closed), validée
// (validated) ou archivée (archived) — jamais draft/open/cancelled.
var palmaresStatuses = []string{"closed", "validated", "archived"}

// palmaresHasResultsSQL — sous-requête de participation à une session
// GLOBALE : au moins une moyenne classable (has_average) dans une classe
// dont l'école satisfait la condition passée (%s — filtrage du périmètre).
const palmaresHasResultsSQL = "SELECT 1 FROM student_session_results sr " +
        "JOIN classes c ON c.id = sr.class_id " +
        "WHERE sr.session_id = evaluation_sessions.id AND sr.has_average = ? AND "

// palmaresScope — périmètre SQL des sessions visibles par l'utilisateur
// (même scoping que ListSessions : LEFT JOIN schools + filtre par rôle).
// Les SESSIONS GLOBALES (school_id = '' — examen blanc réseau) sont
// visibles dès que le périmètre de l'utilisateur est représenté dans les
// résultats (école du directeur présente, secteur du conseiller présent) ;
// le classement reste de toute façon filtré par école dans GetPalmares.
// Renvoie (query, false) si un périmètre s'applique ; (nil, true) si le
// périmètre est VIDE (conseiller sans secteur, directeur sans école) —
// le handler répond alors une liste vide, sans erreur.
func palmaresScope(r *http.Request) (*gorm.DB, bool) {
        role := ctxRole(r)
        q := database.DB.Model(&models.EvaluationSession{}).
                Joins("LEFT JOIN schools ON schools.id = evaluation_sessions.school_id").
                Where("evaluation_sessions.status IN ?", palmaresStatuses)
        switch role {
        case "director", "teacher":
                schoolID := ctxSchoolID(r)
                if schoolID == "" {
                        return nil, true
                }
                // Sessions de SON école + session GLOBALE dès que SON école
                // a des résultats classables.
                q = q.Where("(evaluation_sessions.school_id = ? OR (evaluation_sessions.school_id = '' AND EXISTS ("+
                        palmaresHasResultsSQL+"c.school_id = ?)))", schoolID, true, schoolID)
        case models.RoleConseiller:
                // v6 (session 34) — le conseiller consulte les écoles de SON
                // secteur (schools.sector_id). Aucun secteur → périmètre vide.
                sectorID := conseillerSectorID(r)
                if sectorID == "" {
                        return nil, true
                }
                // Sessions des écoles de son secteur + session GLOBALE dès
                // qu'UNE école de son secteur a des résultats.
                q = q.Where("(schools.sector_id = ? OR (evaluation_sessions.school_id = '' AND EXISTS ("+
                        palmaresHasResultsSQL+"c.school_id IN (SELECT id FROM schools WHERE sector_id = ?))))",
                        sectorID, true, sectorID)
        }
        // admin / inspector : toute la DREN (aucun filtre supplémentaire —
        // même convention que ListSessions) ; sessions globales incluses.
        return q, false
}

// palmaresEventAgg — agrégat SQL d'un événement (type + numéro + année).
type palmaresEventAgg struct {
        EvalType   string
        EvalNumber int
        Year       int
        Schools    int64
}

// ListPalmaresEvents — GET /api/computation/palmares/events
// Liste des événements d'évaluation classables du périmètre de
// l'utilisateur : évaluations avec au moins une session terminée,
// groupées par (eval_type, eval_number, year), avec le nombre d'écoles
// participantes. Les sessions GLOBALES (examen blanc réseau) comptent
// leurs écoles AVEC RÉSULTATS — dans le périmètre de l'utilisateur
// (directeur : son école ; conseiller : son secteur ; admin/inspection :
// réseau complet). Tri : année DESC, type (composition, exam_blanc,
// autres), numéro ASC.
func ListPalmaresEvents(w http.ResponseWriter, r *http.Request) {
        q, empty := palmaresScope(r)
        if empty {
                jsonResponse(w, http.StatusOK, map[string]interface{}{"events": []palmaresEvent{}, "count": 0})
                return
        }

        // 1) Sessions rattachées à une école (1 session = 1 école) :
        //    comptage direct des écoles distinctes.
        perSchool := []palmaresEventAgg{}
        if err := q.Where("evaluation_sessions.school_id <> ''").
                Select("evaluation_sessions.eval_type, evaluation_sessions.eval_number, evaluation_sessions.year, COUNT(DISTINCT evaluation_sessions.school_id) AS schools").
                Group("evaluation_sessions.eval_type, evaluation_sessions.eval_number, evaluation_sessions.year").
                Scan(&perSchool).Error; err != nil {
                middleware.JSONError(w, "erreur de lecture des évaluations", http.StatusInternalServerError)
                return
        }

        // 2) Sessions GLOBALES (school_id = '') : écoles réellement
        //    participantes (moyenne classable, classe → école), limitées au
        //    périmètre — un directeur compte SON école, un conseiller ses
        //    écoles, l'admin/inspection tout le réseau.
        global := []palmaresEventAgg{}
        gq := database.DB.Table("student_session_results sr").
                Joins("JOIN evaluation_sessions es ON es.id = sr.session_id").
                Joins("JOIN classes c ON c.id = sr.class_id").
                Where("es.school_id = '' AND es.status IN ? AND sr.has_average = ?", palmaresStatuses, true)
        switch ctxRole(r) {
        case "director", "teacher":
                if schoolID := ctxSchoolID(r); schoolID != "" {
                        gq = gq.Where("c.school_id = ?", schoolID)
                }
        case models.RoleConseiller:
                if sectorID := conseillerSectorID(r); sectorID != "" {
                        gq = gq.Where("c.school_id IN (SELECT id FROM schools WHERE sector_id = ?)", sectorID)
                }
        }
        if err := gq.
                Select("es.eval_type, es.eval_number, es.year, COUNT(DISTINCT c.school_id) AS schools").
                Group("es.eval_type, es.eval_number, es.year").
                Scan(&global).Error; err != nil {
                middleware.JSONError(w, "erreur de lecture des évaluations", http.StatusInternalServerError)
                return
        }

        // 3) Fusion des 2 agrégats (somme des écoles — une évaluation est
        //    soit globale soit par école : jamais les deux à la fois).
        byKey := map[string]*palmaresEvent{}
        order := []string{}
        add := func(t string, n int, y int, schools int64) {
                key := fmt.Sprintf("%s|%d|%d", t, n, y)
                if ev, ok := byKey[key]; ok {
                        ev.Schools += schools
                        return
                }
                byKey[key] = &palmaresEvent{EvalType: t, EvalNumber: n, Year: y, Schools: schools}
                order = append(order, key)
        }
        for _, ev := range perSchool {
                add(ev.EvalType, ev.EvalNumber, ev.Year, ev.Schools)
        }
        for _, ev := range global {
                add(ev.EvalType, ev.EvalNumber, ev.Year, ev.Schools)
        }
        events := make([]palmaresEvent, 0, len(order))
        for _, key := range order {
                events = append(events, *byKey[key])
        }
        // Tri du modèle SQL (année DESC, type composition → exam_blanc →
        // autres, numéro ASC).
        typeRank := func(t string) int {
                switch t {
                case "composition":
                        return 0
                case "exam_blanc":
                        return 1
                default:
                        return 2
                }
        }
        sort.Slice(events, func(i, j int) bool {
                if events[i].Year != events[j].Year {
                        return events[i].Year > events[j].Year
                }
                ri, rj := typeRank(events[i].EvalType), typeRank(events[j].EvalType)
                if ri != rj {
                        return ri < rj
                }
                return events[i].EvalNumber < events[j].EvalNumber
        })
        jsonResponse(w, http.StatusOK, map[string]interface{}{"events": events, "count": len(events)})
}

// GetPalmares — GET /api/computation/palmares?eval_type=&eval_number=&year=
// Top 10 PAR NIVEAU et PAR SEXE de l'événement demandé, à partir des
// moyennes précalculées de toutes les sessions terminées de
// l'événement (toutes écoles du périmètre confondues).
func GetPalmares(w http.ResponseWriter, r *http.Request) {
        evalType := r.URL.Query().Get("eval_type")
        evalNumber, errNum := strconv.Atoi(r.URL.Query().Get("eval_number"))
        year, errYear := strconv.Atoi(r.URL.Query().Get("year"))
        if evalType == "" || errNum != nil || errYear != nil || evalNumber <= 0 || year <= 0 {
                middleware.JSONError(w, "paramètres eval_type, eval_number et year requis", http.StatusBadRequest)
                return
        }

        q, empty := palmaresScope(r)
        sessions := []models.EvaluationSession{}
        if !empty {
                if err := q.Where(
                        "evaluation_sessions.eval_type = ? AND evaluation_sessions.eval_number = ? AND evaluation_sessions.year = ?",
                        evalType, evalNumber, year,
                ).Find(&sessions).Error; err != nil {
                        middleware.JSONError(w, "erreur de lecture des sessions", http.StatusInternalServerError)
                        return
                }
        }
        if empty || len(sessions) == 0 {
                jsonResponse(w, http.StatusOK, map[string]interface{}{
                        "event":   nil,
                        "levels":  []interface{}{},
                        "message": "Aucune session terminée (clôturée, validée ou archivée) pour cette évaluation dans votre périmètre.",
                })
                return
        }

        sessionIDs := make([]string, 0, len(sessions))
        for _, s := range sessions {
                sessionIDs = append(sessionIDs, s.ID)
        }

        // 1) Moyennes précalculées de toutes les sessions de l'événement.
        var results []models.StudentSessionResult
        if err := database.DB.Where("session_id IN ? AND has_average = ?", sessionIDs, true).
                Find(&results).Error; err != nil {
                middleware.JSONError(w, "erreur de lecture des résultats", http.StatusInternalServerError)
                return
        }

        // 2) Index élèves / classes / écoles / secteurs (4 requêtes, pas de N+1).
        studentIDSet := map[string]bool{}
        classIDSet := map[string]bool{}
        for _, res := range results {
                studentIDSet[res.StudentID] = true
                if res.ClassID != "" {
                        classIDSet[res.ClassID] = true
                }
        }
        studentsMap := map[string]models.Student{}
        if len(studentIDSet) > 0 {
                ids := make([]string, 0, len(studentIDSet))
                for id := range studentIDSet {
                        ids = append(ids, id)
                }
                var students []models.Student
                database.DB.Where("id IN ?", ids).Find(&students)
                for _, st := range students {
                        studentsMap[st.ID] = st
                }
        }
        classMap := map[string]models.Class{}
        if len(classIDSet) > 0 {
                ids := make([]string, 0, len(classIDSet))
                for id := range classIDSet {
                        ids = append(ids, id)
                }
                var classes []models.Class
                database.DB.Where("id IN ?", ids).Find(&classes)
                for _, c := range classes {
                        classMap[c.ID] = c
                }
        }
        // Écoles : celles des CLASSES des résultats (une session GLOBALE
        // n'a pas d'école propre — l'école de chaque élève vient de sa
        // classe, le nom affiché « ÉCOLE » doit donc être le sien).
        schoolMap := map[string]models.School{}
        schoolIDSet := map[string]bool{}
        for _, s := range sessions {
                if s.SchoolID != "" {
                        schoolIDSet[s.SchoolID] = true
                }
        }
        for _, c := range classMap {
                if c.SchoolID != "" {
                        schoolIDSet[c.SchoolID] = true
                }
        }
        if len(schoolIDSet) > 0 {
                ids := make([]string, 0, len(schoolIDSet))
                for id := range schoolIDSet {
                        ids = append(ids, id)
                }
                var schools []models.School
                database.DB.Where("id IN ?", ids).Find(&schools)
                for _, s := range schools {
                        schoolMap[s.ID] = s
                }
        }
        sectorIDSet := map[string]bool{}
        for _, s := range schoolMap {
                if s.SectorID != nil && *s.SectorID != "" {
                        sectorIDSet[*s.SectorID] = true
                }
        }
        sectorMap := map[string]string{}
        if len(sectorIDSet) > 0 {
                ids := make([]string, 0, len(sectorIDSet))
                for id := range sectorIDSet {
                        ids = append(ids, id)
                }
                var sectors []models.Sector
                database.DB.Where("id IN ?", ids).Find(&sectors)
                for _, sec := range sectors {
                        sectorMap[sec.ID] = sec.Name
                }
        }

        // 3) Meilleure moyenne par élève (un élève ne peut être classé
        //    qu'une fois — anomalies de données : sessions dupliquées du
        //    même événement pour la même école).
        type bestRec struct {
                avg     float64
                scale   int
                classID string
        }
        best := map[string]bestRec{}
        for _, res := range results {
                if cur, ok := best[res.StudentID]; !ok || res.Average > cur.avg {
                        best[res.StudentID] = bestRec{avg: res.Average, scale: res.AverageScale, classID: res.ClassID}
                }
        }

        // Périmètre ÉCOLE des résultats : les sessions GLOBALES (examen
        // blanc réseau) couvrent toutes les écoles participantes — le
        // classement n'agrège que les écoles DU PÉRIMÈTRE de l'utilisateur
        // (directeur/enseignant : SON école ; conseiller : son secteur ;
        // admin/inspection : réseau complet). Vide = aucun filtre.
        visibleSchools := map[string]bool{}
        switch ctxRole(r) {
        case "director", "teacher":
                if schoolID := ctxSchoolID(r); schoolID != "" {
                        visibleSchools[schoolID] = true
                }
        case models.RoleConseiller:
                if sectorID := conseillerSectorID(r); sectorID != "" {
                        var ids []string
                        database.DB.Model(&models.School{}).Where("sector_id = ?", sectorID).Pluck("id", &ids)
                        for _, id := range ids {
                                visibleSchools[id] = true
                        }
                }
        }

        // 4) Groupement (niveau fin = nom de classe, sexe F/M).
        filles := map[string][]palmaresEntry{}
        garcons := map[string][]palmaresEntry{}
        levelSet := map[string]bool{}
        rankedSchools := map[string]bool{} // écoles représentées dans le classement
        studentsRanked := 0
        for studentID, rec := range best {
                st, ok := studentsMap[studentID]
                if !ok {
                        continue
                }
                cls, ok := classMap[rec.classID]
                if !ok {
                        continue
                }
                school := schoolMap[cls.SchoolID]
                // Filtrage par école du périmètre (sessions globales).
                if len(visibleSchools) > 0 && !visibleSchools[school.ID] {
                        continue
                }
                // Niveau fin = NOM de la classe (CP1..CM2) — class_level ne
                // porte que le cycle (CP/CE/CM, ancien format).
                level := strings.TrimSpace(cls.Name)
                if level == "" {
                        level = strings.TrimSpace(cls.Level)
                }
                if level == "" {
                        continue
                }
                gender := strings.ToUpper(strings.TrimSpace(st.Gender))
                sector := ""
                if school.SectorID != nil {
                        sector = sectorMap[*school.SectorID]
                }
                entry := palmaresEntry{
                        Matricule:    matriculeOrNA(st.Matricule),
                        School:       school.Name,
                        Sector:       sector,
                        FullName:     fmt.Sprintf("%s %s", st.LastName, st.FirstName),
                        Average:      math.Round(rec.avg*100) / 100,
                        AverageScale: rec.scale,
                }
                levelSet[level] = true
                rankedSchools[school.ID] = true
                studentsRanked++
                switch gender {
                case "F":
                        filles[level] = append(filles[level], entry)
                case "M":
                        garcons[level] = append(garcons[level], entry)
                }
        }

        // 5) Classement par groupe : moyenne DESC (départage alphabétique
        //    déterministe), RANGS PARTAGÉS (1, 2, 2, 4...), top 10 — les
        //    ex-æquo de la 10e place sont retenus.
        rankGroup := func(entries []palmaresEntry) []palmaresEntry {
                sort.SliceStable(entries, func(i, j int) bool {
                        if entries[i].Average != entries[j].Average {
                                return entries[i].Average > entries[j].Average
                        }
                        return entries[i].FullName < entries[j].FullName
                })
                out := make([]palmaresEntry, 0, len(entries))
                rank, prev := 0, -1.0
                for i, e := range entries {
                        if i == 0 || e.Average != prev {
                                rank = i + 1
                                prev = e.Average
                        }
                        if rank > 10 {
                                break
                        }
                        e.Rank = rank
                        out = append(out, e)
                }
                return out
        }

        // 6) Niveaux dans l'ordre scolaire naturel (CP1..CM2 — même ordre
        //    que le relevé de notes), niveaux personnalisés éventuels
        //    appended en ordre alphabétique.
        levels := make([]palmaresLevel, 0, len(levelSet))
        seen := map[string]bool{}
        appendLevel := func(lv string) {
                levels = append(levels, palmaresLevel{
                        Level:   lv,
                        Filles:  rankGroup(filles[lv]),
                        Garcons: rankGroup(garcons[lv]),
                })
                seen[lv] = true
        }
        for _, lv := range []string{"CP1", "CP2", "CE1", "CE2", "CM1", "CM2"} {
                if levelSet[lv] {
                        appendLevel(lv)
                }
        }
        extra := make([]string, 0, len(levelSet))
        for lv := range levelSet {
                if !seen[lv] {
                        extra = append(extra, lv)
                }
        }
        sort.Strings(extra)
        for _, lv := range extra {
                appendLevel(lv)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "event": palmaresEventInfo{
                        EvalType:   evalType,
                        EvalNumber: evalNumber,
                        Year:       year,
                        // Écoles et élèves RÉELLEMENT représentés dans le
                        // classement (après filtrage du périmètre école —
                        // 1 école pour un directeur, le réseau pour admin).
                        Schools:  len(rankedSchools),
                        Students: studentsRanked,
                },
                "levels": levels,
        })
}

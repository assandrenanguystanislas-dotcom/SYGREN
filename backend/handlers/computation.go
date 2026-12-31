package handlers

import (
        "fmt"
        "log"
        "net/http"
        "sort"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"

        "github.com/go-chi/chi/v5"
)

// === Module 3 — Traitement Mathématique (cahier des charges §3) ===
//
// Calculs :
//   - Moyenne par matière : la note elle-même (1 note par élève/matière/session)
//   - Moyenne mensuelle (session) — FORMULE OFFICIELLE de l'école
//     (demande utilisateur) :
//           Moyenne = Σ notes totales (brutes) / Σ coefficients
//     Le coefficient n'entre QU'AU DÉNOMINATEUR ; les barèmes sont calibrés
//     max = 10 × coef (CP tout /10 coef 1 ; CE /30 coef 3, Dictée /10 coef 1 ;
//     CM /50 coef 5, Dictée et EPS /20 coef 2) — le résultat est donc
//     naturellement sur /10 pour TOUS les niveaux (CP, CE et CM).
//   - Moyenne annuelle : moyenne des moyennes mensuelles (sessions validées)
//
// Approche A — Une session couvre toute une école (CP1, CP2, ..., CM2).
// Les matières sont filtrées par niveau pour chaque élève (la classe de
// l'élève détermine son niveau CP/CE/CM et donc les matières applicables).
// Le classement est effectué PAR CLASSE (les CP1 ne sont pas comparés aux
// CM2 — les barèmes et niveaux de difficulté diffèrent).
//
// Mentions automatiques (système français/ivoirien) :
//   < 5   : Très Insuffisant
//   5-8   : Insuffisant
//   8-10  : Faible
//   10-12 : Passable
//   12-14 : Assez Bien
//   14-16 : Bien
//   16-20 : Très Bien

// SubjectGrade — note d'un élève dans une matière
type SubjectGrade struct {
        SubjectID       string  `json:"subject_id"`
        SubjectName     string  `json:"subject_name"`
        Coefficient     float64 `json:"coefficient"`
        Grade           float64 `json:"grade"`            // -1 si aucune note (valeur brute)
        MaxScore        int     `json:"max_score"`        // barème (10, 20, 30, 50...)
        NormalizedValue float64 `json:"normalized_value"` // note rapportée à l'échelle de la moyenne (informatif — n'entre plus dans la moyenne)
        HasGrade        bool    `json:"has_grade"`
        IsDraft         bool    `json:"is_draft"`
}

// StudentResult — résultat complet d'un élève pour une session
// Avec l'Approche A, chaque élève a sa propre classe (ClassName, ClassID,
// ClassLevel, AverageScale) puisque la session couvre toute l'école.
type StudentResult struct {
        StudentID     string         `json:"student_id"`
        Matricule     string         `json:"matricule"`
        FirstName     string         `json:"first_name"`
        LastName      string         `json:"last_name"`
        ClassName     string         `json:"class_name"` // ex: "CP1", "CM2"
        ClassID       string         `json:"class_id"`
        ClassLevel    string         `json:"class_level"`   // CP | CE | CM
        AverageScale  int            `json:"average_scale"` // 10 (CP/CE) ou 20 (CM)
        SchoolName    string         `json:"school_name"`   // école de la classe — sessions GLOBALES : distingue les classes homonymes d'écoles différentes
        SubjectGrades []SubjectGrade `json:"subject_grades"`
        Average       float64        `json:"average"`     // moyenne pondérée
        HasAverage    bool           `json:"has_average"` // false si aucune note
        Rank          int            `json:"rank"`        // 1-based, au sein de la classe
        RankLabel     string         `json:"rank_label"`  // "1er", "2ème ex-aequo"
        Mention       string         `json:"mention"`     // "Très Bien", etc.
        MentionColor  string         `json:"mention_color"`
        GradedCount   int            `json:"graded_count"` // nombre de notes saisies
        TotalSubjects int            `json:"total_subjects"`
        HasDrafts     bool           `json:"has_drafts"` // true si notes en brouillon
}

// ClassStatistics — statistiques agrégées (toutes classes confondues au
// niveau de l'école pour la session).
type ClassStatistics struct {
        StudentCount        int            `json:"student_count"`
        ClassAverage        float64        `json:"class_average"`
        MaxAverage          float64        `json:"max_average"`
        MinAverage          float64        `json:"min_average"`
        MedianAverage       float64        `json:"median_average"`
        PassRate            float64        `json:"pass_rate"`        // % élèves >= 10
        DistinctionRate     float64        `json:"distinction_rate"` // % élèves >= 14
        CompletionRate      float64        `json:"completion_rate"`  // % notes saisies
        MentionDistribution map[string]int `json:"mention_distribution"`
}

// SessionResults — résultats complets d'une session
// Avec l'Approche A, ClassName/ClassLevel/AverageScale au niveau de la session
// sontvides / "multi" car la session couvre plusieurs classes.
// Le détail par élève est dans StudentResult.
type SessionResults struct {
        SessionID    string          `json:"session_id"`
        ClassName    string          `json:"class_name"`    // "" (multi-classes)
        ClassLevel   string          `json:"class_level"`   // "" (multi-niveaux)
        AverageScale int             `json:"average_scale"` // 20 (défaut CM, pour compat)
        SchoolName   string          `json:"school_name"`
        Month        int             `json:"month"`
        Year         int             `json:"year"`
        Status       string          `json:"status"`
        Results      []StudentResult `json:"results"`
        Statistics   ClassStatistics `json:"statistics"`
}

// averageScaleForLevel retourne l'échelle de la moyenne pour un niveau donné.
// FORMULE ÉCOLE (demandes utilisateurs) :
//   - CP et CE : Moyenne = Σ notes / Σ coefficients        → /10
//     (« la somme des notes divisée par la somme des coefficients » — le CE
//     revient à l'échelle /10, demande utilisateur)
//   - CM       : Moyenne = Σ notes / (Σ coefficients / 2)  → /20
//     (« diviser par la MOITIÉ de la somme des coefficients » — ex CM :
//     45+37+25+15 = 122, coefs 5+5+5+2 = 17 → 122 / 8,5 = 14,35/20 ;
//     barèmes calibrés max = 10 × coef ⇒ plafond 170 / 8,5 = 20)
func averageScaleForLevel(level string) float64 {
        switch level {
        case "CM":
                return 20.0
        default: // CP, CE (et maternelle, non notée)
                return 10.0
        }
}

// getMention détermine la mention selon la moyenne et le niveau.
// Les seuils sont lus depuis Settings (configurés sur /20) puis convertis
// proportionnellement selon l'échelle du niveau :
//   - CP/CE (moyenne /10) : seuil_effectif = seuil_settings × 10 / 20 = seuil_settings / 2
//     ex: Très Bien ≥ 16/20 → ≥ 8/10
//   - CM (moyenne /20 — Σ notes / (Σ coefs / 2)) : seuils tels quels
func getMention(avg float64, level string) (label, color string) {
        tresBien, bien, assezBien, passable, faible, insuffisant := GetMentionThresholds()
        scale := averageScaleForLevel(level)
        // Conversion proportionnelle des seuils (de /20 vers l'échelle du niveau)
        ratio := scale / 20.0
        tresBien *= ratio
        bien *= ratio
        assezBien *= ratio
        passable *= ratio
        faible *= ratio
        insuffisant *= ratio
        switch {
        case avg >= tresBien:
                return "Très Bien", "emerald"
        case avg >= bien:
                return "Bien", "green"
        case avg >= assezBien:
                return "Assez Bien", "lime"
        case avg >= passable:
                return "Passable", "amber"
        case avg >= faible:
                return "Faible", "orange"
        case avg >= insuffisant:
                return "Insuffisant", "red"
        default:
                return "Très Insuffisant", "rose"
        }
}

// rankLabel génère le label du rang avec gestion des ex-aequo
// rank est 1-based
func rankLabel(rank int, isExAequo bool) string {
        suffix := "er"
        if rank > 1 {
                suffix = "ème"
        }
        label := fmt.Sprintf("%d%s", rank, suffix)
        if isExAequo {
                label += " ex-aequo"
        }
        return label
}

// studentWithClass — helper interne pour associer un élève à sa classe
// lors de la construction des résultats (évite de recharger la classe).
type studentWithClass struct {
        student models.Student
        class   models.Class
}

// computeSessionResults calcule les résultats complets d'une session.
//
// Avec l'Approche A, la session couvre toute une école :
//  1. Charge la session + l'école
//  2. Charge toutes les classes actives de l'école (sauf exemptées)
//  3. Charge les élèves de chaque classe
//  4. Pour chaque élève, charge les matières applicables à SA classe (niveau)
//     et applique le barème correspondant (CP=/10, CE=/30, CM=/50, ...)
//  5. Calcule la moyenne de chaque élève (pondérée par coef)
//  6. Effectue le classement PAR CLASSE (CP1 vs CP1, CM2 vs CM2, etc.)
//  7. Agrège les statistiques au niveau de l'école
// computeSessionResults — résultats complets d'une session (toutes les
// écoles participantes pour une session GLOBALE). Passage par
// computeSessionResultsScoped sans restriction d'école.
func computeSessionResults(sessionID string) (*SessionResults, error) {
        return computeSessionResultsScoped(sessionID, "")
}

// computeSessionResultsScoped — variante avec PÉRIMÈTRE ÉCOLE pour les
// sessions EXAMEN BLANC GLOBALES : « chaque école doit être capable de
// consulter et voir les résultats de l'examen blanc de son école respective »
// — scopeSchoolID non vide restreint le calcul aux classes de CETTE école
// (le nom de l'école remplace « Session globale — tous les centres » dans
// l'en-tête). Session rattachée à une école (school_id non vide) : scope
// ignoré — le périmètre est déjà celui de l'école de la session.
func computeSessionResultsScoped(sessionID, scopeSchoolID string) (*SessionResults, error) {
        // 1. Charger la session + école
        var session models.EvaluationSession
        if err := database.DB.First(&session, "id = ?", sessionID).Error; err != nil {
                return nil, fmt.Errorf("session introuvable")
        }
        schoolName := ""
        var classes []models.Class
        schoolNameByID := make(map[string]string) // sessions GLOBALES : nom par école (classes homonymes)
        if session.SchoolID != "" {
                var school models.School
                if err := database.DB.First(&school, "id = ?", session.SchoolID).Error; err != nil {
                        return nil, fmt.Errorf("école introuvable")
                }
                schoolName = school.Name
                schoolNameByID[school.ID] = school.Name
                // 2. Charger les classes actives de l'école
                if err := database.DB.Where("school_id = ? AND active = ?", session.SchoolID, true).
                        Order("name ASC").Find(&classes).Error; err != nil {
                        return nil, err
                }
        } else {
                // Session EXAMEN BLANC GLOBALE (« une seule session concerne
                // tous les centres donc toutes les écoles ») : les classes des
                // écoles des centres OUVERTS dans la session participent
                // (l'ouverture d'un centre enclenche toutes ses écoles).
                schoolName = "Session globale — tous les centres"
                schoolIDs := openedCenterSchoolIDs(session.ID)
                if scopeSchoolID != "" {
                        // Périmètre école : l'école doit PARTICIPER à la session
                        // (école d'un centre ouvert) — sinon refus.
                        participating := false
                        for _, id := range schoolIDs {
                                if id == scopeSchoolID {
                                        participating = true
                                        break
                                }
                        }
                        if !participating {
                                return nil, fmt.Errorf("cette école ne participe pas à cette session (centre d'examen non ouvert)")
                        }
                        schoolIDs = []string{scopeSchoolID}
                        var scopedSchool models.School
                        if err := database.DB.First(&scopedSchool, "id = ?", scopeSchoolID).Error; err == nil {
                                schoolName = scopedSchool.Name
                        }
                }
                if len(schoolIDs) > 0 {
                        if err := database.DB.Where("school_id IN ? AND active = ?", schoolIDs, true).
                                Order("name ASC").Find(&classes).Error; err != nil {
                                return nil, err
                        }
                        var schools []models.School
                        database.DB.Where("id IN ?", schoolIDs).Select("id", "name").Find(&schools)
                        for _, s := range schools {
                                schoolNameByID[s.ID] = s.Name
                        }
                }
        }

        // 3. Charger les exemptions de la session (1 query, réutilisée pour toutes
        // les classes — Fix D : avant c'était 1 query isExempted par classe = N+1).
        var exemptions []models.SessionExemption
        database.DB.Where("session_id = ?", sessionID).Find(&exemptions)

        // 4. Charger les élèves de chaque classe (filtrées par exemptions en mémoire)
        var allStudents []studentWithClass
        for _, c := range classes {
                // Skip exempted classes (check in-memory — pas de requête par classe)
                if isExemptedList(exemptions, c.ID, c.Level) {
                        continue
                }
                var sts []models.Student
                if err := database.DB.Where("class_id = ?", c.ID).
                        Order("last_name ASC, first_name ASC").Find(&sts).Error; err != nil {
                        return nil, err
                }
                for _, s := range sts {
                        allStudents = append(allStudents, studentWithClass{student: s, class: c})
                }
        }

        // 4. Charger toutes les notes de la session
        var grades []models.Grade
        if err := database.DB.Where("session_id = ?", sessionID).Find(&grades).Error; err != nil {
                return nil, err
        }

        // Index des notes : studentId+subjectId → Grade
        gradeMap := make(map[string]models.Grade)
        for _, g := range grades {
                gradeMap[g.StudentID+"|"+g.SubjectID] = g
        }

        // 5. Cache des matières par niveau+classe (évite de recharger pour chaque élève)
        subjectsByKey := make(map[string][]models.Subject)
        loadSubjectsForLevel := func(level, className string) []models.Subject {
                key := level + "|" + className
                if s, ok := subjectsByKey[key]; ok {
                        return s
                }
                var subjects []models.Subject
                // Filtrage par Subject.levels : la matière doit contenir le nom de la classe
                // (ex: "CP1") OU le niveau (ex: "CP" — ancien format rétrocompatible)
                // Filtrage par Subject.levels : la matière doit contenir le nom de la classe
                // (ex: "CP1") OU le niveau (ex: "CP" — ancien format rétrocompatible).
                //
                // EPS : règle stricte (cahier des charges) — EPS n'apparaît QUE
                // pour la classe de CM2 ET uniquement pour le type "exam_blanc".
                // En composition, EPS est toujours exclue (même pour CM2).
                // Pour les autres classes (CP1-CM1), EPS est toujours exclue
                // (même en exam_blanc), car l'EPS n'est configurée que pour CM2.
                subjectQuery := database.DB.Order("name ASC").
                        Where("levels LIKE ? OR levels LIKE ?", "%"+className+"%", "%"+level+"%")
                // EPS est incluse SEULEMENT si : exam_blanc ET className == "CM2"
                if !(session.EvalType == "exam_blanc" && className == "CM2") {
                        // Pas un exam_blanc CM2 → exclure EPS totalement
                        subjectQuery = subjectQuery.Where("name != ?", "EPS")
                }
                if err := subjectQuery.Find(&subjects).Error; err != nil {
                        return []models.Subject{}
                }
                subjectsByKey[key] = subjects
                return subjects
        }

        // 6. Construire les résultats par élève
        results := make([]StudentResult, 0, len(allStudents))
        for _, sc := range allStudents {
                st := sc.student
                cls := sc.class
                subjects := loadSubjectsForLevel(cls.Level, cls.Name)
                averageScale := averageScaleForLevel(cls.Level)

                sr := StudentResult{
                        StudentID:     st.ID,
                        Matricule:     matriculeOrNA(st.Matricule),
                        FirstName:     st.FirstName,
                        LastName:      st.LastName,
                        ClassName:     cls.Name,
                        ClassID:       cls.ID,
                        ClassLevel:    cls.Level,
                        AverageScale:  int(averageScale),
                        SchoolName:    schoolNameByID[cls.SchoolID],
                        SubjectGrades: make([]SubjectGrade, 0, len(subjects)),
                        TotalSubjects: len(subjects),
                }

                totalNotes := 0.0 // Σ notes brutes (« somme des notes totales »)
                totalCoef := 0.0  // Σ coefficients des matières notées
                gradedCount := 0
                hasDrafts := false

                for _, subj := range subjects {
                        // Récupérer le barème max pour cette matière + niveau de la classe
                        maxScore := getMaxScore(cls.Level, subj.ID)
                        sg := SubjectGrade{
                                SubjectID:   subj.ID,
                                SubjectName: subj.Name,
                                // Coefficient EFFECTIF du niveau (coef par niveau > global —
                                // ex. Mathématiques CP 1 · CE 3 · CM 5, Dictée CP 1 · CE 1 · CM 2)
                                Coefficient: subj.CoefficientFor(cls.Level),
                                Grade:       -1,
                                MaxScore:    maxScore,
                        }
                        if g, ok := gradeMap[st.ID+"|"+subj.ID]; ok {
                                sg.Grade = g.Value
                                sg.HasGrade = true
                                sg.IsDraft = g.IsDraft
                                // Note rapportée à l'échelle de la moyenne — INFORMATIF
                                // uniquement (n'entre plus dans le calcul de la moyenne).
                                sg.NormalizedValue = g.Value * averageScale / float64(maxScore)
                                if g.IsDraft {
                                        hasDrafts = true
                                }
                                // FORMULE OFFICIELLE (demandes utilisateurs) :
                                //   CP et CE : Moyenne = Σ notes / Σ coefficients
                                //   CM       : Moyenne = Σ notes / (Σ coefficients / 2)
                                //   Les notes ne se divisent PAS par le coefficient :
                                //   on somme les notes BRUTES, seule la somme des
                                //   coefficients entre au dénominateur (moitié au CM).
                                totalNotes += g.Value
                                totalCoef += sg.Coefficient
                                gradedCount++
                        }
                        sr.SubjectGrades = append(sr.SubjectGrades, sg)
                }

                sr.GradedCount = gradedCount
                sr.HasDrafts = hasDrafts
                if totalCoef > 0 && gradedCount > 0 {
                        // FORMULE ÉCOLE : CP et CE → Σ notes / Σ coefs (/10 —
                        // « la somme des notes divisée par la somme des
                        // coefficients », le CE ramené à /10 — demande
                        // utilisateur) ; CM → Σ notes / (Σ coefs / 2) (/20 —
                        // « la moitié de la somme des coefficients »,
                        // ex CM 122 / 8,5 = 14,35)
                        if cls.Level == "CM" {
                                sr.Average = totalNotes / (totalCoef / 2)
                        } else {
                                sr.Average = totalNotes / totalCoef
                        }
                        sr.HasAverage = true
                        // getMention prend le niveau pour convertir les seuils proportionnellement
                        sr.Mention, sr.MentionColor = getMention(sr.Average, cls.Level)
                } else {
                        sr.HasAverage = false
                        sr.Mention = "Non évalué"
                        sr.MentionColor = "slate"
                }

                results = append(results, sr)
        }

        // 7. Classement PAR CLASSE (standard competition ranking avec ex-aequo)
        // Trier d'abord par classe (ordre alphabétique : CP1, CP2, CE1, ...),
        // puis par moyenne décroissante au sein de chaque classe.
        sort.SliceStable(results, func(i, j int) bool {
                if results[i].ClassID != results[j].ClassID {
                        return results[i].ClassName < results[j].ClassName
                }
                if results[i].HasAverage != results[j].HasAverage {
                        return results[i].HasAverage // moyennes d'abord
                }
                if !results[i].HasAverage {
                        return results[i].LastName < results[j].LastName // sans-moyenne : tri alpha
                }
                return results[i].Average > results[j].Average
        })

        // Attribution des rangs : on remet le compteur à 0 à chaque changement de classe
        currentRank := 0
        prevAvg := -1.0
        exAequoCount := 0
        prevClassID := ""
        for i := range results {
                // Changement de classe → reset
                if results[i].ClassID != prevClassID {
                        currentRank = 0
                        prevAvg = -1.0
                        exAequoCount = 0
                        prevClassID = results[i].ClassID
                }
                if !results[i].HasAverage {
                        results[i].Rank = 0
                        results[i].RankLabel = "—"
                        continue
                }
                if results[i].Average == prevAvg {
                        // Ex-aequo : même rang que le précédent
                        exAequoCount++
                } else {
                        // Calcule le rang = position (1-based) parmi les élèves de la classe
                        // ayant une moyenne jusqu'à cet index inclus.
                        // On ne peut pas juste faire i+1 car i inclut d'autres classes ;
                        // on compte donc les élèves de la même classe jusqu'à i inclus.
                        classPosition := 0
                        for k := 0; k <= i; k++ {
                                if results[k].ClassID == results[i].ClassID && results[k].HasAverage {
                                        classPosition++
                                }
                        }
                        currentRank = classPosition
                        exAequoCount = 0
                }
                results[i].Rank = currentRank
                results[i].RankLabel = rankLabel(currentRank, exAequoCount > 0)
                prevAvg = results[i].Average
        }

        // 8. Statistiques agrégées au niveau de l'école (toutes classes
        // confondues). Les moyennes étant sur l'échelle de LEUR niveau
        // (CP/CE /10, CM /20), computeClassStatistics les normalise en /20
        // avant agrégation — les seuils Settings /20 entrent tels quels.
        stats := computeClassStatistics(results)

        return &SessionResults{
                SessionID:    session.ID,
                ClassName:    "", // multi-classes
                ClassLevel:   "", // multi-niveaux
                AverageScale: 20, // échelle agrégée école /20 (moyennes normalisées ; échelle réelle par élève via average_scale)
                SchoolName:   schoolName,
                Month:        session.Month,
                Year:         session.Year,
                Status:       session.Status,
                Results:      results,
                Statistics:   stats,
        }, nil
}

// computeClassStatistics calcule les statistiques agrégées (niveau ÉCOLE —
// toutes classes confondues). Les moyennes étant exprimées sur l'échelle de
// LEUR niveau (CP/CE /10, CM /20), chacune est normalisée en /20 avant
// agrégation : les seuils de réussite/distinction (configurés sur /20 dans
// Settings) entrent tels quels.
func computeClassStatistics(results []StudentResult) ClassStatistics {
        stats := ClassStatistics{
                StudentCount:        len(results),
                MentionDistribution: make(map[string]int),
        }

        // Collecter les moyennes valides, NORMALISÉES /20 (l'échelle réelle
        // du niveau — CP/CE /10, CM /20 — est préservée par élève via
        // average_scale ; l'agrégat école compare des pommes de même taille)
        averages := make([]float64, 0, len(results))
        for _, r := range results {
                if r.HasAverage {
                        avg := r.Average
                        if scale := averageScaleForLevel(r.ClassLevel); scale > 0 && scale != 20 {
                                avg = avg * 20.0 / scale
                        }
                        averages = append(averages, avg)
                        stats.MentionDistribution[r.Mention]++
                }
        }
        if len(averages) == 0 {
                return stats
        }

        // Tri pour min/max/médiane
        sorted := make([]float64, len(averages))
        copy(sorted, averages)
        sort.Float64s(sorted)

        // Seuils dynamiques depuis les Settings (configurables via Paramètres)
        // Moyennes normalisées /20 : les seuils Settings /20 entrent tels quels
        _, passThreshold, distinctionThreshold := GetSystemSettings()

        sum := 0.0
        passCount := 0
        distinctionCount := 0
        for _, a := range averages {
                sum += a
                if a >= passThreshold {
                        passCount++
                }
                if a >= distinctionThreshold {
                        distinctionCount++
                }
        }

        stats.ClassAverage = sum / float64(len(averages))
        stats.MaxAverage = sorted[len(sorted)-1]
        stats.MinAverage = sorted[0]
        // Médiane
        mid := len(sorted) / 2
        if len(sorted)%2 == 0 {
                stats.MedianAverage = (sorted[mid-1] + sorted[mid]) / 2
        } else {
                stats.MedianAverage = sorted[mid]
        }
        stats.PassRate = float64(passCount) / float64(len(averages)) * 100
        stats.DistinctionRate = float64(distinctionCount) / float64(len(averages)) * 100

        // Taux de complétion (notes saisies / attendues)
        totalGraded := 0
        totalExpected := 0
        for _, r := range results {
                totalGraded += r.GradedCount
                totalExpected += r.TotalSubjects
        }
        if totalExpected > 0 {
                stats.CompletionRate = float64(totalGraded) / float64(totalExpected) * 100
        }

        return stats
}

// === Endpoints HTTP ===

// GetSessionResults retourne les résultats complets d'une session.
// Accessible à tous les rôles authentifiés (RBAC par périmètre vérifié).
func GetSessionResults(w http.ResponseWriter, r *http.Request) {
        sessionID := chi.URLParam(r, "id")
        if sessionID == "" {
                middleware.JSONError(w, "id de session requis", http.StatusBadRequest)
                return
        }

        // Vérifier l'accès (RBAC par périmètre)
        session, err := getSessionForUser(r, sessionID)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusForbidden)
                return
        }

        // PÉRIMÈTRE ÉCOLE — « chaque école doit être capable de consulter et
        // voir les résultats de l'examen blanc de son école respective » :
        // sessions EXAMEN BLANC GLOBALES — le directeur est FORCÉ aux
        // résultats de SON école (décision serveur, le paramètre client est
        // ignoré) ; admin/inspection peuvent cibler une école via
        // ?school_id= (sinon : tous les centres ouverts). Sessions par
        // école : scope ignoré (périmètre déjà celui de la session).
        scope := ""
        if session.SchoolID == "" {
                switch ctxRole(r) {
                case "admin", "inspector":
                        if s := r.URL.Query().Get("school_id"); s != "" {
                                if !globalSessionSchoolAllowed(ctxRole(r), "", ctxCenterID(r), sessionID, s) {
                                        middleware.JSONError(w, "cette école ne participe pas à cette session (centre d'examen non ouvert)", http.StatusBadRequest)
                                        return
                                }
                                scope = s
                        }
                case "director":
                        scope = ctxSchoolID(r)
                }
        }
        results, err := computeSessionResultsScoped(sessionID, scope)
        if err != nil {
                middleware.JSONError(w, err.Error(), http.StatusInternalServerError)
                return
        }

        jsonResponse(w, http.StatusOK, results)
}

// AnnualResult — résultat annuel d'un élève (agrégation des sessions)
type AnnualResult struct {
        StudentID     string           `json:"student_id"`
        Matricule     string           `json:"matricule"`
        FirstName     string           `json:"first_name"`
        LastName      string           `json:"last_name"`
        ClassName     string           `json:"class_name"`
        Year          int              `json:"year"`
        SessionCount  int              `json:"session_count"`
        AnnualAverage float64          `json:"annual_average"`
        HasAnnual     bool             `json:"has_annual"`
        Mention       string           `json:"mention"`
        MentionColor  string           `json:"mention_color"`
        Sessions      []SessionSummary `json:"sessions"`
}

// SessionSummary — résumé d'une session pour le bilan annuel
type SessionSummary struct {
        SessionID  string  `json:"session_id"`
        Month      int     `json:"month"`
        Year       int     `json:"year"`
        Average    float64 `json:"average"`
        HasAverage bool    `json:"has_average"`
        Rank       int     `json:"rank"`
        Mention    string  `json:"mention"`
}

// GetStudentAnnualResults retourne le bilan annuel d'un élève.
// Agrège les moyennes de toutes les sessions (validées ou non) de l'année.
//
// Avec l'Approche A, les sessions sont rattachées à l'ÉCOLE de l'élève (via
// sa classe). On cherche donc les sessions par school_id plutôt que par class_id.
func GetStudentAnnualResults(w http.ResponseWriter, r *http.Request) {
        studentID := chi.URLParam(r, "id")
        yearStr := r.URL.Query().Get("year")
        if studentID == "" {
                middleware.JSONError(w, "id d'élève requis", http.StatusBadRequest)
                return
        }

        var student models.Student
        if err := database.DB.First(&student, "id = ?", studentID).Error; err != nil {
                middleware.JSONError(w, "élève introuvable", http.StatusNotFound)
                return
        }

        // Vérifier l'accès : l'élève doit appartenir au périmètre de l'utilisateur
        role := ctxRole(r)
        var cls models.Class
        if err := database.DB.First(&cls, "id = ?", student.ClassID).Error; err != nil {
                middleware.JSONError(w, "classe introuvable", http.StatusInternalServerError)
                return
        }
        switch role {
        case "director":
                if cls.SchoolID != ctxSchoolID(r) {
                        middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                        return
                }
        case models.RoleConseiller:
                // v6 (session 34) — consultation : élève d'une école du secteur.
                sectorID := conseillerSectorID(r)
                if sectorID == "" {
                        middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                        return
                }
                var school models.School
                if err := database.DB.Select("sector_id").First(&school, "id = ?", cls.SchoolID).Error; err != nil ||
                        school.SectorID == nil || *school.SectorID != sectorID {
                        middleware.JSONError(w, "accès refusé : élève hors de votre secteur", http.StatusForbidden)
                        return
                }
        case "teacher":
                // L'enseignant doit appartenir à l'école de l'élève
                schoolID := ctxSchoolID(r)
                if schoolID == "" || cls.SchoolID != schoolID {
                        // Fallback : vérifier via une classe enseignée dans cette école
                        var count int64
                        database.DB.Model(&models.Class{}).
                                Where("teacher_id = ? AND school_id = ?", ctxUserID(r), cls.SchoolID).
                                Count(&count)
                        if count == 0 {
                                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                                return
                        }
                }
        }

        // Année : paramètre ou année courante
        year := 0
        if yearStr != "" {
                fmt.Sscanf(yearStr, "%d", &year)
        }
        if year == 0 {
                year = 2026 // année par défaut dans le sandbox
        }

        // Charger toutes les sessions de l'ÉCOLE de l'élève pour l'année
        // (Approche A : sessions par school_id, pas par class_id)
        //
        // Exclusion des sessions "cancelled" : l'examen n'a pas eu lieu, il ne
        // doit pas peser sur la moyenne annuelle (sinon l'élève serait pénalisé
        // pour une évaluation qui n'a pas été faite).
        // Les sessions "archived" sont CONSERVÉES : l'examen a bien eu lieu,
        // l'élève a été noté — l'archivage ne fait que masquer la session de
        // l'UI active, les notes restent valides pour le bilan.
        var sessions []models.EvaluationSession
        if err := database.DB.Where("school_id = ? AND year = ? AND status != ?",
                cls.SchoolID, year, "cancelled").
                Order("month ASC").Find(&sessions).Error; err != nil {
                middleware.JSONError(w, "erreur récupération sessions", http.StatusInternalServerError)
                return
        }

        // Calculer les résultats pour chaque session et extraire la moyenne de l'élève
        summaries := make([]SessionSummary, 0, len(sessions))
        sumAvg := 0.0
        validCount := 0
        for _, s := range sessions {
                results, err := computeSessionResults(s.ID)
                if err != nil {
                        continue
                }
                // Trouver l'élève dans les résultats
                for _, r := range results.Results {
                        if r.StudentID == studentID {
                                summaries = append(summaries, SessionSummary{
                                        SessionID:  s.ID,
                                        Month:      s.Month,
                                        Year:       s.Year,
                                        Average:    r.Average,
                                        HasAverage: r.HasAverage,
                                        Rank:       r.Rank,
                                        Mention:    r.Mention,
                                })
                                if r.HasAverage {
                                        sumAvg += r.Average
                                        validCount++
                                }
                                break
                        }
                }
        }

        annual := AnnualResult{
                StudentID:    student.ID,
                Matricule:    matriculeOrNA(student.Matricule),
                FirstName:    student.FirstName,
                LastName:     student.LastName,
                ClassName:    cls.Name,
                Year:         year,
                SessionCount: len(sessions),
                Sessions:     summaries,
        }
        if validCount > 0 {
                annual.AnnualAverage = sumAvg / float64(validCount)
                annual.HasAnnual = true
                annual.Mention, annual.MentionColor = getMention(annual.AnnualAverage, cls.Level)
        } else {
                annual.HasAnnual = false
                annual.Mention = "Non évalué"
                annual.MentionColor = "slate"
        }

        jsonResponse(w, http.StatusOK, annual)
}

// === Fix E : recompute + backfill des moyennes précalculées ===

// recomputeStudentSessionResult recalcule la moyenne d'un élève pour une session
// et upsert la ligne dans student_session_results. Appelée par les hooks de
// saisie/suppression de notes (UpsertGrade, BulkUpsertGrades, DeleteGrade).
// Réutilise computeSessionResults (qui gère coefficients + exemptions) puis
// extrait le résultat de L'ÉLÈVE concerné.
func recomputeStudentSessionResult(studentID, sessionID string) error {
        results, err := computeSessionResults(sessionID)
        if err != nil {
                // Session supprimée ou inaccessible → on nettoie la ligne si elle existe.
                database.DB.Where("student_id = ? AND session_id = ?", studentID, sessionID).
                        Delete(&models.StudentSessionResult{})
                return nil // non-fatal
        }
        // Cherche l'élève dans les résultats.
        for _, r := range results.Results {
                if r.StudentID == studentID {
                        // Upsert : delete + create (simple, évite les contraintes unique).
                        database.DB.Where("student_id = ? AND session_id = ?", studentID, sessionID).
                                Delete(&models.StudentSessionResult{})
                        ssr := models.StudentSessionResult{
                                StudentID:    studentID,
                                SessionID:    sessionID,
                                ClassID:      r.ClassID,
                                ClassLevel:   r.ClassLevel,
                                Average:      r.Average,
                                AverageScale: r.AverageScale,
                                HasAverage:   r.HasAverage,
                        }
                        return database.DB.Create(&ssr).Error
                }
        }
        // Élève non dans les résultats (exempté ou sans note) → nettoie la ligne.
        database.DB.Where("student_id = ? AND session_id = ?", studentID, sessionID).
                Delete(&models.StudentSessionResult{})
        return nil
}

// recomputeSessionResults recalcule les moyennes de TOUS les élèves d'une session
// (batch). Utilisé par le backfill au démarrage et après chaque sauvegarde /
// suppression de notes.
//
// OPTIM STOCKAGE NEON — écriture DIFFÉRENTIELLE : on compare les résultats
// recalculés aux lignes existantes et on n'écrit que la différence (créations,
// mises à jour réelles, lignes obsolètes). Avant : DELETE de TOUTES les lignes
// de la session + réinsertion complète à CHAQUE appel — chaque sauvegarde de
// notes réécrivait la session entière (2,81 M de lignes réécrites depuis
// octobre pour 14 k notes saisies), générant des Go de WAL que Neon conserve
// dans son stockage → dépassement du quota (blocage « 5 GB consommés »).
// À résultats identiques, cette version n'écrit RIEN : le WAL chute d'un
// facteur 50-100 et les données finales sont strictement les mêmes.
func recomputeSessionResults(sessionID string) error {
        results, err := computeSessionResults(sessionID)
        if err != nil {
                return err
        }

        // Lignes existantes de la session, indexées par élève.
        var existing []models.StudentSessionResult
        database.DB.Where("session_id = ?", sessionID).Find(&existing)
        existingByStudent := make(map[string]models.StudentSessionResult, len(existing))
        for _, e := range existing {
                existingByStudent[e.StudentID] = e
        }

        resultsByStudent := make(map[string]StudentResult, len(results.Results))
        var toCreate []models.StudentSessionResult
        var toUpdate []models.StudentSessionResult
        for _, r := range results.Results {
                resultsByStudent[r.StudentID] = r
                e, ok := existingByStudent[r.StudentID]
                if !ok {
                        // Élève absent des lignes existantes → création.
                        toCreate = append(toCreate, models.StudentSessionResult{
                                StudentID:    r.StudentID,
                                SessionID:    sessionID,
                                ClassID:      r.ClassID,
                                ClassLevel:   r.ClassLevel,
                                Average:      r.Average,
                                AverageScale: r.AverageScale,
                                HasAverage:   r.HasAverage,
                        })
                        continue
                }
                // Mise à jour UNIQUEMENT si une valeur a réellement changé
                // (élève déplacé de classe, note saisie/modifiée, échelle…).
                if e.ClassID != r.ClassID || e.ClassLevel != r.ClassLevel ||
                        e.Average != r.Average || e.AverageScale != r.AverageScale ||
                        e.HasAverage != r.HasAverage {
                        e.ClassID = r.ClassID
                        e.ClassLevel = r.ClassLevel
                        e.Average = r.Average
                        e.AverageScale = r.AverageScale
                        e.HasAverage = r.HasAverage
                        toUpdate = append(toUpdate, e)
                }
        }

        // Lignes obsolètes : l'élève n'a plus de résultat pour cette session
        // (retiré, classe exemptée après coup, etc.).
        var staleIDs []string
        for _, e := range existing {
                if _, ok := resultsByStudent[e.StudentID]; !ok {
                        staleIDs = append(staleIDs, e.ID)
                }
        }
        if len(staleIDs) > 0 {
                if err := database.DB.Where("id IN ?", staleIDs).
                        Delete(&models.StudentSessionResult{}).Error; err != nil {
                        return err
                }
        }
        for i := range toUpdate {
                if err := database.DB.Model(&models.StudentSessionResult{}).
                        Where("id = ?", toUpdate[i].ID).
                        Updates(map[string]interface{}{
                                "class_id":     toUpdate[i].ClassID,
                                "class_level":  toUpdate[i].ClassLevel,
                                "average":      toUpdate[i].Average,
                                "average_scale": toUpdate[i].AverageScale,
                                "has_average":  toUpdate[i].HasAverage,
                        }).Error; err != nil {
                        return err
                }
        }
        if len(toCreate) > 0 {
                return database.DB.CreateInBatches(toCreate, 100).Error
        }
        return nil
}

// BackfillStudentSessionResults CONVERGE la table student_session_results avec
// le calcul courant au démarrage : itère toutes les sessions avec notes valides
// (closed/validated/open ET archived — les notes archivées restent valides
// pour le palmarès et le bilan) et recalcule les moyennes de leurs élèves.
//
// OPTIM STOCKAGE NEON — depuis le recompute DIFFÉRENTIEL (voir ci-dessus),
// la convergence au démarrage n'écrit QUE la différence réelle entre les
// lignes stockées et le calcul courant : après la première convergence, un
// boot sans changement n'écrit RIEN (WAL ≈ 0). L'ancien comportement — ne
// tourner que si la table est VIDE — laissait la table diverger du calcul
// courant (élèves ajoutés/déplacés après la dernière saisie de notes,
// matières ou exemptions modifiées) : le palmarès, qui agrège CES lignes,
// oubliait les nouveaux élèves. La convergence au boot garantit un cache
// toujours juste pour un coût de stockage quasi nul (lectures seules les
// boots suivants).
func BackfillStudentSessionResults() {
        var sessions []models.EvaluationSession
        // Sessions recalculées : closed/validated/open + ARCHIVED (notes valides,
        // consommées par le palmarès — palmaresStatuses inclut archived — et le
        // bilan annuel). Exclues : draft (brouillons) / cancelled.
        database.DB.Where("status IN ?", []string{"closed", "validated", "open", "archived"}).
                Find(&sessions)
        log.Println("[backfill] convergence : ", len(sessions), " session(s) à recalculer")
        for _, s := range sessions {
                if err := recomputeSessionResults(s.ID); err != nil {
                        log.Printf("[backfill] erreur session %s : %v", s.ID, err)
                }
        }
        var final int64
        database.DB.Model(&models.StudentSessionResult{}).Count(&final)
        log.Println("[backfill] terminé : ", final, " lignes dans student_session_results")
}

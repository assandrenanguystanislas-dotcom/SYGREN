package handlers

import (
        "encoding/json"
        "fmt"
        "net/http"
        "strings"
        "time"
        "unicode"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"
        "sygren-api/rbac"

        "github.com/go-chi/chi/v5"
)

// === Students — Gestion des élèves ===
// Le matricule est fourni par le Ministère de l'Éducation (optionnel).
// Si non fourni à la saisie → NULL en base + affichage "N/A" côté frontend.
//
// Accès :
//   - admin : tous les élèves
//   - inspector : élèves des écoles de son IEP
//   - director : élèves de son école
//   - teacher : élèves de sa classe

// StudentWithClass — élève enrichi
type StudentWithClass struct {
        models.Student
        ClassName  string `json:"class_name,omitempty"`
        SchoolName string `json:"school_name,omitempty"`
}

// ListStudents returns students filtered by scope.
func ListStudents(w http.ResponseWriter, r *http.Request) {
        role := ctxRole(r)
        classFilter := r.URL.Query().Get("class_id")
        query := database.DB.Model(&models.Student{}).
                Joins("JOIN classes ON classes.id = students.class_id")

        switch role {
        case "director":
                schoolID := ctxSchoolID(r)
                if schoolID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"students": []interface{}{}, "count": 0})
                        return
                }
                // Saisie des notes du CHEF DE CENTRE : élèves d'une autre école
                // du MÊME centre d'examen (module Écoles) — « toutes les écoles
                // de ce centre s'affichent pour la saisie des notes » (examens
                // blancs). Sans filtre explicite (ou école hors centre) : son
                // école uniquement.
                if req := r.URL.Query().Get("school_id"); req != "" && req != schoolID &&
                        sameExamCenter(schoolID, req) {
                        query = query.Where("classes.school_id = ?", req)
                } else {
                        query = query.Where("classes.school_id = ?", schoolID)
                }
        case models.RoleConseiller:
                // v8 (session 40) — correction des inscriptions : les élèves
                // des écoles de SON secteur (sous-requête IN, même modèle que
                // ListClasses — les colonnes des deux tables rendraient un
                // JOIN de sous-requête ambigu). Aucun secteur → liste vide.
                sectorID := conseillerSectorID(r)
                if sectorID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"students": []interface{}{}, "count": 0})
                        return
                }
                query = query.Where("classes.school_id IN (?)",
                        database.DB.Model(&models.School{}).
                                Select("id").Where("sector_id = ?", sectorID))
        case "teacher":
                // v26 — « les adjoints au directeur ont leurs élèves » : élèves des
                // classes dont il est titulaire (classes.teacher_id) OU, repli,
                // classe ACTIVE de son école portant le nom du COURS TENU de son
                // dossier (users.cours — cf. teacherClassCondition dans helpers.go).
                cond, args := teacherClassCondition(ctxUserID(r))
                query = query.Where(cond, args...)
        
	case models.RoleCenterPresident:
		// Examens blancs par CENTRE — élèves des écoles rattachées au
		// centre du président connecté par code (les filtres class_id /
		// school_id demandés par la grille de saisie s'ajoutent).
		centerID := ctxCenterID(r)
		if centerID == "" {
			jsonResponse(w, http.StatusOK, map[string]interface{}{"students": []interface{}{}, "count": 0})
			return
		}
		query = query.Where("classes.school_id IN ?", centerSchoolIDs(centerID))
}

        if classFilter != "" {
                query = query.Where("students.class_id = ?", classFilter)
        }

        // Filtre optionnel par school_id (admin sélectionne une école spécifique
        // dans le dropdown — sans ce filtre, l'admin verrait les élèves de TOUTES
        // les écoles, même après avoir choisi une école).
        if schoolID := r.URL.Query().Get("school_id"); schoolID != "" {
                query = query.Where("classes.school_id = ?", schoolID)
        }

        // P1 audit bande passante — UNE seule requête au lieu du N+1 historique
        // (2 SELECT par élève : classe puis école = 14 260 requêtes SQL sortantes
        // vers Neon pour 7 130 élèves ≈ 6 Mo de trafic sortant Render FACTURÉ par
        // chargement complet — bande passante sortante plafonnée à 5 Go/mois puis
        // 0,15 $/Go). Le JOIN renvoie class_name + school_name en une passe ; le
        // JSON de réponse est STRICTEMENT inchangé (StudentWithClass).
        var students []StudentWithClass
        if err := query.
                Select("students.*, COALESCE(classes.name, '') AS class_name, COALESCE(schools.name, '') AS school_name").
                Joins("LEFT JOIN schools ON schools.id = classes.school_id").
                Order("students.last_name ASC, students.first_name ASC").
                Scan(&students).Error; err != nil {
                middleware.JSONError(w, "erreur récupération élèves", http.StatusInternalServerError)
                return
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "students": students,
                "count":    len(students),
        })
}

// GetClassCandidates — payload du document officiel « LISTE ALPHABETIQUE
// DES CANDIDATS AU CEPE SESSION {année} » (module Élèves — document reçu
// de l'utilisateur, image ELEVES IA_1/IA_2) : classe, école (avec code
// ministériel et centre d'examen de rattachement), IEP (en-tête
// officiel), directeur, année scolaire et la liste ordonnée (nom,
// prénoms) des élèves de la classe.
//
// RBAC par périmètre (même modèle que ListStudents — classe → école) :
//   - admin / inspector : toutes les classes ;
//   - director : classes de SON école ;
//   - teacher : SA classe (teacher_id de la classe) ;
//   - parent : refusé (portail dédié).
func GetClassCandidates(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        if id == "" {
                middleware.JSONError(w, "id classe requis", http.StatusBadRequest)
                return
        }

        var cls models.Class
        if err := database.DB.First(&cls, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "classe introuvable", http.StatusNotFound)
                return
        }
        var school models.School
        if err := database.DB.First(&school, "id = ?", cls.SchoolID).Error; err != nil {
                middleware.JSONError(w, "école introuvable", http.StatusNotFound)
                return
        }

        switch ctxRole(r) {
        case "admin", "inspector":
                // accès total
        case "director":
                if ctxSchoolID(r) != school.ID {
                        middleware.JSONError(w, "accès refusé : classe hors de votre école", http.StatusForbidden)
                        return
                }
        case "teacher":
                if cls.TeacherID == nil || *cls.TeacherID != ctxUserID(r) {
                        middleware.JSONError(w, "accès refusé : classe qui n'est pas la vôtre", http.StatusForbidden)
                        return
                }
        case models.RoleConseiller:
                // v6 (session 34) — consultation : école du secteur du conseiller.
                sectorID := conseillerSectorID(r)
                if sectorID == "" || school.SectorID == nil || *school.SectorID != sectorID {
                        middleware.JSONError(w, "accès refusé : classe hors de votre secteur", http.StatusForbidden)
                        return
                }
        default:
                middleware.JSONError(w, "accès refusé", http.StatusForbidden)
                return
        }

        var iep models.IEP
        database.DB.First(&iep, "id = ?", school.IEPID)

        // Centre d'examen de rattachement de l'école (demande utilisateur :
        // « se référer au module écoles, centres d'examens ») — nom affiché
        // sous le CODE dans l'en-tête du document. Vide si l'école n'est
        // pas encore affectée à un centre (la ligne reste à compléter à
        // la main sur le document papier).
        examCenterName := ""
        if school.ExamCenterID != nil && *school.ExamCenterID != "" {
                var center models.ExamCenter
                if err := database.DB.Select("name").
                        First(&center, "id = ?", *school.ExamCenterID).Error; err == nil {
                        examCenterName = center.Name
                }
        }

        // Nom du directeur de l'école (signature « Le Directeur » du document —
        // premier directeur actif, même convention que les autres documents
        // officiels).
        directeurName := ""
        var dir models.User
        if err := database.DB.Select("full_name").
                Where("school_id = ? AND role = ? AND active = ?", school.ID, models.RoleDirector, true).
                Order("created_at ASC").First(&dir).Error; err == nil {
                directeurName = dir.FullName
        }

        // Année scolaire « 2026 2027 » (rentrée août/septembre → juillet) —
        // même convention que les autres documents officiels.
        now := time.Now()
        start := now.Year()
        if now.Month() < time.August {
                start--
        }

        var students []models.Student
        if err := database.DB.Where("class_id = ?", cls.ID).
                Order("last_name ASC, first_name ASC").Find(&students).Error; err != nil {
                middleware.JSONError(w, "erreur récupération élèves", http.StatusInternalServerError)
                return
        }
        rows := make([]StudentWithClass, 0, len(students))
        for _, s := range students {
                rows = append(rows, StudentWithClass{Student: s, ClassName: cls.Name, SchoolName: school.Name})
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "class": map[string]interface{}{
                        "id":    cls.ID,
                        "name":  cls.Name,
                        "level": cls.Level,
                },
                "school": map[string]interface{}{
                        "id":   school.ID,
                        "name": school.Name,
                        "code": school.Code,
                },
                "iep": map[string]interface{}{
                        "name":            iep.Name,
                        "region":          iep.Region,
                        "bp":              iep.BP,
                        "inspector_phone": iep.InspectorPhone,
                        "inspector_email": iep.InspectorEmail,
                },
                "directeur":      directeurName,
                "exam_center":    examCenterName,
                "annee_scolaire": fmt.Sprintf("%d %d", start, start+1),
                "students":       rows,
                "count":          len(rows),
        })
}

// CreateStudentRequest — payload pour créer un élève
type CreateStudentRequest struct {
        Matricule *string `json:"matricule,omitempty"` // fourni par le Ministère de l'Éducation (optionnel)
        ClassID   string  `json:"class_id"`
        FirstName string  `json:"first_name"`
        LastName  string  `json:"last_name"`
        Gender    string  `json:"gender"`               // M / F
        BirthYear *int    `json:"birth_year,omitempty"` // année de naissance seule, ex: 2006 (optionnel)
        BirthDate *string `json:"birth_date,omitempty"` // ISO 8601 (dormant — pas d'UI)
        // === Identité civile étendue (demande utilisateur) ===
        // Jour/mois complètent l'année ; textes trimés ("" → NULL).
        // Sémantique : création 0/absent/"" = non renseigné ; mise à jour
        // nil = inchangé, 0/"" = effacer (NULL).
        BirthDay    *int    `json:"birth_day,omitempty"`   // 1..31
        BirthMonth  *int    `json:"birth_month,omitempty"` // 1..12
        BirthPlace  *string `json:"birth_place,omitempty"` // lieu de naissance
        Nationality *string `json:"nationality,omitempty"` // nationalité
        FatherName  *string `json:"father_name,omitempty"` // nom et prénoms du père
        MotherName  *string `json:"mother_name,omitempty"` // nom et prénoms de la mère
        ActeNumber  *string `json:"acte_number,omitempty"` // n° de l'acte de naissance
        ActeDate    *string `json:"acte_date,omitempty"`   // date de l'acte de naissance
        ActePlace   *string `json:"acte_place,omitempty"`  // lieu d'établissement de l'acte
        // === Résultats de fin d'année (document officiel) ===
        // Scolarités : listes déroulantes 1..10 (création : 0/absent = non
        // renseigné ; mise à jour : nil = inchangé, 0 = effacer).
        ScolariteCours  *int `json:"scolarite_cours,omitempty"`
        ScolariteTotale *int `json:"scolarite_totale,omitempty"`
        // DecisionConseil — décision du conseil des maîtres : A | R | ABD
        // (mise à jour : nil = inchangé, "" = effacer).
        DecisionConseil *string `json:"decision_conseil,omitempty"`
}

// normalizeMatricule retourne nil si la string est vide (→ NULL en base),
// sinon un pointeur vers la valeur NORMALISÉE (Task 91-ter — casse/format) :
// majuscules (un matricule saisi « 27725171m » doit être reconnu égal à
// « 27725171M » par l'index unique et par le contrôle « déjà en base » —
// sinon un doublon de casse se glisse sous l'index) et retrait de tout
// séparateur non alphanumérique (espaces « 30032145 R », tirets « 29158779-v »,
// points, underscores, slashes) — le format Ministère est continu :
// chiffres + lettre. Plusieurs NULL peuvent coexister dans un unique index.
func normalizeMatricule(s string) *string {
        up := strings.ToUpper(strings.TrimSpace(s))
        var b strings.Builder
        for _, r := range up {
                if unicode.IsLetter(r) || unicode.IsDigit(r) {
                        b.WriteRune(r)
                }
        }
        clean := strings.TrimSpace(b.String())
        if clean == "" {
                return nil
        }
        return &clean
}

// accentFold — rabat les lettres accentuées courantes (français / noms
// ivoiriens) sur leur base, pour que « EUGENE » ≙ « EUGÈNE » dans la clé de
// comparaison des homonymes (Task 91).
var accentFold = map[rune]rune{
        'À': 'A', 'Á': 'A', 'Â': 'A', 'Ã': 'A', 'Ä': 'A', 'Å': 'A',
        'È': 'E', 'É': 'E', 'Ê': 'E', 'Ë': 'E',
        'Ì': 'I', 'Í': 'I', 'Î': 'I', 'Ï': 'I',
        'Ò': 'O', 'Ó': 'O', 'Ô': 'O', 'Õ': 'O', 'Ö': 'O',
        'Ù': 'U', 'Ú': 'U', 'Û': 'U', 'Ü': 'U',
        'Ç': 'C', 'Ñ': 'N', 'Ÿ': 'Y', 'Ý': 'Y',
}

// normNameKey — clé de comparaison des noms d'élèves (Task 91) : majuscules
// (insensible à la casse — « ruth oulaï » ≙ « Ruth Oulaï »), accents rabattus,
// séparateurs retirés (espaces, tabulations, tirets, points, virgules,
// apostrophes droites et typographiques, slashes, underscores — Task 91-ter).
// Tolère les variations de saisie (« N'GUESSAN » ≙ « NGUESSAN », doubles
// espaces, accents manquants).
// Périmètre (Task 97 — « le problème concerne uniquement la classe concernée
// … des élèves peuvent avoir le même nom mais ne pas appartenir à la même
// classe — accepter les doublons provenant de la classe concernée ») : la
// clé n'est comparée qu'au sein d'UNE MÊME CLASSE — deux homonymes de
// classes différentes sont deux élèves légitimes, acceptés sans fusion ni
// signalement. Elle n'est JAMAIS comparée entre deux classes ni entre deux
// écoles différentes.
func normNameKey(s string) string {
        up := strings.ToUpper(strings.TrimSpace(s))
        var b strings.Builder
        for _, r := range up {
                switch r {
                case ' ', '\t', '-', '.', ',', '\'', '’', '‘', '`', '´', '/', '_':
                        continue
                }
                if base, ok := accentFold[r]; ok {
                        b.WriteRune(base)
                } else {
                        b.WriteRune(r)
                }
        }
        return b.String()
}

// validateBirthYear vérifie que l'année de naissance est plausible :
// entre 1900 et l'année courante. Retourne une erreur lisible sinon
// (le handler la renvoie telle quelle au frontend en 400).
func validateBirthYear(y int) error {
        current := time.Now().Year()
        if y < 1900 || y > current {
                return fmt.Errorf("année de naissance invalide : %d (attendu entre 1900 et %d)", y, current)
        }
        return nil
}

// validateBirthDay vérifie la plage du jour de naissance (1..31 — la
// validité calendaire fine dépend du mois/année, on reste sur 1..31
// comme sur le formulaire d'inscription papier).
func validateBirthDay(d int) error {
        if d < 1 || d > 31 {
                return fmt.Errorf("jour de naissance invalide : %d (attendu entre 1 et 31)", d)
        }
        return nil
}

// validateBirthMonth vérifie la plage du mois de naissance (1..12).
func validateBirthMonth(m int) error {
        if m < 1 || m > 12 {
                return fmt.Errorf("mois de naissance invalide : %d (attendu entre 1 et 12)", m)
        }
        return nil
}

// normalizeTextPtr trime un champ texte optionnel : nil → nil (inchangé /
// non renseigné), "" ou blancs → nil (NULL en base), sinon la valeur trimée.
func normalizeTextPtr(s *string) *string {
        if s == nil {
                return nil
        }
        trimmed := strings.TrimSpace(*s)
        if trimmed == "" {
                return nil
        }
        return &trimmed
}

// validateScolarite vérifie la plage d'une scolarité (années) du document
// « RESULTATS DE FIN D'ANNEE » : liste déroulante 1..10.
func validateScolarite(field string, v int) error {
        if v < 1 || v > 10 {
                return fmt.Errorf("%s invalide : %d (attendu entre 1 et 10)", field, v)
        }
        return nil
}

// DecisionConseilA / R / ABD — domaine de la décision du conseil des
// maîtres (document « RESULTATS DE FIN D'ANNEE »).
const (
        DecisionConseilAdmis      = "A"
        DecisionConseilRedoublant = "R"
        DecisionConseilAbandon    = "ABD"
)

// isValidDecisionConseil — décision du conseil des maîtres valide.
func isValidDecisionConseil(d string) bool {
        switch d {
        case DecisionConseilAdmis, DecisionConseilRedoublant, DecisionConseilAbandon:
                return true
        }
        return false
}

// applyScolariteUpdate reporte une scolarité (cours ou totale) du payload sur
// le student en mode MISE À JOUR : nil = inchangé ; 0 = effacer (NULL) ;
// sinon valider la plage 1..10 puis affecter. Retourne une erreur (400).
func applyScolariteUpdate(field string, in *int, dst **int) error {
        if in == nil {
                return nil
        }
        if *in == 0 {
                *dst = nil
                return nil
        }
        if err := validateScolarite(field, *in); err != nil {
                return err
        }
        v := *in
        *dst = &v
        return nil
}

// applyDecisionConseilUpdate reporte la décision du conseil des maîtres en
// mode MISE À JOUR : nil = inchangé ; "" = effacer (NULL) ; sinon valider
// le domaine A|R|ABD puis affecter. Retourne une erreur (400).
func applyDecisionConseilUpdate(in *string, dst **string) error {
        if in == nil {
                return nil
        }
        d := strings.ToUpper(strings.TrimSpace(*in))
        if d == "" {
                *dst = nil
                return nil
        }
        if !isValidDecisionConseil(d) {
                return fmt.Errorf("décision du conseil des maîtres invalide : %q (attendu A, R ou ABD)", *in)
        }
        *dst = &d
        return nil
}

// CreateStudent creates a new student.
// Le matricule est fourni par le Ministère de l'Éducation ; il est optionnel.
// Si absent → NULL en base (affiché "N/A" côté frontend).
func CreateStudent(w http.ResponseWriter, r *http.Request) {
        // v8 (session 40) — la CORRECTION (PUT) est ouverte au conseiller
        // (périmètre sectoriel), mais PAS l'inscription de nouveaux élèves
        // (défense en profondeur : la matrice students:write est binaire,
        // l'interdit fin est appliqué ici — même modèle que la v4). Le
        // directeur/adjoint de l'école corrige ses propres données, l'admin
        // et l'admin IEP inscrivent si nécessaire.
        if role := ctxRole(r); role == models.RoleConseiller {
                middleware.JSONError(w, "accès refusé : le conseiller corrige les inscriptions existantes de son secteur — l'inscription d'un nouvel élève reste du ressort de l'école", http.StatusForbidden)
                return
        }
        var req CreateStudentRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.FirstName == "" || req.LastName == "" || req.ClassID == "" {
                middleware.JSONError(w, "first_name, last_name et class_id requis", http.StatusBadRequest)
                return
        }
        if req.Gender != "M" && req.Gender != "F" {
                middleware.JSONError(w, "gender doit être 'M' ou 'F'", http.StatusBadRequest)
                return
        }
        // Vérifier que la classe existe réellement en base (évite les élèves orphelins)
        var cls models.Class
        if err := database.DB.First(&cls, "id = ?", req.ClassID).Error; err != nil {
                middleware.JSONError(w, "classe introuvable — créez la classe avant d'y inscrire un élève", http.StatusBadRequest)
                return
        }

        // Si le matricule est fourni dans le body, on l'utilise ; sinon nil (NULL).
        var matricule *string
        if req.Matricule != nil {
                matricule = normalizeMatricule(*req.Matricule)
                if matricule != nil {
                        // Vérifier l'unicité explicitement pour renvoyer un message clair
                        var existing int64
                        database.DB.Model(&models.Student{}).Where("matricule = ?", *matricule).Count(&existing)
                        if existing > 0 {
                                middleware.JSONError(w, "un élève avec ce matricule existe déjà", http.StatusConflict)
                                return
                        }
                }
        }

        // Task 97 — anti-doublon par nom (périmètre CLASSE — demande :
        // « le problème concerne uniquement la classe concernée … des élèves
        // peuvent avoir le même nom mais ne pas appartenir à la même classe —
        // accepter les doublons provenant de la classe concernée ») : un
        // élève du même nom (casse/accents/séparateurs tolérés) déjà inscrit
        // DANS LA MÊME CLASSE → création refusée et signalée (409) avec
        // l'identité de l'élève existant. Deux homonymes de classes
        // différentes sont deux élèves légitimes : acceptés. Même nom +
        // même classe = même enfant : il faut corriger l'élève existant, pas
        // en créer une copie.
        type schoolStudentRow struct {
                models.Student
                ClassName string `gorm:"column:classname"`
        }
        var schoolStudents []schoolStudentRow
        database.DB.Table("students").
                Select("students.*, classes.name AS classname").
                Joins("JOIN classes ON classes.id = students.class_id").
                Where("classes.school_id = ?", cls.SchoolID).
                Order("students.created_at ASC").
                Scan(&schoolStudents)
        newKey := normNameKey(req.FirstName + " " + req.LastName)
        for _, s := range schoolStudents {
                if s.ClassID == req.ClassID && normNameKey(s.FirstName+" "+s.LastName) == newKey {
                        middleware.JSONError(w, fmt.Sprintf("doublon refusé : un élève du même nom « %s %s » est déjà inscrit dans cette classe — même nom + même classe = même élève : modifiez l'élève existant au lieu d'en créer une copie", s.FirstName, s.LastName), http.StatusConflict)
                        return
                }
        }

        student := models.Student{
                Matricule: matricule,
                ClassID:   req.ClassID,
                FirstName: req.FirstName,
                LastName:  req.LastName,
                Gender:    req.Gender,
        }

        // Date de naissance optionnelle
        if req.BirthDate != nil && *req.BirthDate != "" {
                t, err := time.Parse(time.RFC3339, *req.BirthDate)
                if err == nil {
                        student.BirthDate = &t
                }
        }

        // Année de naissance optionnelle (format court, ex: 2006).
        // Absente ou 0 → NULL (non renseignée).
        if req.BirthYear != nil && *req.BirthYear != 0 {
                if err := validateBirthYear(*req.BirthYear); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
                y := *req.BirthYear
                student.BirthYear = &y
        }

        // === Identité civile étendue (création : 0/absent/"" → NULL) ===
        if req.BirthDay != nil && *req.BirthDay != 0 {
                if err := validateBirthDay(*req.BirthDay); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
                v := *req.BirthDay
                student.BirthDay = &v
        }
        if req.BirthMonth != nil && *req.BirthMonth != 0 {
                if err := validateBirthMonth(*req.BirthMonth); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
                v := *req.BirthMonth
                student.BirthMonth = &v
        }
        student.BirthPlace = normalizeTextPtr(req.BirthPlace)
        student.Nationality = normalizeTextPtr(req.Nationality)
        student.FatherName = normalizeTextPtr(req.FatherName)
        student.MotherName = normalizeTextPtr(req.MotherName)
        student.ActeNumber = normalizeTextPtr(req.ActeNumber)
        student.ActeDate = normalizeTextPtr(req.ActeDate)
        student.ActePlace = normalizeTextPtr(req.ActePlace)

        // === Résultats de fin d'année (création : 0/absent → NULL) ===
        if req.ScolariteCours != nil && *req.ScolariteCours != 0 {
                if err := validateScolarite("scolarité dans le cours", *req.ScolariteCours); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
                v := *req.ScolariteCours
                student.ScolariteCours = &v
        }
        if req.ScolariteTotale != nil && *req.ScolariteTotale != 0 {
                if err := validateScolarite("scolarité totale", *req.ScolariteTotale); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
                v := *req.ScolariteTotale
                student.ScolariteTotale = &v
        }
        if req.DecisionConseil != nil && strings.TrimSpace(*req.DecisionConseil) != "" {
                d := strings.ToUpper(strings.TrimSpace(*req.DecisionConseil))
                if !isValidDecisionConseil(d) {
                        middleware.JSONError(w, fmt.Sprintf("décision du conseil des maîtres invalide : %q (attendu A, R ou ABD)", *req.DecisionConseil), http.StatusBadRequest)
                        return
                }
                student.DecisionConseil = &d
        }

        if err := database.DB.Create(&student).Error; err != nil {
                middleware.JSONError(w, "erreur création élève: "+err.Error(), http.StatusInternalServerError)
                return
        }
        jsonResponse(w, http.StatusCreated, student)
}

// UpdateStudent updates a student.
// Le matricule peut être modifié (ou effacé en envoyant une string vide).
//
// RBAC — la route PUT /api/students/{id} est ouverte à tout utilisateur
// authentifié (router.go) ; le contrôle fin est fait ICI :
//   - admin / inspector / director : module students:write (matrice RBAC) ;
//   - teacher (tenant du cours) : peut CORRIGER un élève de SA classe
//     (erreur de saisie sur le nom, les prénoms, l'année de naissance…) —
//     il ne peut NI déplacer l'élève vers une autre classe, NI modifier
//     le matricule (données administratives du Ministère), NI toucher aux
//     élèves des autres classes (création/suppression toujours interdites).
func UpdateStudent(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        var req CreateStudentRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }

        role := ctxRole(r)
        if role != models.RoleTeacher && !rbac.CanWrite(role, models.ModuleStudents) {
                middleware.JSONError(w, "accès refusé : modification d'élève non autorisée pour votre rôle", http.StatusForbidden)
                return
        }
        if role == models.RoleTeacher {
                // Le tenant du cours : pas de changement de classe ni de
                // matricule (les champs sont ignorés, pas rejetés — le
                // formulaire renvoie les valeurs inchangées).
                req.ClassID = ""
                req.Matricule = nil
        }

        var student models.Student
        if err := database.DB.First(&student, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "élève introuvable", http.StatusNotFound)
                return
        }

        // Scope teacher : l'élève doit appartenir à la classe dont il est
        // le titulaire (classes.teacher_id).
        if role == models.RoleTeacher {
                var cls models.Class
                if err := database.DB.First(&cls, "id = ?", student.ClassID).Error; err != nil ||
                        cls.TeacherID == nil || *cls.TeacherID != ctxUserID(r) {
                        middleware.JSONError(w, "accès refusé : élève hors de votre classe", http.StatusForbidden)
                        return
                }
        }

        // v8 (session 40) — scope conseiller : l'élève doit appartenir à une
        // école du SECTEUR du conseiller (élève → classe → école → sector_id).
        // La CORRECTION peut inclure le déplacement vers une autre classe et
        // la rectification du matricule ; la classe CIBLE d'un éventuel
        // déplacement est validée plus bas (même périmètre).
        if role == models.RoleConseiller {
                sectorID := conseillerSectorID(r)
                var cls models.Class
                if err := database.DB.First(&cls, "id = ?", student.ClassID).Error; err != nil {
                        middleware.JSONError(w, "classe introuvable", http.StatusNotFound)
                        return
                }
                var school models.School
                if err := database.DB.First(&school, "id = ?", cls.SchoolID).Error; err != nil ||
                        sectorID == "" || school.SectorID == nil || *school.SectorID != sectorID {
                        middleware.JSONError(w, "accès refusé : élève hors de votre secteur", http.StatusForbidden)
                        return
                }
        }

        if req.FirstName != "" {
                student.FirstName = req.FirstName
        }
        if req.LastName != "" {
                student.LastName = req.LastName
        }
        if req.Gender == "M" || req.Gender == "F" {
                student.Gender = req.Gender
        }
        if req.ClassID != "" {
                // v8 — conseiller : la classe cible d'un déplacement doit
                // aussi appartenir à SON secteur (pas de transfert hors
                // secteur, même involontaire).
                if role == models.RoleConseiller {
                        sectorID := conseillerSectorID(r)
                        var targetCls models.Class
                        if err := database.DB.First(&targetCls, "id = ?", req.ClassID).Error; err != nil {
                                middleware.JSONError(w, "classe cible introuvable", http.StatusNotFound)
                                return
                        }
                        var targetSchool models.School
                        if err := database.DB.First(&targetSchool, "id = ?", targetCls.SchoolID).Error; err != nil ||
                                sectorID == "" || targetSchool.SectorID == nil || *targetSchool.SectorID != sectorID {
                                middleware.JSONError(w, "accès refusé : classe cible hors de votre secteur", http.StatusForbidden)
                                return
                        }
                }
                // Task 53 — CHANGEMENT D'ÉCOLE (l'élève change d'établissement) :
                // si la classe cible appartient à une école différente de l'actuelle,
                // on trace le transfert dans le journal d'audit (le dossier de
                // l'élève — matricule, naissance, résultats — reste attaché à
                // l'élève lui-même).
                previousClassID := student.ClassID
                student.ClassID = req.ClassID
                var prevCls models.Class
                if errP := database.DB.First(&prevCls, "id = ?", previousClassID).Error; errP == nil {
                        var nextCls models.Class
                        if errN := database.DB.First(&nextCls, "id = ?", req.ClassID).Error; errN == nil &&
                                prevCls.SchoolID != nextCls.SchoolID {
                                LogAction(r, "student.school_transferred", "student", &id, map[string]interface{}{
                                        "from_school": prevCls.SchoolID,
                                        "to_school":   nextCls.SchoolID,
                                        "from_class":  prevCls.ID,
                                        "to_class":    nextCls.ID,
                                })
                        }
                }
        }
        if req.Matricule != nil {
                newMat := normalizeMatricule(*req.Matricule)
                // Vérifier l'unicité si la nouvelle valeur est non vide
                if newMat != nil {
                        var existing int64
                        database.DB.Model(&models.Student{}).
                                Where("matricule = ? AND id != ?", *newMat, id).
                                Count(&existing)
                        if existing > 0 {
                                middleware.JSONError(w, "un élève avec ce matricule existe déjà", http.StatusConflict)
                                return
                        }
                }
                student.Matricule = newMat
        }
        if req.BirthDate != nil && *req.BirthDate != "" {
                t, err := time.Parse(time.RFC3339, *req.BirthDate)
                if err == nil {
                        student.BirthDate = &t
                }
        }

        // Année de naissance : nil = champ non envoyé (inchangé) ;
        // 0 = effacer (NULL) ; sinon valider la plage et mettre à jour.
        if req.BirthYear != nil {
                if *req.BirthYear == 0 {
                        student.BirthYear = nil
                } else if err := validateBirthYear(*req.BirthYear); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                } else {
                        y := *req.BirthYear
                        student.BirthYear = &y
                }
        }

        // === Identité civile étendue : nil = inchangé ; 0/"" = effacer (NULL) ===
        if req.BirthDay != nil {
                if *req.BirthDay == 0 {
                        student.BirthDay = nil
                } else if err := validateBirthDay(*req.BirthDay); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                } else {
                        v := *req.BirthDay
                        student.BirthDay = &v
                }
        }
        if req.BirthMonth != nil {
                if *req.BirthMonth == 0 {
                        student.BirthMonth = nil
                } else if err := validateBirthMonth(*req.BirthMonth); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                } else {
                        v := *req.BirthMonth
                        student.BirthMonth = &v
                }
        }
        if req.BirthPlace != nil {
                student.BirthPlace = normalizeTextPtr(req.BirthPlace)
        }
        if req.Nationality != nil {
                student.Nationality = normalizeTextPtr(req.Nationality)
        }
        if req.FatherName != nil {
                student.FatherName = normalizeTextPtr(req.FatherName)
        }
        if req.MotherName != nil {
                student.MotherName = normalizeTextPtr(req.MotherName)
        }
        if req.ActeNumber != nil {
                student.ActeNumber = normalizeTextPtr(req.ActeNumber)
        }
        if req.ActeDate != nil {
                student.ActeDate = normalizeTextPtr(req.ActeDate)
        }
        if req.ActePlace != nil {
                student.ActePlace = normalizeTextPtr(req.ActePlace)
        }

        // === Résultats de fin d'année : nil = inchangé ; 0/"" = effacer (NULL) ===
        if err := applyScolariteUpdate("scolarité dans le cours", req.ScolariteCours, &student.ScolariteCours); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                return
        }
        if err := applyScolariteUpdate("scolarité totale", req.ScolariteTotale, &student.ScolariteTotale); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                return
        }
        if err := applyDecisionConseilUpdate(req.DecisionConseil, &student.DecisionConseil); err != nil {
                middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                return
        }

        if err := database.DB.Save(&student).Error; err != nil {
                middleware.JSONError(w, "erreur mise à jour", http.StatusInternalServerError)
                return
        }
        jsonResponse(w, http.StatusOK, student)
}

// DeleteStudent removes a student.
//
// v7 (session 41) — traçabilité : la suppression écrit désormais dans le
// journal d'audit (constaté manquant en session 39 — les élèves supprimés
// puis réimportés étaient invisibles dans l'historique ; la main totale
// du super admin s'accompagne de la trace de TOUTES les modifications).
func DeleteStudent(w http.ResponseWriter, r *http.Request) {
        // v8 (session 40) — la CORRECTION (PUT) est ouverte au conseiller
        // (périmètre sectoriel), mais PAS la suppression : un doublon ou une
        // inscription erronée se traite avec l'école ou l'IEP (défense en
        // profondeur — même modèle que CreateStudent).
        if role := ctxRole(r); role == models.RoleConseiller {
                middleware.JSONError(w, "accès refusé : le conseiller corrige les inscriptions existantes de son secteur — la suppression reste du ressort de l'école ou de l'IEP", http.StatusForbidden)
                return
        }
        id := chi.URLParam(r, "id")

        var student models.Student
        if err := database.DB.First(&student, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "élève introuvable", http.StatusNotFound)
                return
        }

        // Task 92 — suppression en CASCADE : l'élève peut porter des notes
        // (grades), des bulletins (report_cards), des résultats PDA
        // (pda_results) et des moyennes de session (student_session_results)
        // — aucune FK formelle vers students (intégrité applicative). Sans
        // cascade, ces lignes restent orphelines pour toujours (1257 grades
        // orphelins et 55 bulletins orphelins trouvés en base le 2026-12-17).
        // Transaction unique : soit tout est supprimé, soit rien.
        tx := database.DB.Begin()
        var delErr error
        for _, tbl := range []string{"grades", "pda_results", "report_cards", "student_session_results"} {
                if err := tx.Exec("DELETE FROM "+tbl+" WHERE student_id = ?", id).Error; err != nil {
                        delErr = err
                        break
                }
        }
        if delErr == nil {
                delErr = tx.Delete(&models.Student{}, "id = ?", id).Error
        }
        if delErr != nil {
                tx.Rollback()
                middleware.JSONError(w, "erreur suppression : "+delErr.Error(), http.StatusInternalServerError)
                return
        }
        if err := tx.Commit().Error; err != nil {
                middleware.JSONError(w, "erreur commit suppression : "+err.Error(), http.StatusInternalServerError)
                return
        }

        // Audit — suppression d'une donnée sensible : qui, quoi, quelles valeurs.
        sid := student.ID
        LogAction(r, "student.deleted", "student", &sid, map[string]interface{}{
                "matricule":  student.Matricule,
                "nom":        student.LastName,
                "prenoms":    student.FirstName,
                "sexe":       student.Gender,
                "class_id":   student.ClassID,
                "birth_year": student.BirthYear,
        })

        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// === Import Excel d'élèves (bulk) ===
// Permet à un directeur d'importer son fichier Excel (matricule, nom, prenoms,
// sexe, niveau) pour remplir sa base en une opération. Le frontend parse le
// Excel (SheetJS) et envoie un tableau JSON ; le backend fait le lookup
// niveau→class_id (case-insensitive), skip les doublons de matricule, et
// insère en transaction. RBAC : director = son école, admin = school_id du payload.

// BulkStudentInput — un élève à importer (class_name = "CP2" pas un UUID).
// Champs facultatifs (tous *string) : état civil élève — nationalité, lieu de
// naissance, père, mère, acte de naissance (n°, date, lieu). Vide = NULL.
type BulkStudentInput struct {
        Matricule   *string `json:"matricule,omitempty"`
        FirstName   string  `json:"first_name"`
        LastName    string  `json:"last_name"`
        Gender      string  `json:"gender"`     // M/F (ou MASCULIN/FEMININ — normalisé)
        ClassName   string  `json:"class_name"` // "CP2" — lookup par nom dans l'école
        Nationality *string `json:"nationality,omitempty"`
        BirthPlace  *string `json:"birth_place,omitempty"`
        FatherName  *string `json:"father_name,omitempty"`
        MotherName  *string `json:"mother_name,omitempty"`
        ActeNumber  *string `json:"acte_number,omitempty"`
        ActeDate    *string `json:"acte_date,omitempty"`
        ActePlace   *string `json:"acte_place,omitempty"`
        // Naissance (demande utilisateur « répercussion import → Modifier
        // l'élève ») : jour/mois/année renseignés par l'import Excel doivent
        // se retrouver pré-remplis dans le formulaire de modification.
        // nil = non renseigné (NULL en base) — mêmes validations que
        // CreateStudent/UpdateStudent (validateBirthDay/Month/Year).
        BirthDay   *int `json:"birth_day,omitempty"`   // 1..31
        BirthMonth *int `json:"birth_month,omitempty"` // 1..12
        BirthYear  *int `json:"birth_year,omitempty"`  // ex: 2016 (1900..année courante)
}

// BulkImportRequest — payload du POST /api/students/bulk.
type BulkImportRequest struct {
        SchoolID string             `json:"school_id"` // requis pour admin ; ignoré pour director (force ctxSchoolID)
        Students []BulkStudentInput `json:"students"`
}

// BulkImportResult — réponse : created/merged/skipped/failed avec détails.
// Merged (Task 91) : lignes absorbées par un homonyme déjà inscrit sans
// matricule — le matricule officiel est posé SUR l'élève existant (ID
// inchangé → notes, résultats, scolarité et décisions conservés).
// Task 97 : dédoublonnage par NOM SEUL au sein de LA CLASSE (demande :
// « le problème concerne uniquement la classe concernée » — deux homonymes
// de classes différentes sont acceptés ; insensible à la casse/accents/
// séparateurs) — chaque doublon ignoré/absorbé est signalé dans skipped[]
// ou merged[].
type BulkImportResult struct {
        Created int                `json:"created"`
        Merged  []BulkImportDetail `json:"merged"`
        Skipped []BulkImportDetail `json:"skipped"`
        Failed  []BulkImportDetail `json:"failed"`
        Total   int                `json:"total"`
}

type BulkImportDetail struct {
        Row       int    `json:"row"` // 1-based (ligne Excel, hors en-tête)
        Matricule string `json:"matricule,omitempty"`
        Reason    string `json:"reason"`
}

// normalizeGenderBulk convertit MASCULIN/FEMININ (ou variants) → M/F.
// Retourne "" si invalide.
func normalizeGenderBulk(s string) string {
        n := strings.ToUpper(strings.TrimSpace(s))
        switch n {
        case "MASCULIN", "M", "MALE", "G":
                return "M"
        case "FEMININ", "F", "FEMALE":
                return "F"
        default:
                return ""
        }
}

// BulkCreateStudents importe un tableau d'élèves dans l'école du directeur
// (ou l'école spécifiée pour un admin). Skip les matricules existants, signale
// les classes introuvables et les genres invalides. Insère en transaction GORM.
//
// RBAC :
//   - director : schoolID = ctxSchoolID() (son école, payload ignoré).
//   - admin    : schoolID = payload.SchoolID (requis).
//   - autres   : 403.
func BulkCreateStudents(w http.ResponseWriter, r *http.Request) {
        defer InvalidateDashboardCache() // Fix C: import étudiants → invalidate cache dashboard
        role := ctxRole(r)
        var schoolID string
        switch role {
        case "director":
                schoolID = ctxSchoolID(r)
                if schoolID == "" {
                        middleware.JSONError(w, "directeur sans école rattachée", http.StatusForbidden)
                        return
                }
        case "admin":
                // schoolID lu dans le payload ci-dessous
        default:
                middleware.JSONError(w, "rôle non autorisé (director ou admin requis)", http.StatusForbidden)
                return
        }

        var req BulkImportRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide : "+err.Error(), http.StatusBadRequest)
                return
        }
        if role == "admin" {
                schoolID = strings.TrimSpace(req.SchoolID)
                if schoolID == "" {
                        middleware.JSONError(w, "school_id requis pour un admin", http.StatusBadRequest)
                        return
                }
        }
        if len(req.Students) == 0 {
                middleware.JSONError(w, "aucun élève à importer", http.StatusBadRequest)
                return
        }

        // Charger toutes les classes de l'école une fois (map UPPER(name) → class_id).
        var classes []models.Class
        if err := database.DB.Where("school_id = ? AND active = ?", schoolID, true).
                Find(&classes).Error; err != nil {
                middleware.JSONError(w, "erreur récupération classes : "+err.Error(), http.StatusInternalServerError)
                return
        }
        classByName := make(map[string]string, len(classes))
        classNameByID := make(map[string]string, len(classes)) // pour les messages de fusion (Task 92)
        for _, c := range classes {
                classByName[strings.ToUpper(strings.TrimSpace(c.Name))] = c.ID
                classNameByID[c.ID] = c.Name
        }

        // Transaction pour insérer tous les élèves valides d'un coup.
        tx := database.DB.Begin()
        // Skipped/Failed initialisés à slice vide (pas nil) pour que le JSON
        // renvoie [] et non null — sinon le frontend .length crash (null.length).
        result := BulkImportResult{
                Total:   len(req.Students),
                Merged:  []BulkImportDetail{},
                Skipped: []BulkImportDetail{},
                Failed:  []BulkImportDetail{},
        }
        // Map des matricules déjà vus dans CE fichier (pour skip intra-fichier).
        seenInFile := make(map[string]bool)

        // === Détection d'homonymes (Task 91 — « les doublons sans matricule
        // s'effacent pour laisser place à ceux ayant le matricule, qui gardent
        // leurs notes ») ===
        // Préchargement de TOUS les élèves des classes de l'école :
        //  - sans matricule → candidats à l'ADOPTION (le matricule du fichier
        //    est posé sur l'élève existant, en place — ID inchangé donc notes,
        //    résultats, scolarité, décision conseil conservés) ;
        //  - tous → garde-fou : une ligne sans matricule homonyme d'un élève
        //    déjà inscrit est ignorée (pas de 3e copie).
        classIDs := make([]string, 0, len(classes))
        for _, c := range classes {
                classIDs = append(classIDs, c.ID)
        }
        var schoolStudents []models.Student
        if len(classIDs) > 0 {
                database.DB.Where("class_id IN ?", classIDs).
                        Order("created_at ASC").Find(&schoolStudents)
        }
        // Task 97 — dédoublonnage par nom + CLASSE (demande : « le problème
        // concerne uniquement la classe concernée … des élèves peuvent avoir
        // le même nom mais ne pas appartenir à la même classe — accepter les
        // doublons provenant de la classe concernée ») : la clé redevient
        // nom normalisé + classe — deux homonymes de classes différentes
        // sont deux élèves légitimes, jamais fusionnés ni signalés.
        type dupKey struct {
                name    string
                classID string
        }
        noMatByName := make(map[dupKey][]models.Student) // candidats à l'adoption (sans matricule, même classe)
        matByName := make(map[dupKey][]models.Student)   // élèves déjà matriculés (doublon refusé, même classe)
        anyByName := make(map[dupKey][]models.Student)   // tous (garde-fou anti 3e copie, même classe)
        for _, s := range schoolStudents {
                k := dupKey{normNameKey(s.FirstName + " " + s.LastName), s.ClassID}
                anyByName[k] = append(anyByName[k], s)
                if s.Matricule == nil || strings.TrimSpace(*s.Matricule) == "" {
                        noMatByName[k] = append(noMatByName[k], s)
                } else {
                        matByName[k] = append(matByName[k], s)
                }
        }
        adoptedIDs := make(map[string]bool) // élèves déjà absorbés dans cet import
        nameKeys := make(map[dupKey]int)    // (nom, classe) déjà traités dans cet import → ligne d'origine

        // Deux passes : 1) lignes AVEC matricule d'abord (elles « gagnent » —
        // création OU adoption d'un homonyme sans matricule), 2) lignes SANS
        // matricule (créées seulement si aucun homonyme n'existe — sinon
        // ignorées devant l'élève matriculé). La numérotation d'origine du
        // fichier est conservée dans le reporting.
        type rowIn struct {
                row int
                in  BulkStudentInput
        }
        ordered := make([]rowIn, 0, len(req.Students))
        for i, in := range req.Students {
                if normalizeMatricule(ptrToStr(in.Matricule)) != nil {
                        ordered = append(ordered, rowIn{row: i + 1, in: in})
                }
        }
        for i, in := range req.Students {
                if normalizeMatricule(ptrToStr(in.Matricule)) == nil {
                        ordered = append(ordered, rowIn{row: i + 1, in: in})
                }
        }

        for _, ri := range ordered {
                row := ri.row // 1-based d'origine (hors en-tête)
                in := ri.in

                // 1) Normaliser + valider le genre.
                gender := normalizeGenderBulk(in.Gender)
                if gender == "" {
                        result.Failed = append(result.Failed, BulkImportDetail{
                                Row: row, Matricule: ptrToStr(in.Matricule),
                                Reason: fmt.Sprintf("genre invalide : %q (attendu MASCULIN/FEMININ ou M/F)", in.Gender),
                        })
                        continue
                }

                // 2) Valider nom + prénoms non vides.
                firstName := strings.TrimSpace(in.FirstName)
                lastName := strings.TrimSpace(in.LastName)
                if firstName == "" || lastName == "" {
                        result.Failed = append(result.Failed, BulkImportDetail{
                                Row: row, Matricule: ptrToStr(in.Matricule),
                                Reason: "first_name et last_name requis",
                        })
                        continue
                }

                // 3) Lookup class_name → class_id (case-insensitive).
                className := strings.ToUpper(strings.TrimSpace(in.ClassName))
                classID, ok := classByName[className]
                if !ok {
                        result.Failed = append(result.Failed, BulkImportDetail{
                                Row: row, Matricule: ptrToStr(in.Matricule),
                                Reason: fmt.Sprintf("classe %q introuvable dans l'école (classes dispo : %s)", in.ClassName, classListStr(classByName)),
                        })
                        continue
                }

                // 4) Matricule : skip si déjà en base OU déjà vu dans ce fichier.
                var matricule *string
                if in.Matricule != nil {
                        matricule = normalizeMatricule(*in.Matricule)
                }
                if matricule != nil {
                        m := *matricule
                        if seenInFile[m] {
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row, Matricule: m,
                                        Reason: "matricule en double dans le fichier",
                                })
                                continue
                        }
                        var existing int64
                        tx.Model(&models.Student{}).Where("matricule = ?", m).Count(&existing)
                        if existing > 0 {
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row, Matricule: m,
                                        Reason: "matricule déjà en base",
                                })
                                continue
                        }
                        seenInFile[m] = true
                }

                // 5) Naissance : nil = non renseigné ; sinon valider les
                // plages (mêmes règles que l'inscription manuelle — une
                // valeur hors plage fait échouer LA ligne, pas le fichier).
                birthDay, birthMonth, birthYear := 0, 0, 0
                if in.BirthDay != nil {
                        birthDay = *in.BirthDay
                }
                if in.BirthMonth != nil {
                        birthMonth = *in.BirthMonth
                }
                if in.BirthYear != nil {
                        birthYear = *in.BirthYear
                }
                var birthDayPtr, birthMonthPtr, birthYearPtr *int
                if birthDay != 0 {
                        if err := validateBirthDay(birthDay); err != nil {
                                result.Failed = append(result.Failed, BulkImportDetail{
                                        Row: row, Matricule: ptrToStr(matricule),
                                        Reason: err.Error(),
                                })
                                continue
                        }
                        v := birthDay
                        birthDayPtr = &v
                }
                if birthMonth != 0 {
                        if err := validateBirthMonth(birthMonth); err != nil {
                                result.Failed = append(result.Failed, BulkImportDetail{
                                        Row: row, Matricule: ptrToStr(matricule),
                                        Reason: err.Error(),
                                })
                                continue
                        }
                        v := birthMonth
                        birthMonthPtr = &v
                }
                if birthYear != 0 {
                        if err := validateBirthYear(birthYear); err != nil {
                                result.Failed = append(result.Failed, BulkImportDetail{
                                        Row: row, Matricule: ptrToStr(matricule),
                                        Reason: err.Error(),
                                })
                                continue
                        }
                        v := birthYear
                        birthYearPtr = &v
                }

                // 6) Fusion / garde-fou homonymes (Task 91 ; périmètre CLASSE —
                // Task 97 : nom normalisé + même classe uniquement ; les
                // homonymes d'autres classes sont acceptés) puis insertion.
                fullName := normNameKey(firstName + " " + lastName)

                if matricule != nil {
                        // 6a-0) Doublon INTRA-FICHIER (même classe) : une ligne
                        // précédente de ce même fichier a déjà créé/fusionné ce
                        // nom DANS LA MÊME CLASSE (même nom + même classe = même
                        // élève) → la ligne est ignorée et signalée.
                        if prevRow, seen := nameKeys[dupKey{fullName, classID}]; seen {
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row, Matricule: *matricule,
                                        Reason: fmt.Sprintf("doublon : le nom « %s %s » figure déjà à la ligne %d du fichier pour cette même classe — même nom + même classe = même élève, ligne ignorée", firstName, lastName, prevRow),
                                })
                                continue
                        }
                        // 6a-1) Doublon déjà MATRICULÉ en base DANS LA MÊME
                        // CLASSE (autre matricule, même nom normalisé — casse/
                        // séparateurs tolérés) : deux matricules officiels pour
                        // le même nom dans une même classe = saisie double ; la
                        // ligne est ignorée et signalée (l'élève déjà inscrit
                        // fait foi). Un homonyme matriculé d'une AUTRE classe
                        // n'est pas un doublon (Task 97).
                        if len(matByName[dupKey{fullName, classID}]) > 0 {
                                ex := matByName[dupKey{fullName, classID}][0]
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row, Matricule: *matricule,
                                        Reason: fmt.Sprintf("doublon : « %s %s » (matricule %s) est déjà inscrit dans la classe %s — même nom + même classe = même élève, ligne ignorée", ex.FirstName, ex.LastName, ptrToStr(ex.Matricule), classNameByID[ex.ClassID]),
                                })
                                continue
                        }
                        // 6a) ADOPTION : un homonyme SANS matricule existe déjà
                        // DANS LA MÊME CLASSE (Task 97 — un homonyme d'une autre
                        // classe est un élève légitime, jamais adopté) → le
                        // matricule officiel du fichier est posé SUR l'élève
                        // existant, EN PLACE (ID inchangé → ses notes, ses
                        // résultats de session, sa scolarité et sa décision du
                        // conseil sont conservés) ; l'état civil manquant est
                        // complété depuis le fichier. Le doublon « s'efface »
                        // sans suppression ni transfert de notes.
                        var adopted *models.Student
                        for idx := range noMatByName[dupKey{fullName, classID}] {
                                cand := &noMatByName[dupKey{fullName, classID}][idx]
                                if adoptedIDs[cand.ID] {
                                        continue // déjà absorbé par une ligne précédente
                                }
                                if normNameKey(cand.FirstName+" "+cand.LastName) == fullName {
                                        candCopy := *cand
                                        adopted = &candCopy // plus ancien d'abord (created_at ASC au préchargement)
                                        break
                                }
                        }
                        if adopted != nil {
                                updates := map[string]interface{}{
                                        "matricule":  *matricule,
                                        "first_name": firstName,
                                        "last_name":  lastName,
                                }
                                if v := optStrPtr(in.Nationality); adopted.Nationality == nil && v != nil {
                                        updates["nationality"] = *v
                                }
                                if v := optStrPtr(in.BirthPlace); adopted.BirthPlace == nil && v != nil {
                                        updates["birth_place"] = *v
                                }
                                if v := optStrPtr(in.FatherName); adopted.FatherName == nil && v != nil {
                                        updates["father_name"] = *v
                                }
                                if v := optStrPtr(in.MotherName); adopted.MotherName == nil && v != nil {
                                        updates["mother_name"] = *v
                                }
                                if v := optStrPtr(in.ActeNumber); adopted.ActeNumber == nil && v != nil {
                                        updates["acte_number"] = *v
                                }
                                if v := optStrPtr(in.ActeDate); adopted.ActeDate == nil && v != nil {
                                        updates["acte_date"] = *v
                                }
                                if v := optStrPtr(in.ActePlace); adopted.ActePlace == nil && v != nil {
                                        updates["acte_place"] = *v
                                }
                                if adopted.BirthDay == nil && birthDayPtr != nil {
                                        updates["birth_day"] = *birthDayPtr
                                }
                                if adopted.BirthMonth == nil && birthMonthPtr != nil {
                                        updates["birth_month"] = *birthMonthPtr
                                }
                                if adopted.BirthYear == nil && birthYearPtr != nil {
                                        updates["birth_year"] = *birthYearPtr
                                }
                                if err := tx.Model(&models.Student{}).
                                        Where("id = ?", adopted.ID).
                                        Updates(updates).Error; err != nil {
                                        result.Failed = append(result.Failed, BulkImportDetail{
                                                Row: row, Matricule: *matricule,
                                                Reason: "erreur fusion homonyme : " + err.Error(),
                                        })
                                        continue
                                }
                                adoptedIDs[adopted.ID] = true
                                nameKeys[dupKey{fullName, classID}] = row
                                exClass := classNameByID[adopted.ClassID]
                                fusionMsg := fmt.Sprintf("fusion : homonyme déjà inscrit sans matricule dans la même classe (%s) — matricule posé sur l'élève existant, notes et dossier conservés", exClass)
                                result.Merged = append(result.Merged, BulkImportDetail{
                                        Row: row, Matricule: *matricule,
                                        Reason: fusionMsg,
                                })

                                // 6a-bis) ABSORPTION DES AUTRES DOUBLONS (Task 91-ter
                                // — casse/format) : d'autres homonymes sans matricule
                                // du MÊME nom dans LA MÊME CLASSE peuvent traîner
                                // (saisies manuelles répétées, imports successifs
                                // avant le correctif — ex. 8 copies d'un même élève).
                                // Chacun « s'efface » au profit de l'élève adopté :
                                // ses notes (grades), résultats PDA et bulletins sont
                                // RÉASSIGNÉS à l'adopté (aucune note perdue), ses
                                // moyennes de session (cache recalculable au boot
                                // depuis les grades) sont supprimées, puis la ligne
                                // est supprimée. Une entrée merged[] par absorption.
                                for idx := range noMatByName[dupKey{fullName, classID}] {
                                        dup := &noMatByName[dupKey{fullName, classID}][idx]
                                        if adoptedIDs[dup.ID] || dup.ID == adopted.ID {
                                                continue
                                        }
                                        if normNameKey(dup.FirstName+" "+dup.LastName) != fullName {
                                                continue
                                        }
                                        // pda_results : contrainte unique (exam_id, student_id)
                                        // — les doublons déjà présents chez l'adopté sont
                                        // supprimés, les autres réassignés.
                                        if err := tx.Exec(
                                                "DELETE FROM pda_results p USING pda_results q WHERE p.student_id = ? AND q.student_id = ? AND p.exam_id = q.exam_id",
                                                adopted.ID, dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon (pda) : " + err.Error(),
                                                })
                                                continue
                                        }
                                        if err := tx.Exec("UPDATE pda_results SET student_id = ? WHERE student_id = ?",
                                                adopted.ID, dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon (pda) : " + err.Error(),
                                                })
                                                continue
                                        }
                                        if err := tx.Exec("UPDATE grades SET student_id = ? WHERE student_id = ?",
                                                adopted.ID, dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon (grades) : " + err.Error(),
                                                })
                                                continue
                                        }
                                        if err := tx.Exec("UPDATE report_cards SET student_id = ? WHERE student_id = ?",
                                                adopted.ID, dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon (bulletins) : " + err.Error(),
                                                })
                                                continue
                                        }
                                        if err := tx.Exec("DELETE FROM student_session_results WHERE student_id = ?",
                                                dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon (moyennes) : " + err.Error(),
                                                })
                                                continue
                                        }
                                        if err := tx.Delete(&models.Student{}, "id = ?", dup.ID).Error; err != nil {
                                                result.Failed = append(result.Failed, BulkImportDetail{
                                                        Row: row, Matricule: *matricule,
                                                        Reason: "erreur absorption doublon : " + err.Error(),
                                                })
                                                continue
                                        }
                                        adoptedIDs[dup.ID] = true
                                        result.Merged = append(result.Merged, BulkImportDetail{
                                                Row: row, Matricule: *matricule,
                                                Reason: fmt.Sprintf("doublon sans matricule absorbé : un homonyme supplémentaire (%s %s) existait dans la même classe (%s) — ses notes ont été rattachées à l'élève matriculé", dup.FirstName, dup.LastName, classNameByID[dup.ClassID]),
                                        })
                                }
                                continue
                        }
                } else {
                        // 6b) Ligne SANS matricule : « s'efface » si un élève du
                        // même nom existe déjà DANS LA MÊME CLASSE (Task 97 —
                        // les homonymes d'autres classes sont acceptés), déjà en
                        // base OU créé/absorbé plus haut dans ce fichier — pas de
                        // copie.
                        if prevRow, seen := nameKeys[dupKey{fullName, classID}]; seen {
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row,
                                        Reason: fmt.Sprintf("doublon sans matricule : le nom « %s %s » figure déjà à la ligne %d du fichier pour cette même classe — ligne ignorée (l'élève déjà inscrit fait foi)", firstName, lastName, prevRow),
                                })
                                continue
                        }
                        if len(anyByName[dupKey{fullName, classID}]) > 0 {
                                ex := anyByName[dupKey{fullName, classID}][0]
                                result.Skipped = append(result.Skipped, BulkImportDetail{
                                        Row: row,
                                        Reason: fmt.Sprintf("doublon sans matricule : un élève du même nom (%s %s) est déjà inscrit dans la classe %s — ligne ignorée (l'élève déjà inscrit fait foi, ses notes sont conservées)", ex.FirstName, ex.LastName, classNameByID[ex.ClassID]),
                                })
                                continue
                        }
                }

                // 7) Insérer (état civil facultatif : trim, vide → NULL).
                st := models.Student{
                        Matricule:   matricule,
                        ClassID:     classID,
                        FirstName:   firstName,
                        LastName:    lastName,
                        Gender:      gender,
                        Nationality: optStrPtr(in.Nationality),
                        BirthPlace:  optStrPtr(in.BirthPlace),
                        FatherName:  optStrPtr(in.FatherName),
                        MotherName:  optStrPtr(in.MotherName),
                        ActeNumber:  optStrPtr(in.ActeNumber),
                        ActeDate:    optStrPtr(in.ActeDate),
                        ActePlace:   optStrPtr(in.ActePlace),
                        BirthDay:    birthDayPtr,
                        BirthMonth:  birthMonthPtr,
                        BirthYear:   birthYearPtr,
                }
                if err := tx.Create(&st).Error; err != nil {
                        result.Failed = append(result.Failed, BulkImportDetail{
                                Row: row, Matricule: ptrToStr(matricule),
                                Reason: "erreur création : " + err.Error(),
                        })
                        continue
                }
                result.Created++
                nameKeys[dupKey{fullName, classID}] = row // bloque les lignes suivantes du même nom DANS LA MÊME CLASSE (Task 97 — homonymes d'autres classes acceptés)
        }

        if err := tx.Commit().Error; err != nil {
                middleware.JSONError(w, "erreur commit transaction : "+err.Error(), http.StatusInternalServerError)
                return
        }

        jsonResponse(w, http.StatusOK, result)
}

// ptrToStr retourne la valeur pointée, ou "" si nil. Utilisé pour le reporting.
func ptrToStr(s *string) string {
        if s == nil {
                return ""
        }
        return *s
}

// optStrPtr trimme une chaîne optionnelle : nil/vide → nil (NULL en base).
func optStrPtr(s *string) *string {
        if s == nil {
                return nil
        }
        t := strings.TrimSpace(*s)
        if t == "" {
                return nil
        }
        return &t
}

// classListStr retourne les noms de classes dispo (pour message d'erreur).
func classListStr(m map[string]string) string {
        keys := make([]string, 0, len(m))
        for k := range m {
                keys = append(keys, k)
        }
        return strings.Join(keys, ", ")
}

package handlers

// === Synthèse GLOBALE des compositions — toutes les écoles, chaque mois ===
// Document « SYNTHÈSE GLOBALE DES COMPOSITIONS DU MOIS DE … » (module
// Résultats → onglet « Synthèse globale ») : pour UNE composition mensuelle,
// une ligne par ÉCOLE du périmètre de l'utilisateur (effectifs, présents,
// admis G/F/T + taux de réussite + moyenne /20 normalisée), groupées par IEP
// avec sous-totaux, et une ligne TOTAL. Le frontend génère les 3 formats
// (PDF / Word / Excel) à partir de ces données JSON — même infrastructure
// que le classement (lib/global-synthese-exports.ts).
//
// Périmètre (RBAC, même convention que le palmarès / ListSessions) :
//   - admin              : toute la DREN (toutes les écoles)
//   - inspector          : les écoles de SON IEP
//   - conseiller         : les écoles de SON secteur — et le document porte
//     SON nom de secteur (header.sector_name → « chaque conseiller doit
//     avoir les synthèses globales de son secteur » : en-tête institutionnel
//     « SECTEUR PÉDAGOGIQUE DE … », titre, sections et fichiers exports)
//   - director / teacher : SON école (l'onglet est masqué dans l'UI —
//     leur synthèse reste le document par école « Synthèses PDF »)
//   - parent : refusé (portail dédié)
//
// Sessions retenues : COMPOSITIONS (eval_type=composition) du mois/année
// demandés, status open / closed / validated / archived — draft (aucune
// note saisie) et cancelled sont exclus. Si une école possède plusieurs
// compositions dans le même mois (rare — Approche A), la plus récente
// (eval_number le plus élevé) est retenue pour éviter le double comptage
// des effectifs.
//
// Source des moyennes : student_session_results (moyennes PRÉCALCULÉES,
// recalculées à chaque saisie/suppression de note + backfill au boot —
// même source que le palmarès) : agrégation en Go sans recalcul.
//
// Échelles : CP /10, CE et CM /20 (formule école). La colonne « Moyenne »
// du document global est NORMALISÉE sur /20 (moyenne × 20 / échelle de
// l'élève) pour comparer des valeurs homogènes entre niveaux ; le seuil
// d'admission reste calculé PAR ÉLÈVE sur son échelle propre
// (passThreshold_settings × échelle / 20 — 5/10 au CP, 10/20 au CE/CM).
//
// DEUX TYPES de synthèse (paramètre optionnel group — Task 94 : « la
// synthèse globale concerne d'une part l'ensemble des classes de CP1 au
// CM1 et d'autre part les classes de CM2 ») :
//   - group=cp1-cm1 : classes de CP1 au CM1 (hors CM2)
//   - group=cm2     : uniquement les classes de CM2 (classe d'examen CEPE)
//   - absent        : TOUTES les classes actives (comportement historique)
// Le filtrage porte sur classes.name (grade EXACT — CP1, CP2, CE1, CE2,
// CM1, CM2 ; classes.level ne porte que le cycle CP/CE/CM et ne
// distinguerait pas CM1 de CM2). Les écoles sans classe du groupe
// sélectionné (ex. maternelles pour CM2) sont retirées du document :
// aucune ligne à 0 inscrit, le compteur d'écoles reste significatif.

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"sygren-api/database"
	"sygren-api/middleware"
	"sygren-api/models"
)

// GlobalSyntheseRow — une ligne du document (une ÉCOLE).
type GlobalSyntheseRow struct {
	SchoolID   string `json:"school_id"`
	SchoolName string `json:"school_name"`
	SchoolCode string `json:"school_code"`
	IEPID      string `json:"iep_id"`
	IEPName    string `json:"iep_name"`
	IEPRegion  string `json:"iep_region"`
	SectorName string `json:"sector_name"`
	SessionID  string `json:"session_id"`
	EvalNumber int    `json:"eval_number"`
	Status     string `json:"status"` // open (provisoire) / closed / validated / archived

	InscritsG int     `json:"inscrits_g"`
	InscritsF int     `json:"inscrits_f"`
	InscritsT int     `json:"inscrits_t"`
	PresentsG int     `json:"presents_g"`
	PresentsF int     `json:"presents_f"`
	PresentsT int     `json:"presents_t"`
	AdmisG    int     `json:"admis_g"`
	AdmisF    int     `json:"admis_f"`
	AdmisT    int     `json:"admis_t"`
	TauxG     float64 `json:"taux_g"` // % admis / présents (0 si aucun présent)
	TauxF     float64 `json:"taux_f"`
	TauxT     float64 `json:"taux_t"`

	// Moyenne de l'école NORMALISÉE /20 (moyenne des moyennes des élèves
	// présents) + somme brute (pour les sous-totaux IEP et le TOTAL :
	// moyenne pondérée = Σ somme_moyennes / Σ présents).
	Moyenne    float64 `json:"moyenne"`
	MoyenneSum float64 `json:"moyenne_sum"`
}

// GlobalSyntheseTotals — ligne TOTAL du document (toutes les écoles).
type GlobalSyntheseTotals struct {
	Schools    int     `json:"schools"`
	InscritsG  int     `json:"inscrits_g"`
	InscritsF  int     `json:"inscrits_f"`
	InscritsT  int     `json:"inscrits_t"`
	PresentsG  int     `json:"presents_g"`
	PresentsF  int     `json:"presents_f"`
	PresentsT  int     `json:"presents_t"`
	AdmisG     int     `json:"admis_g"`
	AdmisF     int     `json:"admis_f"`
	AdmisT     int     `json:"admis_t"`
	TauxG      float64 `json:"taux_g"`
	TauxF      float64 `json:"taux_f"`
	TauxT      float64 `json:"taux_t"`
	Moyenne    float64 `json:"moyenne"`     // moyenne pondérée /20
	MoyenneSum float64 `json:"moyenne_sum"` // Σ (cohérence avec les lignes)
}

// GlobalSyntheseHeader — en-tête institutionnel du document.
// single_iep=true → toutes les écoles dépendent d'UNE inspection
// (nom + région affichés) ; sinon le document reste générique
// (le nom de chaque IEP apparaît dans les sections du tableau).
type GlobalSyntheseHeader struct {
	IEPName        string `json:"iep_name"`
	IEPRegion      string `json:"iep_region"`
	SingleIEP      bool   `json:"single_iep"`
	InspectorName  string `json:"inspector_name"`
	InspectorPhone string `json:"inspector_phone"`
	IEPBP          string `json:"iep_bp"`
	// Nom du SECTEUR du conseiller (vide pour les autres rôles) — les
	// exports affichent « SECTEUR PÉDAGOGIQUE DE … » et le titre porte
	// « … DU SECTEUR DE … ». Résolu depuis users.sector_id → sectors.name
	// (même source que le filtre de périmètre ci-dessous).
	SectorName string `json:"sector_name"`
}

// GetGlobalSyntheseData — GET /api/reports/global-synthese?month=&year=&group=
func GetGlobalSyntheseData(w http.ResponseWriter, r *http.Request) {
	month, errM := strconv.Atoi(r.URL.Query().Get("month"))
	year, errY := strconv.Atoi(r.URL.Query().Get("year"))
	if errM != nil || errY != nil || month < 1 || month > 12 || year <= 2000 {
		middleware.JSONError(w, "paramètres month (1-12) et year requis", http.StatusBadRequest)
		return
	}

	// Type de synthèse (Task 94) : CP1→CM1 ou CM2 — optionnel, vide =
	// toutes les classes (comportement historique, plus utilisé par l'UI).
	group := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("group")))
	groupLabel := ""         // libellé document (« CP1 AU CM1 » / « CM2 ») — vide en historique
	var groupLevels []string // grades de classes retenus — nil = toutes les classes
	switch group {
	case "cp1-cm1":
		groupLevels = []string{"CP1", "CP2", "CE1", "CE2", "CM1"}
		groupLabel = "CP1 AU CM1"
	case "cm2":
		groupLevels = []string{"CM2"}
		groupLabel = "CM2"
	case "":
		// historique : toutes les classes actives
	default:
		middleware.JSONError(w, "paramètre group invalide (cp1-cm1 ou cm2)", http.StatusBadRequest)
		return
	}

	role := ctxRole(r)
	if role == models.RoleParent {
		middleware.JSONError(w, "accès refusé", http.StatusForbidden)
		return
	}

	// === Périmètre des ÉCOLES (JOIN schools — même convention que
	// palmaresScope / ListSessions) ===
	q := database.DB.Model(&models.EvaluationSession{}).
		Joins("JOIN schools ON schools.id = evaluation_sessions.school_id").
		Where("evaluation_sessions.eval_type = ?", "composition").
		Where("evaluation_sessions.month = ?", month).
		Where("evaluation_sessions.year = ?", year).
		Where("evaluation_sessions.status IN ?", []string{"open", "closed", "validated", "archived"})

	scopeEmpty := false
	conseillerSector := "" // secteur du conseiller courant (identité du document)
	switch role {
	case "director", "teacher":
		schoolID := ctxSchoolID(r)
		if schoolID == "" {
			scopeEmpty = true
		} else {
			q = q.Where("evaluation_sessions.school_id = ?", schoolID)
		}
	case models.RoleConseiller:
		sectorID := conseillerSectorID(r)
		if sectorID == "" {
			scopeEmpty = true
		} else {
			conseillerSector = sectorID
			q = q.Where("schools.sector_id = ?", sectorID)
		}
	case "inspector":
		iepID := ctxIEPID(r)
		if iepID == "" {
			scopeEmpty = true
		} else {
			q = q.Where("schools.iep_id = ?", iepID)
		}
		// admin : toute la DREN (aucun filtre supplémentaire)
	}

	// Sessions de composition du mois dans le périmètre.
	sessions := []models.EvaluationSession{}
	if !scopeEmpty {
		if err := q.Find(&sessions).Error; err != nil {
			middleware.JSONError(w, "erreur de lecture des sessions", http.StatusInternalServerError)
			return
		}
	}

	// Une seule session par école (eval_number le plus élevé — le plus
	// récent du mois) pour éviter le double comptage des effectifs.
	kept := map[string]models.EvaluationSession{}
	for _, s := range sessions {
		if cur, ok := kept[s.SchoolID]; !ok || s.EvalNumber > cur.EvalNumber {
			kept[s.SchoolID] = s
		}
	}

	rows := make([]GlobalSyntheseRow, 0, len(kept))
	iepMap := map[string]models.IEP{}
	if len(kept) > 0 {
		sessionIDs := make([]string, 0, len(kept))
		schoolIDSet := map[string]bool{}
		for _, s := range kept {
			sessionIDs = append(sessionIDs, s.ID)
			schoolIDSet[s.SchoolID] = true
		}

		// Écoles + IEP + secteurs des sessions retenues.
		schools := []models.School{}
		ids := make([]string, 0, len(schoolIDSet))
		for id := range schoolIDSet {
			ids = append(ids, id)
		}
		database.DB.Where("id IN ?", ids).Find(&schools)
		iepIDSet := map[string]bool{}
		sectorIDSet := map[string]bool{}
		for _, sc := range schools {
			if sc.IEPID != "" {
				iepIDSet[sc.IEPID] = true
			}
			if sc.SectorID != nil && *sc.SectorID != "" {
				sectorIDSet[*sc.SectorID] = true
			}
		}
		iepIDs := make([]string, 0, len(iepIDSet))
		for id := range iepIDSet {
			iepIDs = append(iepIDs, id)
		}
		var ieps []models.IEP
		database.DB.Where("id IN ?", iepIDs).Find(&ieps)
		for _, ie := range ieps {
			iepMap[ie.ID] = ie
		}

		sectorMap := map[string]string{}
		if len(sectorIDSet) > 0 {
			sids := make([]string, 0, len(sectorIDSet))
			for id := range sectorIDSet {
				sids = append(sids, id)
			}
			var sectors []models.Sector
			database.DB.Where("id IN ?", sids).Find(&sectors)
			for _, sec := range sectors {
				sectorMap[sec.ID] = sec.Name
			}
		}

		// Exemptions des sessions retenues (une par session, lookup en liste).
		exemptionsBySession := map[string][]models.SessionExemption{}
		var exemptions []models.SessionExemption
		database.DB.Where("session_id IN ?", sessionIDs).Find(&exemptions)
		for _, e := range exemptions {
			exemptionsBySession[e.SessionID] = append(exemptionsBySession[e.SessionID], e)
		}

		// Classes actives des écoles du périmètre (inscrits + exemption)
		// restreintes au type de synthèse (grade EXACT classes.name).
		classes := []models.Class{}
		cq := database.DB.Where("school_id IN ? AND active = ?", ids, true)
		if len(groupLevels) > 0 {
			cq = cq.Where("name IN ?", groupLevels)
		}
		cq.Find(&classes)
		classMap := map[string]models.Class{}
		for _, c := range classes {
			classMap[c.ID] = c
		}

		// Inscrits : tous les élèves des classes ACTIVES de l'école
		// (même convention que le document de synthèse par école : les
		// classes exemptées comptent dans l'effectif, pas dans les
		// présents/admis).
		var students []models.Student
		database.DB.Where("class_id IN ?", classIDsOf(classes)).Find(&students)
		studentMap := map[string]models.Student{}
		inscritsBySchool := map[string][3]int{}
		for _, st := range students {
			studentMap[st.ID] = st
			cls, ok := classMap[st.ClassID]
			if !ok {
				continue
			}
			acc := inscritsBySchool[cls.SchoolID]
			if st.Gender == "M" {
				acc[0]++
			} else {
				acc[1]++
			}
			acc[2]++
			inscritsBySchool[cls.SchoolID] = acc
		}

		// Moyennes précalculées des sessions retenues (élèves avec moyenne).
		var results []models.StudentSessionResult
		database.DB.Where("session_id IN ? AND has_average = ?", sessionIDs, true).Find(&results)

		// Seuil de réussite des settings (exprimé sur /20).
		_, passThreshold, _ := GetSystemSettings()

		// Agrégation par école : présents (élèves de classes actives non
		// exemptées), admis (moyenne ≥ seuil sur l'échelle de l'élève),
		// moyennes normalisées /20.
		type agg struct {
			presents [3]int
			admis    [3]int
			avgSum   float64 // Σ moyennes normalisées /20
		}
		aggBySchool := map[string]*agg{}
		for _, res := range results {
			cls, ok := classMap[res.ClassID]
			if !ok {
				continue // classe inactive ou hors périmètre
			}
			if isExemptedList(exemptionsBySession[res.SessionID], res.ClassID, res.ClassLevel) {
				continue
			}
			st, ok := studentMap[res.StudentID]
			if !ok {
				continue
			}
			sess := kept[cls.SchoolID]
			if sess.ID != res.SessionID {
				continue // résultat d'une session non retenue (double composition)
			}
			a := aggBySchool[cls.SchoolID]
			if a == nil {
				a = &agg{}
				aggBySchool[cls.SchoolID] = a
			}
			// Seuil effectif sur l'échelle PROPRE de l'élève
			// (passThreshold settings /20 → 5/10 au CP, 10/20 au CE/CM).
			scale := res.AverageScale
			if scale <= 0 {
				scale = int(averageScaleForLevel(res.ClassLevel))
			}
			effectiveThreshold := passThreshold * float64(scale) / 20.0
			admitted := res.Average >= effectiveThreshold
			norm := res.Average * 20.0 / float64(scale)
			if st.Gender == "M" {
				a.presents[0]++
				if admitted {
					a.admis[0]++
				}
			} else {
				a.presents[1]++
				if admitted {
					a.admis[1]++
				}
			}
			a.presents[2]++
			if admitted {
				a.admis[2]++
			}
			a.avgSum += norm
		}

		// Lignes par école (IEP puis nom d'école).
		for _, sc := range schools {
			sess, ok := kept[sc.ID]
			if !ok {
				continue
			}
			iep := iepMap[sc.IEPID]
			sector := ""
			if sc.SectorID != nil {
				sector = sectorMap[*sc.SectorID]
			}
			row := GlobalSyntheseRow{
				SchoolID:   sc.ID,
				SchoolName: sc.Name,
				SchoolCode: sc.Code,
				IEPID:      sc.IEPID,
				IEPName:    iep.Name,
				IEPRegion:  iep.Region,
				SectorName: sector,
				SessionID:  sess.ID,
				EvalNumber: sess.EvalNumber,
				Status:     sess.Status,
			}
			if ins, ok := inscritsBySchool[sc.ID]; ok {
				row.InscritsG, row.InscritsF, row.InscritsT = ins[0], ins[1], ins[2]
			}
			// Type de synthèse : l'école sans classe du groupe
			// sélectionné (0 inscrit — ex. maternelle pour CM2) ne
			// figure pas dans le document.
			if groupLabel != "" && row.InscritsT == 0 {
				continue
			}
			if a, ok := aggBySchool[sc.ID]; ok {
				row.PresentsG, row.PresentsF, row.PresentsT = a.presents[0], a.presents[1], a.presents[2]
				row.AdmisG, row.AdmisF, row.AdmisT = a.admis[0], a.admis[1], a.admis[2]
				row.MoyenneSum = round2Global(a.avgSum)
				if a.presents[2] > 0 {
					row.Moyenne = round2Global(a.avgSum / float64(a.presents[2]))
				}
			}
			if row.PresentsG > 0 {
				row.TauxG = round2Global(float64(row.AdmisG) / float64(row.PresentsG) * 100)
			}
			if row.PresentsF > 0 {
				row.TauxF = round2Global(float64(row.AdmisF) / float64(row.PresentsF) * 100)
			}
			if row.PresentsT > 0 {
				row.TauxT = round2Global(float64(row.AdmisT) / float64(row.PresentsT) * 100)
			}
			rows = append(rows, row)
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].IEPName != rows[j].IEPName {
				return rows[i].IEPName < rows[j].IEPName
			}
			return rows[i].SchoolName < rows[j].SchoolName
		})
	}

	// TOTAL global.
	var totals GlobalSyntheseTotals
	iepNames := map[string]bool{}
	for _, rw := range rows {
		totals.InscritsG += rw.InscritsG
		totals.InscritsF += rw.InscritsF
		totals.InscritsT += rw.InscritsT
		totals.PresentsG += rw.PresentsG
		totals.PresentsF += rw.PresentsF
		totals.PresentsT += rw.PresentsT
		totals.AdmisG += rw.AdmisG
		totals.AdmisF += rw.AdmisF
		totals.AdmisT += rw.AdmisT
		totals.MoyenneSum += rw.MoyenneSum
		if rw.IEPName != "" {
			iepNames[rw.IEPName] = true
		}
	}
	totals.Schools = len(rows)
	if totals.PresentsG > 0 {
		totals.TauxG = round2Global(float64(totals.AdmisG) / float64(totals.PresentsG) * 100)
	}
	if totals.PresentsF > 0 {
		totals.TauxF = round2Global(float64(totals.AdmisF) / float64(totals.PresentsF) * 100)
	}
	if totals.PresentsT > 0 {
		totals.TauxT = round2Global(float64(totals.AdmisT) / float64(totals.PresentsT) * 100)
	}
	if totals.PresentsT > 0 {
		totals.Moyenne = round2Global(totals.MoyenneSum / float64(totals.PresentsT))
	}

	// En-tête institutionnel : si toutes les écoles relèvent d'UNE seule
	// IEP (cas inspector / conseiller / directeur), le document porte son
	// nom + région ; sinon en-tête générique DREN (région de la 1re IEP).
	header := GlobalSyntheseHeader{}
	if len(rows) > 0 {
		first := iepMap[rows[0].IEPID]
		header.IEPRegion = first.Region
		if len(iepNames) == 1 {
			header.SingleIEP = true
			header.IEPName = rows[0].IEPName
			header.InspectorName = first.InspectorName
			header.InspectorPhone = first.InspectorPhone
			header.IEPBP = first.BP
		}
	}

	// Secteur du conseiller : le document est une synthèse DE SON SECTEUR
	// (résolu même si aucune composition ce mois — la vue peut alors
	// afficher « Aucune composition … dans le secteur de … »).
	if conseillerSector != "" {
		var sec models.Sector
		if err := database.DB.Select("name").First(&sec, "id = ?", conseillerSector).Error; err == nil {
			header.SectorName = sec.Name
		}
	}

	// Sessions provisoires (open) — avertissement UI + pied de document.
	provisional := 0
	for _, rw := range rows {
		if rw.Status == "open" {
			provisional++
		}
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"month":             month,
		"year":              year,
		"group":             group,
		"group_label":       groupLabel,
		"eval_label":        "Compositions",
		"schools_count":     len(rows),
		"provisional_count": provisional,
		"header":            header,
		"schools":           rows,
		"totals":            totals,
	})
}

// classIDsOf — IDs d'une liste de classes (IN SQL).
func classIDsOf(classes []models.Class) []string {
	out := make([]string, 0, len(classes))
	for _, c := range classes {
		out = append(out, c.ID)
	}
	return out
}

// round2Global — arrondi à 2 décimales (affichage document) — nom dédié
// (round2 existe déjà dans end_of_year.go).
func round2Global(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

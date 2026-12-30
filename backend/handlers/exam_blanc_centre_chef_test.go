package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sygren-api/database"
	"sygren-api/middleware"
	"sygren-api/models"

	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// setupCentreChefDB — base de test commune : une IEP, deux centres, trois
// écoles (A et B rattachées au CENTRE GAMMA, C sans centre) + sessions.
func setupCentreChefDB(t *testing.T) (idGamma, schA, schB, schC string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/centrechef.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("ouverture sqlite : %v", err)
	}
	if err := db.AutoMigrate(
		&models.ExamCenter{}, &models.School{}, &models.EvaluationSession{}, &models.User{},
	); err != nil {
		t.Fatalf("automigrate : %v", err)
	}
	database.DB = db

	idGamma = "cen-gamma"
	if err := db.Create(&models.ExamCenter{ID: idGamma, IEPID: "iep-1", Name: "CENTRE GAMMA"}).Error; err != nil {
		t.Fatalf("create center : %v", err)
	}
	for _, s := range []models.School{
		{ID: "sch-a", IEPID: "iep-1", Code: "EPA", Name: "ÉCOLE A", ExamCenterID: &idGamma},
		{ID: "sch-b", IEPID: "iep-1", Code: "EPB", Name: "ÉCOLE B", ExamCenterID: &idGamma},
		{ID: "sch-c", IEPID: "iep-1", Code: "EPC", Name: "ÉCOLE C"},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("create school : %v", err)
		}
	}
	schA, schB, schC = "sch-a", "sch-b", "sch-c"
	return idGamma, schA, schB, schC
}

// TestExamBlancChefOnAllCentreReleves — « le centre regroupe un ensemble
// d'écoles... son nom est inscrit sur tous les relevés de ce centre » :
// examBlancDirectorName renvoie le nom du chef au niveau du CENTRE pour les
// sessions d'examen blanc de TOUTES les écoles rattachées au centre, même
// quand seule la session d'une autre école l'a désigné ; le nom saisi sur la
// session reste prioritaire ; hors exam_blanc la résolution est vide.
func TestExamBlancChefOnAllCentreReleves(t *testing.T) {
	idGamma, schA, schB, schC := setupCentreChefDB(t)

	// Chef désigné au niveau du CENTRE (cas réel : la session de l'école A
	// vient d'enregistrer le chef — voir UpdateChefCentre).
	if err := database.DB.Model(&models.ExamCenter{}).
		Where("id = ?", idGamma).
		Update("chef_centre_name", "KOUASSI LE CHEF").Error; err != nil {
		t.Fatalf("update centre chef : %v", err)
	}

	sessA := models.EvaluationSession{ID: "s-a", SchoolID: schA, EvalType: "exam_blanc",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "open", ChefCentreName: "KOUASSI LE CHEF", ExamCenterID: &idGamma}
	sessB := models.EvaluationSession{ID: "s-b", SchoolID: schB, EvalType: "exam_blanc",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "open"}
	sessC := models.EvaluationSession{ID: "s-c", SchoolID: schC, EvalType: "exam_blanc",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "open"}
	sessComp := models.EvaluationSession{ID: "s-d", SchoolID: schA, EvalType: "composition",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "open"}
	for _, s := range []models.EvaluationSession{sessA, sessB, sessC, sessComp} {
		if err := database.DB.Create(&s).Error; err != nil {
			t.Fatalf("create session : %v", err)
		}
	}

	var schARec, schBRec, schCRec models.School
	for _, tc := range []struct {
		sess  models.EvaluationSession
		sch   *models.School
		want  string
		label string
	}{
		{sessA, &schARec, "KOUASSI LE CHEF", "nom saisi sur la session (prioritaire)"},
		{sessB, &schBRec, "KOUASSI LE CHEF", "école du même centre SANS nom sur sa session — chef du CENTRE"},
		{sessC, &schCRec, "", "école hors centre — case directeur inchangée"},
		{sessComp, &schARec, "", "composition — le directeur de l'école signe"},
	} {
		if tc.sch != nil && tc.sch.ID == "" {
			if err := database.DB.First(tc.sch, "id = ?", tc.sess.SchoolID).Error; err != nil {
				t.Fatalf("load school : %v", err)
			}
		}
		got := examBlancDirectorName(&tc.sess, tc.sch)
		if got != tc.want {
			t.Fatalf("%s : attendu %q, obtenu %q", tc.label, tc.want, got)
		}
	}

	// Le nom de la SESSION reste prioritaire sur un centre déjà désigné par
	// un autre nom (correction ponctuelle possible sans toucher au centre).
	sessB.ChefCentreName = "NOM CORRIGÉ SESSION"
	if got := examBlancDirectorName(&sessB, &schBRec); got != "NOM CORRIGÉ SESSION" {
		t.Fatalf("priorité nom de session : attendu %q, obtenu %q", "NOM CORRIGÉ SESSION", got)
	}
}

// TestUpdateChefCentrePropagatesNameToCentre — le formulaire « Chef de
// centre » (PUT /api/sessions/{id}/chef-centre) mémorise le nom au niveau du
// CENTRE : l'école B, rattachée au même centre mais sans session désignée,
// récupère le chef via examBlancDirectorName ; et GET
// /api/exam-centers/{id}/schools affiche les écoles du centre choisi
// (« le centre regroupe un ensemble d'écoles qui s'affiche lorsque le chef
// de centre le choisit ») — avec 403 hors IEP.
func TestUpdateChefCentrePropagatesNameToCentre(t *testing.T) {
	idGamma, schA, schB, _ := setupCentreChefDB(t)

	sessA := models.EvaluationSession{ID: "s-a", SchoolID: schA, EvalType: "exam_blanc",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "draft"}
	sessB := models.EvaluationSession{ID: "s-b", SchoolID: schB, EvalType: "exam_blanc",
		EvalNumber: 1, Year: 2027, Month: 1, Status: "draft"}
	for _, s := range []models.EvaluationSession{sessA, sessB} {
		if err := database.DB.Create(&s).Error; err != nil {
			t.Fatalf("create session : %v", err)
		}
	}
	if err := database.DB.Create(&models.User{ID: "usr-dir-a", FullName: "Directeur A",
		Role: models.RoleDirector, SchoolID: &schA, Active: true}).Error; err != nil {
		t.Fatalf("create user : %v", err)
	}

	r := chi.NewRouter()
	r.Put("/api/sessions/{id}/chef-centre", UpdateChefCentre)
	r.Get("/api/exam-centers/{id}/schools", ListExamCenterSchools)

	// 1. Le directeur de l'école A désigne le chef + son centre.
	body := `{"chef_centre_name":"DIALLO LE CHEF","exam_center_id":"` + idGamma + `"}`
	req := httptest.NewRequest("PUT", "/api/sessions/s-a/chef-centre", strings.NewReader(body))
	ctx := context.WithValue(req.Context(), middleware.CtxUserID, "usr-dir-a")
	ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleDirector)
	ctx = context.WithValue(ctx, middleware.CtxSchoolID, schA)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("chef-centre status attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
	}

	// 2. Le nom est mémorisé au niveau du CENTRE.
	var centre models.ExamCenter
	if err := database.DB.First(&centre, "id = ?", idGamma).Error; err != nil {
		t.Fatalf("load centre : %v", err)
	}
	if centre.ChefCentreName != "DIALLO LE CHEF" {
		t.Fatalf("chef du centre attendu %q, obtenu %q", "DIALLO LE CHEF", centre.ChefCentreName)
	}

	// 3. La session de l'école B (même centre, jamais désignée) récupère le
	// chef du centre — « son nom est inscrit sur tous les relevés de ce
	// centre ».
	var schBRec models.School
	if err := database.DB.First(&schBRec, "id = ?", schB).Error; err != nil {
		t.Fatalf("load school b : %v", err)
	}
	var sessBRec models.EvaluationSession
	if err := database.DB.First(&sessBRec, "id = ?", sessB.ID).Error; err != nil {
		t.Fatalf("load session b : %v", err)
	}
	if got := examBlancDirectorName(&sessBRec, &schBRec); got != "DIALLO LE CHEF" {
		t.Fatalf("école B : chef du centre attendu %q, obtenu %q", "DIALLO LE CHEF", got)
	}

	// 4. GET /schools — les écoles du centre s'affichent pour le directeur.
	reqSch := httptest.NewRequest("GET", "/api/exam-centers/"+idGamma+"/schools", nil)
	ctxSch := context.WithValue(reqSch.Context(), middleware.CtxUserID, "usr-dir-a")
	ctxSch = context.WithValue(ctxSch, middleware.CtxRole, models.RoleDirector)
	ctxSch = context.WithValue(ctxSch, middleware.CtxSchoolID, schA)
	recSch := httptest.NewRecorder()
	r.ServeHTTP(recSch, reqSch.WithContext(ctxSch))
	if recSch.Code != http.StatusOK {
		t.Fatalf("schools status attendu 200, obtenu %d : %s", recSch.Code, recSch.Body.String())
	}
	var schoolsResp struct {
		ExamCenter struct {
			ID             string `json:"id"`
			Name           string `json:"name"`
			ChefCentreName string `json:"chef_centre_name"`
		} `json:"exam_center"`
		Schools []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Code string `json:"code"`
		} `json:"schools"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(recSch.Body.Bytes(), &schoolsResp); err != nil {
		t.Fatalf("unmarshal schools : %v", err)
	}
	if schoolsResp.Count != 2 || schoolsResp.ExamCenter.ChefCentreName != "DIALLO LE CHEF" {
		t.Fatalf("attendu 2 écoles + chef %q, obtenu %d + %q : %s",
			"DIALLO LE CHEF", schoolsResp.Count, schoolsResp.ExamCenter.ChefCentreName, recSch.Body.String())
	}
	seen := map[string]bool{}
	for _, s := range schoolsResp.Schools {
		seen[s.ID] = true
	}
	if !seen["sch-a"] || !seen["sch-b"] {
		t.Fatalf("écoles du centre incomplètes : %s", recSch.Body.String())
	}

	// 5. Un directeur d'une école hors IEP (ici sans IEP) est refusé.
	if err := database.DB.Create(&models.User{ID: "usr-dir-x", FullName: "Directeur X",
		Role: models.RoleDirector, Active: true}).Error; err != nil {
		t.Fatalf("create user x : %v", err)
	}
	reqX := httptest.NewRequest("GET", "/api/exam-centers/"+idGamma+"/schools", nil)
	ctxX := context.WithValue(reqX.Context(), middleware.CtxUserID, "usr-dir-x")
	ctxX = context.WithValue(ctxX, middleware.CtxRole, models.RoleDirector)
	recX := httptest.NewRecorder()
	r.ServeHTTP(recX, reqX.WithContext(ctxX))
	if recX.Code != http.StatusForbidden {
		t.Fatalf("schools hors IEP : attendu 403, obtenu %d : %s", recX.Code, recX.Body.String())
	}
}

// TestExamBlancCM2NotExempted — régression : l'exemptation automatique des
// classes non-CM2 d'un examen blanc est PAR CLASSE (Level nil). La classe
// CM2 porte le même niveau « CM » que le CM1 : une exemption par niveau
// « CM » frappait aussi le CM2 et aucune note d'examen blanc ne pouvait
// être saisie (skipped_exempted=15/15 constaté en production). Le CM1 reste
// exempté par sa classe ; le CM2 n'est PAS exempté et la saisie passe.
func TestExamBlancCM2NotExempted(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/exemptcm2.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("ouverture sqlite : %v", err)
	}
	if err := db.AutoMigrate(&models.School{}, &models.Class{}, &models.EvaluationSession{}, &models.SessionExemption{}); err != nil {
		t.Fatalf("automigrate : %v", err)
	}
	database.DB = db

	if err := db.Create(&models.School{ID: "sch-x", IEPID: "iep-1", Code: "EPX", Name: "ÉCOLE X"}).Error; err != nil {
		t.Fatalf("create school : %v", err)
	}
	classes := []models.Class{
		{ID: "cls-cm2", SchoolID: "sch-x", Name: "CM2", Level: "CM", Active: true},
		{ID: "cls-cm1", SchoolID: "sch-x", Name: "CM1", Level: "CM", Active: true},
		{ID: "cls-cp1", SchoolID: "sch-x", Name: "CP1", Level: "CP", Active: true},
	}
	for _, c := range classes {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("create class : %v", err)
		}
	}
	if err := db.Create(&models.EvaluationSession{ID: "s-x", SchoolID: "sch-x",
		EvalType: "exam_blanc", EvalNumber: 1, Year: 2027, Month: 1, Status: "open"}).Error; err != nil {
		t.Fatalf("create session : %v", err)
	}

	n := exemptNonCm2Classes("s-x", "sch-x")
	if n != 2 {
		t.Fatalf("classes exemptées attendues 2 (CM1 + CP1), obtenu %d", n)
	}
	if isExempted("s-x", "cls-cm2", "CM") {
		t.Fatal("CM2 : exempté — la saisie des notes d'examen blanc est bloquée (bug niveau « CM »)")
	}
	if !isExempted("s-x", "cls-cm1", "CM") {
		t.Fatal("CM1 : attendu exempté (classe non concernée par l'examen blanc)")
	}
	if !isExempted("s-x", "cls-cp1", "CP") {
		t.Fatal("CP1 : attendu exempté (classe non concernée par l'examen blanc)")
	}
}

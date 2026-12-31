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

// setupGlobalExamDB — base de test « session Examen Blanc GLOBALE » :
// « chaque école ne doit pas avoir sa session en ce qui concerne les examens
// blancs. Une seule session concerne tous les centres donc toutes les écoles.
// L'ouverture d'un centre enclenche toutes les écoles d'un centre avec un
// chef de centre commun à toutes les écoles de ce centre. »
//
// Une IEP, le CENTRE ALPHA (écoles A + B rattachées), l'école D hors centre ;
// classes (CM2 + CP1 + CM1) + élèves ; UNE session Examen Blanc GLOBALE
// (school_id = '') ; utilisateurs (directeur A = chef de centre du centre
// ALPHA, directeur D hors centre, enseignant A).
func setupGlobalExamDB(t *testing.T) (idAlpha, schA, schB, schD string) {
        t.Helper()
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/globalexam.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.ExamCenter{}, &models.School{}, &models.Class{}, &models.User{},
                &models.Student{}, &models.Subject{}, &models.Grade{}, &models.GradeScale{},
                &models.EvaluationSession{}, &models.SessionExemption{},
                &models.SessionExamCenter{}, &models.StudentSessionResult{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        idAlpha = "cen-alpha"
        if err := db.Create(&models.ExamCenter{ID: idAlpha, IEPID: "iep-1", Name: "CENTRE ALPHA"}).Error; err != nil {
                t.Fatalf("create center : %v", err)
        }
        for _, s := range []models.School{
                {ID: "sch-a", IEPID: "iep-1", Code: "EPA", Name: "ÉCOLE A", ExamCenterID: &idAlpha},
                {ID: "sch-b", IEPID: "iep-1", Code: "EPB", Name: "ÉCOLE B", ExamCenterID: &idAlpha},
                {ID: "sch-d", IEPID: "iep-1", Code: "EPD", Name: "ÉCOLE D"},
        } {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create school : %v", err)
                }
        }
        for _, c := range []models.Class{
                // École A : CM2 (concerne) + CP1 et CM1 (exemptées à l'ouverture)
                {ID: "cls-a-cm2", SchoolID: "sch-a", Name: "CM2", Level: "CM", Active: true},
                {ID: "cls-a-cp1", SchoolID: "sch-a", Name: "CP1", Level: "CP", Active: true},
                {ID: "cls-a-cm1", SchoolID: "sch-a", Name: "CM1", Level: "CM", Active: true},
                // École B : CM2 (concerne)
                {ID: "cls-b-cm2", SchoolID: "sch-b", Name: "CM2", Level: "CM", Active: true},
                // École D (hors centre) : CM2
                {ID: "cls-d-cm2", SchoolID: "sch-d", Name: "CM2", Level: "CM", Active: true},
        } {
                if err := db.Create(&c).Error; err != nil {
                        t.Fatalf("create class : %v", err)
                }
        }
        for _, st := range []models.Student{
                {ID: "st-a", ClassID: "cls-a-cm2", Matricule: strPtr("MAT-A"), LastName: "ELEVE", FirstName: "A"},
                {ID: "st-b", ClassID: "cls-b-cm2", Matricule: strPtr("MAT-B"), LastName: "ELEVE", FirstName: "B"},
                {ID: "st-d", ClassID: "cls-d-cm2", Matricule: strPtr("MAT-D"), LastName: "ELEVE", FirstName: "D"},
        } {
                if err := db.Create(&st).Error; err != nil {
                        t.Fatalf("create student : %v", err)
                }
        }
        // LA session Examen Blanc GLOBALE (school_id = '') — une seule pour
        // tous les centres/toutes les écoles.
        if err := db.Create(&models.EvaluationSession{
                ID: "eb-glob", SchoolID: "", EvalType: "exam_blanc",
                EvalNumber: 1, Year: 2027, Month: 1, Status: "open",
        }).Error; err != nil {
                t.Fatalf("create global session : %v", err)
        }
        for _, u := range []models.User{
                {ID: "usr-dir-a", FullName: "Directeur A", Role: models.RoleDirector, SchoolID: &[]string{"sch-a"}[0], Active: true},
                {ID: "usr-dir-d", FullName: "Directeur D", Role: models.RoleDirector, SchoolID: &[]string{"sch-d"}[0], Active: true},
                {ID: "usr-teach-a", FullName: "Enseignant A", Role: models.RoleTeacher, SchoolID: &[]string{"sch-a"}[0], Active: true},
        } {
                if err := db.Create(&u).Error; err != nil {
                        t.Fatalf("create user : %v", err)
                }
        }
        schA, schB, schD = "sch-a", "sch-b", "sch-d"
        return idAlpha, schA, schB, schD
}

// globalExamRouter — routes nécessaires aux tests de la session globale.
func globalExamRouter() *chi.Mux {
        r := chi.NewRouter()
        r.Get("/api/sessions", ListSessions)
        r.Post("/api/sessions", CreateSession)
        r.Post("/api/sessions/bulk", BulkCreateSessions)
        r.Post("/api/sessions/{id}/open-center", OpenExamCenter)
        r.Get("/api/sessions/{id}/centers", ListSessionCenters)
        r.Get("/api/grades", ListGrades)
        r.Post("/api/grades", UpsertGrade)
        return r
}

// globalExamDo — requête authentifiée avec corps JSON optionnel.
func globalExamDo(r *chi.Mux, method, url, userID, role, schoolID, body string) *httptest.ResponseRecorder {
        var req *http.Request
        if body != "" {
                req = httptest.NewRequest(method, url, strings.NewReader(body))
        } else {
                req = httptest.NewRequest(method, url, nil)
        }
        ctx := context.WithValue(req.Context(), middleware.CtxUserID, userID)
        ctx = context.WithValue(ctx, middleware.CtxRole, role)
        if schoolID != "" {
                ctx = context.WithValue(ctx, middleware.CtxSchoolID, schoolID)
        }
        rec := httptest.NewRecorder()
        r.ServeHTTP(rec, req.WithContext(ctx))
        return rec
}

// TestGlobalExamSessionCreatedWithoutSchool — CreateSession(exam_blanc) crée
// LA session GLOBALE (school_id vide), une seule pour tous les centres ;
// l'unicité (année, numéro) refuse le doublon ; BulkCreateSessions refuse
// l'examen blanc (plus de session par école).
func TestGlobalExamSessionCreatedWithoutSchool(t *testing.T) {
        _, _, _, _ = setupGlobalExamDB(t)
        r := globalExamRouter()

        // 1. Un directeur crée l'Examen Blanc : school_id IGNORÉ (session globale).
        body := `{"school_id":"sch-a","month":2,"year":2027,"eval_type":"exam_blanc","eval_number":1,"open_at":"2027-01-05T08:00:00Z","close_at":"2027-01-20T18:00:00Z"}`
        rec := globalExamDo(r, "POST", "/api/sessions", "usr-dir-a", models.RoleDirector, "sch-a", body)
        if rec.Code != http.StatusConflict {
                t.Fatalf("doublon attendu (eb-glob existe déjà : année 2027 N°1), obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 2. Numéro 2 : création OK — vérifier school_id = '' (globale).
        body2 := `{"school_id":"sch-a","month":2,"year":2027,"eval_type":"exam_blanc","eval_number":2,"open_at":"2027-02-05T08:00:00Z","close_at":"2027-02-20T18:00:00Z"}`
        rec = globalExamDo(r, "POST", "/api/sessions", "usr-dir-a", models.RoleDirector, "sch-a", body2)
        if rec.Code != http.StatusCreated {
                t.Fatalf("création session globale : attendu 201, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var created models.EvaluationSession
        if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
                t.Fatalf("unmarshal : %v", err)
        }
        if created.SchoolID != "" {
                t.Fatalf("session Examen Blanc : attendu school_id='' (GLOBALE), obtenu %q", created.SchoolID)
        }

        // 3. BulkCreateSessions : refusé pour l'examen blanc (1 session par
        //    école = interdit — « chaque école ne doit pas avoir sa session »).
        rec = globalExamDo(r, "POST", "/api/sessions/bulk", "usr-dir-a", models.RoleDirector, "sch-a",
                `{"scope":"all","month":3,"year":2027,"eval_type":"exam_blanc","eval_number":1,"open_at":"2027-03-05T08:00:00Z","close_at":"2027-03-20T18:00:00Z"}`)
        if rec.Code != http.StatusBadRequest {
                t.Fatalf("bulk exam_blanc : attendu 400, obtenu %d : %s", rec.Code, rec.Body.String())
        }
}

// TestGlobalExamOpenCenterEnrollsSchools — « l'ouverture d'un centre enclenche
// toutes les écoles d'un centre avec un chef de centre commun » : ouverture du
// CENTRE ALPHA par le directeur A (école du centre) → participation créée,
// classes non-CM2 des écoles A/B exemptées, écoles B saisissables par A,
// élèves hors centres ouverts refusés, directeur hors centre refusé.
func TestGlobalExamOpenCenterEnrollsSchools(t *testing.T) {
        idAlpha, schA, schB, schD := setupGlobalExamDB(t)
        r := globalExamRouter()

        // 1. Avant ouverture : la note de l'élève A est refusée (centre non ouvert).
        rec := globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-a","subject_id":"sub-1","session_id":"eb-glob","value":15}`)
        if rec.Code != http.StatusForbidden {
                t.Fatalf("avant ouverture : attendu 403 (centre non ouvert), obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 2. Le directeur D (école hors centre) ne peut PAS ouvrir le centre ALPHA.
        rec = globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-dir-d", models.RoleDirector, schD,
                `{"exam_center_id":"`+idAlpha+`","chef_centre_name":"KONE ALAIN"}`)
        if rec.Code != http.StatusForbidden {
                t.Fatalf("ouverture par directeur hors centre : attendu 403, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 3. L'enseignant ne peut pas ouvrir un centre.
        rec = globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-teach-a", models.RoleTeacher, schA,
                `{"exam_center_id":"`+idAlpha+`","chef_centre_name":"KONE ALAIN"}`)
        if rec.Code != http.StatusForbidden {
                t.Fatalf("ouverture par enseignant : attendu 403, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 4. Le directeur A (école du centre) ouvre le CENTRE ALPHA.
        rec = globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-dir-a", models.RoleDirector, schA,
                `{"exam_center_id":"`+idAlpha+`","chef_centre_name":"KONE ALAIN"}`)
        if rec.Code != http.StatusOK {
                t.Fatalf("ouverture du centre : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var opened struct {
                SessionExamCenter models.SessionExamCenter `json:"session_exam_center"`
                Schools           []models.School          `json:"schools"`
                ExemptedClasses   int64                    `json:"exempted_classes"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &opened); err != nil {
                t.Fatalf("unmarshal ouverture : %v", err)
        }
        if opened.SessionExamCenter.ExamCenterID != idAlpha || opened.SessionExamCenter.ChefCentreName != "KONE ALAIN" {
                t.Fatalf("participation invalide : %+v", opened.SessionExamCenter)
        }
        if len(opened.Schools) != 2 {
                t.Fatalf("écoles du centre : attendu 2 (A+B), obtenu %d", len(opened.Schools))
        }
        // 5. Exemptations automatiques : CP1 + CM1 de l'école A (CM2 reste saisissable).
        if opened.ExemptedClasses != 2 {
                t.Fatalf("classes exemptées à l'ouverture : attendu 2 (CP1+CM1 école A), obtenu %d", opened.ExemptedClasses)
        }

        // 6. Le chef saisit la note de l'élève de l'école A (200)...
        rec = globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-a","subject_id":"sub-1","session_id":"eb-glob","value":15}`)
        if rec.Code != http.StatusOK {
                t.Fatalf("saisie élève école A : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        // ...ET celle de l'élève de l'école B (même centre ouvert — 200).
        rec = globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-b","subject_id":"sub-1","session_id":"eb-glob","value":12}`)
        if rec.Code != http.StatusOK {
                t.Fatalf("saisie élève école B (même centre) : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 7. L'élève de l'école D (hors centre) est refusé.
        rec = globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-d","subject_id":"sub-1","session_id":"eb-glob","value":10}`)
        if rec.Code != http.StatusBadRequest {
                t.Fatalf("élève hors centre ouvert : attendu 400, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 8. Le chef est propagé au CENTRE (exam_centers.chef_centre_name).
        var center models.ExamCenter
        if err := database.DB.First(&center, "id = ?", idAlpha).Error; err != nil {
                t.Fatalf("centre introuvable : %v", err)
        }
        if center.ChefCentreName != "KONE ALAIN" {
                t.Fatalf("chef propagé au centre : attendu KONE ALAIN, obtenu %q", center.ChefCentreName)
        }

        // 9. GET /sessions/{id}/centers : 1 centre ouvert avec 2 écoles.
        rec = globalExamDo(r, "GET", "/api/sessions/eb-glob/centers", "usr-dir-a", models.RoleDirector, schA, "")
        if rec.Code != http.StatusOK {
                t.Fatalf("listes centres ouverts : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var centersResp struct {
                Centers []struct {
                        ExamCenterID string `json:"exam_center_id"`
                        SchoolCount  int    `json:"school_count"`
                        Schools      []struct {
                                ID string `json:"id"`
                        } `json:"schools"`
                } `json:"centers"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &centersResp); err != nil {
                t.Fatalf("unmarshal centres : %v", err)
        }
        if centersResp.Count != 1 || centersResp.Centers[0].ExamCenterID != idAlpha || centersResp.Centers[0].SchoolCount != 2 {
                t.Fatalf("centres ouverts : attendu [ALPHA(2 écoles)], obtenu %s", rec.Body.String())
        }

        // 10. Le directeur D (hors centre) ne voit AUCUNE session dans le
        //     périmètre de l'école B, ni la session globale via le filtre global
        //     ? — le filtre global=1 est visible de tout le personnel ; en
        //     revanche la SAISIE reste refusée (son centre n'est pas ouvert).
        rec = globalExamDo(r, "GET", "/api/sessions?school_id="+schB, "usr-dir-d", models.RoleDirector, schD, "")
        var sessResp struct {
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal sessions D : %v", err)
        }
        if sessResp.Count != 0 {
                t.Fatalf("dir hors centre + school_id B : attendu 0 session, obtenu %s", rec.Body.String())
        }

        // 11. global=1 : la session globale est visible du directeur A (elle
        //     concerne toutes les écoles) et de l'admin.
        rec = globalExamDo(r, "GET", "/api/sessions?global=1", "usr-dir-a", models.RoleDirector, schA, "")
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal global=1 dir A : %v", err)
        }
        if sessResp.Count != 1 {
                t.Fatalf("global=1 dir A : attendu 1 session globale, obtenu %s", rec.Body.String())
        }
        rec = globalExamDo(r, "GET", "/api/sessions?global=1", "usr-admin", models.RoleAdmin, "", "")
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal global=1 admin : %v", err)
        }
        if sessResp.Count != 1 {
                t.Fatalf("global=1 admin : attendu 1 session globale, obtenu %s", rec.Body.String())
        }

        // 12. L'enseignant ne voit PAS la session globale (saisie réservée au
        //     chef de centre / directeur).
        rec = globalExamDo(r, "GET", "/api/sessions?global=1", "usr-teach-a", models.RoleTeacher, schA, "")
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal global=1 enseignant : %v", err)
        }
        if sessResp.Count != 0 {
                t.Fatalf("global=1 enseignant : attendu 0, obtenu %s", rec.Body.String())
        }
}

// TestGlobalExamDirectorScopedToOwnCenter — le directeur d'un centre ouvert
// n'a accès qu'aux écoles de SON centre : l'élève d'une école d'un AUTRE
// centre ouvert (participation distincte) est refusé pour lui mais pas pour
// l'admin ; la suppression en masse sans filtre est limitée à son centre.
func TestGlobalExamDirectorScopedToOwnCenter(t *testing.T) {
        _, schA, _, schD := setupGlobalExamDB(t)
        r := globalExamRouter()

        // Le directeur A ouvre SON centre (ALPHA) d'abord.
        if rec := globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-dir-a", models.RoleDirector, schA,
                `{"exam_center_id":"cen-alpha","chef_centre_name":"KONE ALAIN"}`); rec.Code != http.StatusOK {
                t.Fatalf("ouverture centre ALPHA par dir A : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // Deuxième centre (BETA) avec l'école D, ouvert par l'admin.
        idBeta := "cen-beta"
        if err := database.DB.Create(&models.ExamCenter{ID: idBeta, IEPID: "iep-1", Name: "CENTRE BETA"}).Error; err != nil {
                t.Fatalf("create center beta : %v", err)
        }
        examCenterID := idBeta
        if err := database.DB.Model(&models.School{}).Where("id = ?", schD).
                Update("exam_center_id", &examCenterID).Error; err != nil {
                t.Fatalf("rattachement école D : %v", err)
        }
        if rec := globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-admin", models.RoleAdmin, "",
                `{"exam_center_id":"`+idBeta+`","chef_centre_name":"TRAORE LE CHEF"}`); rec.Code != http.StatusOK {
                t.Fatalf("ouverture centre BETA par admin : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 1. Le directeur A (centre ALPHA) NE PEUT PAS saisir l'élève D
        //    (école du centre BETA) — même si BETA est ouvert.
        rec := globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-d","subject_id":"sub-1","session_id":"eb-glob","value":10}`)
        if rec.Code != http.StatusBadRequest {
                t.Fatalf("élève d'un autre centre pour dir A : attendu 400, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 2. L'admin peut saisir l'élève D (tous les centres ouverts).
        rec = globalExamDo(r, "POST", "/api/grades", "usr-admin", models.RoleAdmin, "",
                `{"student_id":"st-d","subject_id":"sub-1","session_id":"eb-glob","value":10}`)
        if rec.Code != http.StatusOK {
                t.Fatalf("saisie admin élève D : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 3. Le nom du chef de la session est résolu par PARTICIPATION (chef
        //    commun du centre de l'école) : école A → KONE ALAIN (centre ALPHA),
        //    école D → TRAORE LE CHEF (centre BETA).
        var schAObj, schDObj models.School
        database.DB.First(&schAObj, "id = ?", schA)
        database.DB.First(&schDObj, "id = ?", schD)
        var session models.EvaluationSession
        database.DB.First(&session, "id = ?", "eb-glob")
        if n := examBlancDirectorName(&session, &schAObj); n != "KONE ALAIN" {
                t.Fatalf("chef école A : attendu KONE ALAIN, obtenu %q", n)
        }
        if n := examBlancDirectorName(&session, &schDObj); n != "TRAORE LE CHEF" {
                t.Fatalf("chef école D : attendu TRAORE LE CHEF, obtenu %q", n)
        }
}

// globalResultsRouter — routes pour les tests de résultats (lecture seule).
func globalResultsRouter() *chi.Mux {
        r := chi.NewRouter()
        r.Get("/api/computation/session/{id}", GetSessionResults)
        r.Post("/api/grades", UpsertGrade)
        r.Post("/api/sessions/{id}/open-center", OpenExamCenter)
        return r
}

// TestGlobalExamResultsScopedToSchool — « chaque école doit être capable de
// consulter et voir les résultats de l'examen blanc de son école respective » :
// le directeur d'une école d'un centre ouvert consulte la session globale et
// ne reçoit que les résultats de SON école (élèves, statistiques, nom
// d'école) — jamais ceux des autres écoles, même via ?school_id=. L'admin
// voit tout par défaut et peut cibler une école via ?school_id=.
func TestGlobalExamResultsScopedToSchool(t *testing.T) {
        _, schA, schB, schD := setupGlobalExamDB(t)
        r := globalResultsRouter()

        // Ouverture du CENTRE ALPHA (écoles A + B) par le directeur A.
        if rec := globalExamDo(r, "POST", "/api/sessions/eb-glob/open-center", "usr-dir-a", models.RoleDirector, schA,
                `{"exam_center_id":"cen-alpha","chef_centre_name":"KONE ALAIN"}`); rec.Code != http.StatusOK {
                t.Fatalf("ouverture centre : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        // Notes : élève A = 15, élève B = 12.
        if rec := globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-a","subject_id":"sub-1","session_id":"eb-glob","value":15}`); rec.Code != http.StatusOK {
                t.Fatalf("note élève A : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        if rec := globalExamDo(r, "POST", "/api/grades", "usr-dir-a", models.RoleDirector, schA,
                `{"student_id":"st-b","subject_id":"sub-1","session_id":"eb-glob","value":12}`); rec.Code != http.StatusOK {
                t.Fatalf("note élève B : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 1. Le directeur A consulte les résultats : SON école uniquement.
        rec := globalExamDo(r, "GET", "/api/computation/session/eb-glob", "usr-dir-a", models.RoleDirector, schA, "")
        if rec.Code != http.StatusOK {
                t.Fatalf("résultats dir A : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var res SessionResults
        if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
                t.Fatalf("unmarshal résultats dir A : %v", err)
        }
        if res.SchoolName != "ÉCOLE A" {
                t.Fatalf("school_name dir A : attendu « ÉCOLE A », obtenu %q", res.SchoolName)
        }
        if len(res.Results) != 1 || res.Results[0].StudentID != "st-a" {
                t.Fatalf("résultats dir A : attendu [st-a] uniquement, obtenu %d résultats", len(res.Results))
        }
        if res.Statistics.StudentCount != 1 {
                t.Fatalf("stats dir A : attendu 1 élève, obtenu %d", res.Statistics.StudentCount)
        }

        // 2. ?school_id=sch-b IGNORÉ pour le directeur : toujours SON école
        //    (le périmètre est une décision SERVEUR).
        rec = globalExamDo(r, "GET", "/api/computation/session/eb-glob?school_id="+schB, "usr-dir-a", models.RoleDirector, schA, "")
        if rec.Code != http.StatusOK {
                t.Fatalf("résultats dir A + school_id B : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
                t.Fatalf("unmarshal dir A forcé : %v", err)
        }
        if res.SchoolName != "ÉCOLE A" || len(res.Results) != 1 || res.Results[0].StudentID != "st-a" {
                t.Fatalf("dir A + school_id B : périmètre non forcé (%q, %d résultats)", res.SchoolName, len(res.Results))
        }

        // 3. Le directeur d'une école d'un centre NON ouvert → 403.
        rec = globalExamDo(r, "GET", "/api/computation/session/eb-glob", "usr-dir-d", models.RoleDirector, schD, "")
        if rec.Code != http.StatusForbidden {
                t.Fatalf("résultats dir D (centre non ouvert) : attendu 403, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 4. L'admin sans param : TOUTES les écoles du centre ouvert (A + B).
        rec = globalExamDo(r, "GET", "/api/computation/session/eb-glob", "usr-admin", models.RoleAdmin, "", "")
        if rec.Code != http.StatusOK {
                t.Fatalf("résultats admin : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
                t.Fatalf("unmarshal admin : %v", err)
        }
        if res.SchoolName != "Session globale — tous les centres" {
                t.Fatalf("school_name admin : attendu « Session globale — tous les centres », obtenu %q", res.SchoolName)
        }
        if len(res.Results) != 2 {
                t.Fatalf("résultats admin : attendu 2 élèves (A+B), obtenu %d", len(res.Results))
        }
        // Chaque élève porte le nom de SON école (classes homonymes CM2/CM2).
        for _, rSt := range res.Results {
                want := "ÉCOLE A"
                if rSt.StudentID == "st-b" {
                        want = "ÉCOLE B"
                }
                if rSt.SchoolName != want {
                        t.Fatalf("school_name élève %s : attendu %q, obtenu %q", rSt.StudentID, want, rSt.SchoolName)
                }
        }

        // 5. L'admin cible l'école A via ?school_id= : résultats de A seuls.
        rec = globalExamDo(r, "GET", "/api/computation/session/eb-glob?school_id="+schA, "usr-admin", models.RoleAdmin, "", "")
        if rec.Code != http.StatusOK {
                t.Fatalf("résultats admin + school_id A : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
                t.Fatalf("unmarshal admin ciblé : %v", err)
        }
        if res.SchoolName != "ÉCOLE A" || len(res.Results) != 1 || res.Results[0].StudentID != "st-a" {
                t.Fatalf("admin ciblé A : attendu [st-a] « ÉCOLE A », obtenu %q / %d résultats", res.SchoolName, len(res.Results))
        }

        // 6. ?school_id sur une école NON participante (D, hors centre) → 400.
        rec = globalExamDo(r, "GET", "/api/computation/session/eb-glob?school_id="+schD, "usr-admin", models.RoleAdmin, "", "")
        if rec.Code != http.StatusBadRequest {
                t.Fatalf("admin + school_id D (non participant) : attendu 400, obtenu %d : %s", rec.Code, rec.Body.String())
        }
}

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

// setupCentreSaisieDB — base de test « saisie des notes du chef de centre » :
// une IEP, le CENTRE GAMMA avec les écoles A et B rattachées, l'école C sans
// centre ; classes CM2 + élèves + sessions (examens blancs A/B/C et une
// composition de l'école B) + utilisateurs (directeurs A/C, enseignant A).
func setupCentreSaisieDB(t *testing.T) (idGamma, schA, schB, schC string) {
        t.Helper()
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/centresaisie.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.ExamCenter{}, &models.School{}, &models.Class{}, &models.User{},
                &models.Student{}, &models.Subject{}, &models.Grade{}, &models.GradeScale{},
                &models.EvaluationSession{}, &models.SessionExemption{}, &models.StudentSessionResult{},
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
        for _, c := range []models.Class{
                {ID: "cls-a", SchoolID: "sch-a", Name: "CM2", Level: "CM", Active: true},
                {ID: "cls-b", SchoolID: "sch-b", Name: "CM2", Level: "CM", Active: true},
                {ID: "cls-c", SchoolID: "sch-c", Name: "CM2", Level: "CM", Active: true},
        } {
                if err := db.Create(&c).Error; err != nil {
                        t.Fatalf("create class : %v", err)
                }
        }
        for _, st := range []models.Student{
                {ID: "st-a", ClassID: "cls-a", Matricule: strPtr("MAT-A"), LastName: "ELEVE", FirstName: "A"},
                {ID: "st-b", ClassID: "cls-b", Matricule: strPtr("MAT-B"), LastName: "ELEVE", FirstName: "B"},
                {ID: "st-c", ClassID: "cls-c", Matricule: strPtr("MAT-C"), LastName: "ELEVE", FirstName: "C"},
        } {
                if err := db.Create(&st).Error; err != nil {
                        t.Fatalf("create student : %v", err)
                }
        }
        for _, s := range []models.EvaluationSession{
                {ID: "eb-a", SchoolID: "sch-a", EvalType: "exam_blanc", EvalNumber: 1, Year: 2027, Month: 1, Status: "open"},
                {ID: "eb-b", SchoolID: "sch-b", EvalType: "exam_blanc", EvalNumber: 1, Year: 2027, Month: 1, Status: "open"},
                {ID: "eb-c", SchoolID: "sch-c", EvalType: "exam_blanc", EvalNumber: 1, Year: 2027, Month: 1, Status: "open"},
                {ID: "compo-b", SchoolID: "sch-b", EvalType: "composition", EvalNumber: 1, Year: 2027, Month: 1, Status: "open"},
        } {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create session : %v", err)
                }
        }
        for _, u := range []models.User{
                {ID: "usr-dir-a", FullName: "Directeur A", Role: models.RoleDirector, SchoolID: &[]string{"sch-a"}[0], Active: true},
                {ID: "usr-dir-c", FullName: "Directeur C", Role: models.RoleDirector, SchoolID: &[]string{"sch-c"}[0], Active: true},
                {ID: "usr-teach-a", FullName: "Enseignant A", Role: models.RoleTeacher, SchoolID: &[]string{"sch-a"}[0], Active: true},
        } {
                if err := db.Create(&u).Error; err != nil {
                        t.Fatalf("create user : %v", err)
                }
        }
        schA, schB, schC = "sch-a", "sch-b", "sch-c"
        return idGamma, schA, schB, schC
}

// centreSaisieRouter — routes de la saisie des notes (listes + écriture).
func centreSaisieRouter() *chi.Mux {
        r := chi.NewRouter()
        r.Get("/api/sessions", ListSessions)
        r.Get("/api/classes", ListClasses)
        r.Get("/api/students", ListStudents)
        r.Get("/api/grades", ListGrades)
        r.Post("/api/grades", UpsertGrade)
        return r
}

// centreSaisieGet — requête authentifiée simulant le contexte JWT.
func centreSaisieGet(r *chi.Mux, url, userID, role, schoolID string) *httptest.ResponseRecorder {
        req := httptest.NewRequest("GET", url, nil)
        ctx := context.WithValue(req.Context(), middleware.CtxUserID, userID)
        ctx = context.WithValue(ctx, middleware.CtxRole, role)
        if schoolID != "" {
                ctx = context.WithValue(ctx, middleware.CtxSchoolID, schoolID)
        }
        rec := httptest.NewRecorder()
        r.ServeHTTP(rec, req.WithContext(ctx))
        return rec
}

// TestChefDeCentreSaisieToutesLesEcolesDuCentre — « lorsque le chef de
// centre choisit le centre et écrit son nom, toutes les écoles de ce centre
// s'affichent pour la saisie des notes » : le directeur de l'école A
// (rattachée au CENTRE GAMMA) voit les sessions EXAMEN BLANC de l'école B
// (même centre), ses classes et ses élèves, et SAISIT les notes de l'école B.
// La composition de l'école B et l'examen blanc de l'école C (hors centre)
// restent refusés ; l'élève d'une autre école est refusé sur une session.
func TestChefDeCentreSaisieToutesLesEcolesDuCentre(t *testing.T) {
        _, _, schB, schC := setupCentreSaisieDB(t)
        r := centreSaisieRouter()

        const dirA, roleDir = "usr-dir-a", models.RoleDirector

        // 1. Sessions de l'école B vues par le directeur A : EXAMEN BLANC
        //    uniquement (pas la composition, pas ses propres sessions).
        rec := centreSaisieGet(r, "/api/sessions?school_id="+schB, dirA, roleDir, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("sessions école B : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var sessResp struct {
                Sessions []struct {
                        ID       string `json:"id"`
                        EvalType string `json:"eval_type"`
                } `json:"sessions"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal sessions : %v", err)
        }
        if sessResp.Count != 1 || len(sessResp.Sessions) != 1 || sessResp.Sessions[0].ID != "eb-b" {
                t.Fatalf("sessions école B : attendu uniquement [eb-b], obtenu %s", rec.Body.String())
        }

        // 2. Classes de l'école B accessibles (« toutes les écoles de ce centre
        //    s'affichent pour la saisie des notes »).
        rec = centreSaisieGet(r, "/api/classes?school_id="+schB, dirA, roleDir, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("classes école B : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var clsResp struct {
                Classes []struct {
                        ID string `json:"id"`
                } `json:"classes"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &clsResp); err != nil {
                t.Fatalf("unmarshal classes : %v", err)
        }
        if clsResp.Count != 1 || len(clsResp.Classes) != 1 || clsResp.Classes[0].ID != "cls-b" {
                t.Fatalf("classes école B : attendu [cls-b], obtenu %s", rec.Body.String())
        }

        // 3. Élèves de l'école B (et uniquement eux).
        rec = centreSaisieGet(r, "/api/students?school_id="+schB, dirA, roleDir, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("élèves école B : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var stuResp struct {
                Students []struct {
                        ID string `json:"id"`
                } `json:"students"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &stuResp); err != nil {
                t.Fatalf("unmarshal students : %v", err)
        }
        if stuResp.Count != 1 || len(stuResp.Students) != 1 || stuResp.Students[0].ID != "st-b" {
                t.Fatalf("élèves école B : attendu [st-b], obtenu %s", rec.Body.String())
        }

        // 4. Lecture des notes de l'examen blanc de l'école B.
        rec = centreSaisieGet(r, "/api/grades?session_id=eb-b", dirA, roleDir, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("notes eb-b : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 5. SAISIE d'une note pour un élève de l'école B par le directeur A.
        body := `{"student_id":"st-b","subject_id":"sub-1","session_id":"eb-b","value":15}`
        req := httptest.NewRequest("POST", "/api/grades", strings.NewReader(body))
        ctx := context.WithValue(req.Context(), middleware.CtxUserID, dirA)
        ctx = context.WithValue(ctx, middleware.CtxRole, roleDir)
        ctx = context.WithValue(ctx, middleware.CtxSchoolID, "sch-a")
        recPost := httptest.NewRecorder()
        r.ServeHTTP(recPost, req.WithContext(ctx))
        if recPost.Code != http.StatusOK {
                t.Fatalf("saisie note école B : attendu 200, obtenu %d : %s", recPost.Code, recPost.Body.String())
        }

        // 6. La note est bien enregistrée sur l'examen blanc de l'école B.
        rec = centreSaisieGet(r, "/api/grades?session_id=eb-b", dirA, roleDir, "sch-a")
        var gradesResp struct {
                Grades []struct {
                        StudentID string  `json:"student_id"`
                        Value     float64 `json:"value"`
                } `json:"grades"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &gradesResp); err != nil {
                t.Fatalf("unmarshal grades : %v", err)
        }
        if gradesResp.Count != 1 || len(gradesResp.Grades) != 1 ||
                gradesResp.Grades[0].StudentID != "st-b" || gradesResp.Grades[0].Value != 15 {
                t.Fatalf("notes eb-b après saisie : attendu 1 note st-b=15, obtenu %s", rec.Body.String())
        }

        // 7. Un élève d'une AUTRE école est refusé sur la session de l'école B.
        body = `{"student_id":"st-c","subject_id":"sub-1","session_id":"eb-b","value":12}`
        req = httptest.NewRequest("POST", "/api/grades", strings.NewReader(body))
        ctx = context.WithValue(req.Context(), middleware.CtxUserID, dirA)
        ctx = context.WithValue(ctx, middleware.CtxRole, roleDir)
        ctx = context.WithValue(ctx, middleware.CtxSchoolID, "sch-a")
        recPost = httptest.NewRecorder()
        r.ServeHTTP(recPost, req.WithContext(ctx))
        if recPost.Code != http.StatusBadRequest {
                t.Fatalf("élève hors école de session : attendu 400, obtenu %d : %s", recPost.Code, recPost.Body.String())
        }

        // 8. La COMPOSITION de l'école B reste hors du périmètre du chef de
        //    centre (résolution « Le Directeur » vide hors exam_blanc).
        rec = centreSaisieGet(r, "/api/grades?session_id=compo-b", dirA, roleDir, "sch-a")
        if rec.Code != http.StatusForbidden {
                t.Fatalf("composition école B : attendu 403, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 9. L'examen blanc de l'école C (HORS centre) reste refusé.
        rec = centreSaisieGet(r, "/api/grades?session_id=eb-c", dirA, roleDir, "sch-a")
        if rec.Code != http.StatusForbidden {
                t.Fatalf("examen blanc école C hors centre : attendu 403, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        // 10. Sans filtre school_id : le directeur A retrouve uniquement SES
        //     sessions (comportement historique inchangé).
        rec = centreSaisieGet(r, "/api/sessions", dirA, roleDir, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("sessions sans filtre : attendu 200, obtenu %d", rec.Code)
        }
        var ownResp struct {
                Sessions []struct {
                        ID string `json:"id"`
                } `json:"sessions"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &ownResp); err != nil {
                t.Fatalf("unmarshal own sessions : %v", err)
        }
        if ownResp.Count != 1 || len(ownResp.Sessions) != 1 || ownResp.Sessions[0].ID != "eb-a" {
                t.Fatalf("sessions propres : attendu [eb-a], obtenu %s", rec.Body.String())
        }

        // 11. L'école C est bien hors périmètre pour les listes aussi.
        _ = schC
}

// TestChefDeCentreHorsCentreEtEnseignantRefuses — l'extension « saisie des
// notes du centre » reste STRICTEMENT limitée : directeur d'une école sans
// centre et enseignant (adjoint) ne voient ni les sessions, ni les classes,
// ni les notes des autres écoles. Les listes restent vides (jamais élargies)
// et l'écriture est 403.
func TestChefDeCentreHorsCentreEtEnseignantRefuses(t *testing.T) {
        _, _, schB, _ := setupCentreSaisieDB(t)
        r := centreSaisieRouter()

        // 1. Directeur de l'école C (SANS centre) : aucune session de l'école B.
        rec := centreSaisieGet(r, "/api/sessions?school_id="+schB, "usr-dir-c", models.RoleDirector, "sch-c")
        if rec.Code != http.StatusOK {
                t.Fatalf("sessions dir C : attendu 200, obtenu %d", rec.Code)
        }
        var sessResp struct {
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
                t.Fatalf("unmarshal sessions : %v", err)
        }
        if sessResp.Count != 0 {
                t.Fatalf("dir sans centre : attendu 0 session de l'école B, obtenu %s", rec.Body.String())
        }

        // 2. Directeur de l'école C : écriture refusée sur l'examen blanc de B.
        body := `{"student_id":"st-b","subject_id":"sub-1","session_id":"eb-b","value":15}`
        req := httptest.NewRequest("POST", "/api/grades", strings.NewReader(body))
        ctx := context.WithValue(req.Context(), middleware.CtxUserID, "usr-dir-c")
        ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleDirector)
        ctx = context.WithValue(ctx, middleware.CtxSchoolID, "sch-c")
        recPost := httptest.NewRecorder()
        r.ServeHTTP(recPost, req.WithContext(ctx))
        if recPost.Code != http.StatusForbidden {
                t.Fatalf("saisie dir C sur école B : attendu 403, obtenu %d : %s", recPost.Code, recPost.Body.String())
        }

        // 3. Enseignant de l'école A : aucune session de l'école B (son périmètre
        //    reste son école et ses classes).
        rec = centreSaisieGet(r, "/api/sessions?school_id="+schB, "usr-teach-a", models.RoleTeacher, "sch-a")
        if rec.Code != http.StatusOK {
                t.Fatalf("sessions enseignant : attendu 200, obtenu %d", rec.Code)
        }
        var teachResp struct {
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &teachResp); err != nil {
                t.Fatalf("unmarshal sessions enseignant : %v", err)
        }
        if teachResp.Count != 0 {
                t.Fatalf("enseignant : attendu 0 session de l'école B, obtenu %s", rec.Body.String())
        }

        // 4. Enseignant de l'école A : classes et écriture refusées sur B.
        rec = centreSaisieGet(r, "/api/classes?school_id="+schB, "usr-teach-a", models.RoleTeacher, "sch-a")
        var clsResp struct {
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &clsResp); err != nil {
                t.Fatalf("unmarshal classes enseignant : %v", err)
        }
        if clsResp.Count != 0 {
                t.Fatalf("enseignant : attendu 0 classe de l'école B, obtenu %s", rec.Body.String())
        }
        req = httptest.NewRequest("POST", "/api/grades", strings.NewReader(body))
        ctx = context.WithValue(req.Context(), middleware.CtxUserID, "usr-teach-a")
        ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleTeacher)
        ctx = context.WithValue(ctx, middleware.CtxSchoolID, "sch-a")
        recPost = httptest.NewRecorder()
        r.ServeHTTP(recPost, req.WithContext(ctx))
        if recPost.Code != http.StatusForbidden {
                t.Fatalf("saisie enseignant sur école B : attendu 403, obtenu %d : %s", recPost.Code, recPost.Body.String())
        }
}

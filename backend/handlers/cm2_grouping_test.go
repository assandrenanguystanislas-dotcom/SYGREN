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

// TestCm2FileGroupedByCenter — non-régression du regroupement du fichier
// CM2 PAR CENTRE DE COMPOSITION (demande : « mettre le fichier CM2 par
// centre de composition en se référant au module école »).
//
// Avant : groupement SECTEUR → école (LEFT JOIN sectors).
// Après : groupement CENTRE DE COMPOSITION → école (LEFT JOIN exam_centers
// sur sc.exam_center_id — le rattachement géré dans le MODULE ÉCOLES).
//
// Assertions :
//  1. les groupes sont les CENTRES (centre_id/centre_name) — aucun champ
//     secteur_* dans la réponse ;
//  2. l'ordre suit la position du centre (BETA pos 1 avant ALPHA pos 2),
//     les écoles SANS centre forment le groupe « HORS CENTRE » en dernier ;
//  3. les écoles sont rattachées à LEUR centre : A et C(Sans centre) bien
//     séparées (une école sans centre n'appartient PAS au dernier centre
//     créé — piège du NULL SQL), élèves dans chaque école ;
//  4. les notes du module Évaluations restent attachées aux bons élèves
//     (Total = Σ dès 1 note ; C1 reste NULL tant que les 4 notes ne sont
//     pas présentes).
func TestCm2FileGroupedByCenter(t *testing.T) {
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/cm2centre.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.ExamCenter{}, &models.School{}, &models.Class{}, &models.Student{},
                &models.Subject{}, &models.EvaluationSession{}, &models.Grade{}, &models.GradeScale{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        // Deux centres : BETA en position 1 (premier attendu), ALPHA en 2.
        cBeta := models.ExamCenter{ID: "cen-beta", IEPID: "iep-1", Name: "CENTRE BETA", Position: 1}
        cAlpha := models.ExamCenter{ID: "cen-alpha", IEPID: "iep-1", Name: "CENTRE ALPHA", Position: 2}
        for _, c := range []models.ExamCenter{cBeta, cAlpha} {
                if err := db.Create(&c).Error; err != nil {
                        t.Fatalf("create center : %v", err)
                }
        }

        // Écoles : A et C au centre BETA, B au centre ALPHA, S sans centre.
        idBeta := cBeta.ID
        idAlpha := cAlpha.ID
        schA := models.School{ID: "sch-a", IEPID: "iep-1", Code: "E001", Name: "École A", ExamCenterID: &idBeta}
        schB := models.School{ID: "sch-b", IEPID: "iep-1", Code: "E002", Name: "École B", ExamCenterID: &idAlpha}
        schS := models.School{ID: "sch-s", IEPID: "iep-1", Code: "E003", Name: "École Sans Centre"}
        for _, s := range []models.School{schA, schB, schS} {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create school : %v", err)
                }
        }

        mk := func(id, school, first, last string) models.Student {
                return models.Student{ID: id, ClassID: id + "-cls", FirstName: first, LastName: last, Gender: "M"}
        }
        students := []models.Student{
                mk("stu-a1", schA.ID, "Ali", "Kone"),
                mk("stu-a2", schA.ID, "Bintou", "Traore"),
                mk("stu-b1", schB.ID, "Chaka", "Diallo"),
                mk("stu-s1", schS.ID, "Dje", "Kouassi"),
        }
        classes := []models.Class{
                {ID: "stu-a1-cls", SchoolID: schA.ID, Name: "CM2", Level: "CM", Active: true},
                {ID: "stu-a2-cls", SchoolID: schA.ID, Name: "CM2", Level: "CM", Active: true},
                {ID: "stu-b1-cls", SchoolID: schB.ID, Name: "CM2", Level: "CM", Active: true},
                {ID: "stu-s1-cls", SchoolID: schS.ID, Name: "CM2", Level: "CM", Active: true},
        }
        for i := range classes {
                if err := db.Create(&classes[i]).Error; err != nil {
                        t.Fatalf("create class : %v", err)
                }
        }
        for _, s := range students {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create student : %v", err)
                }
        }

        subj := models.Subject{ID: "sub-math", Name: "Mathématiques", Coefficient: 2, Levels: "CP,CE,CM"}
        if err := db.Create(&subj).Error; err != nil {
                t.Fatalf("create subject : %v", err)
        }
        sess := models.EvaluationSession{ID: "ses-1", SchoolID: schA.ID, Month: 11, Year: 2026, Status: "closed", EvalType: "composition", EvalNumber: 1}
        if err := db.Create(&sess).Error; err != nil {
                t.Fatalf("create session : %v", err)
        }
        grades := []models.Grade{
                {ID: "gr-a1", StudentID: "stu-a1", SubjectID: subj.ID, SessionID: sess.ID, Value: 40, IsDraft: false},
                {ID: "gr-a2", StudentID: "stu-a2", SubjectID: subj.ID, SessionID: sess.ID, Value: 34, IsDraft: false},
        }
        for _, g := range grades {
                if err := db.Create(&g).Error; err != nil {
                        t.Fatalf("create grade : %v", err)
                }
        }

        // Appel du handler via le routeur chi (params d'URL année/N°) avec un
        // contexte admin — lecture seule, aucune écriture.
        r := chi.NewRouter()
        r.Get("/api/cm2/files/{year}/{number}", GetCm2File)
        req := httptest.NewRequest("GET", "/api/cm2/files/2026/1", nil)
        ctx := req.Context()
        ctx = context.WithValue(ctx, middleware.CtxUserID, "usr-admin")
        ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleAdmin)
        req = req.WithContext(ctx)
        rec := httptest.NewRecorder()
        r.ServeHTTP(rec, req)

        if rec.Code != http.StatusOK {
                t.Fatalf("status attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }

        var resp struct {
                Round  map[string]interface{} `json:"round"`
                Groups []struct {
                        CentreID   *string `json:"centre_id"`
                        CentreName string  `json:"centre_name"`
                        Schools    []struct {
                                SchoolID   string `json:"school_id"`
                                SchoolName string `json:"school_name"`
                                SchoolCode string `json:"school_code"`
                                Students   []struct {
                                        StudentID string   `json:"student_id"`
                                        SchoolID  string   `json:"school_id"`
                                        Math      *float64 `json:"note_math"`
                                        Total     *float64 `json:"total"`
                                        C1        *float64 `json:"c1"`
                                } `json:"students"`
                        } `json:"schools"`
                } `json:"groups"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
                t.Fatalf("unmarshal : %v", err)
        }

        // 1. Les groupes sont les CENTRES — aucun champ secteur_* dans la réponse.
        if strings.Contains(rec.Body.String(), "secteur") {
                t.Fatalf("la réponse contient encore des champs secteur_* : %s", rec.Body.String()[:200])
        }
        if len(resp.Groups) != 3 {
                t.Fatalf("attendu 3 groupes (BETA, ALPHA, HORS CENTRE), obtenu %d", len(resp.Groups))
        }

        // 2. Ordre par position du centre, HORS CENTRE en dernier.
        expectOrder := []string{"CENTRE BETA", "CENTRE ALPHA", "HORS CENTRE"}
        for i, want := range expectOrder {
                if resp.Groups[i].CentreName != want {
                        t.Fatalf("groupe %d : attendu %q, obtenu %q", i, want, resp.Groups[i].CentreName)
                }
        }
        if resp.Groups[0].CentreID == nil || *resp.Groups[0].CentreID != "cen-beta" {
                t.Fatalf("groupe 0 : centre_id attendu cen-beta, obtenu %v", resp.Groups[0].CentreID)
        }
        if resp.Groups[2].CentreID != nil {
                t.Fatalf("groupe HORS CENTRE : centre_id attendu NULL, obtenu %v", *resp.Groups[2].CentreID)
        }

        // 3. Écoles rattachées à LEUR centre : BETA = A seul, ALPHA = B seul,
        //    HORS CENTRE = l'école sans centre (groupement NULL distinct).
        gBeta := resp.Groups[0]
        if len(gBeta.Schools) != 1 || gBeta.Schools[0].SchoolID != "sch-a" {
                t.Fatalf("CENTRE BETA : école attendue [sch-a], obtenu %+v", gBeta.Schools)
        }
        if len(gBeta.Schools[0].Students) != 2 {
                t.Fatalf("École A : attendus 2 élèves, obtenu %d", len(gBeta.Schools[0].Students))
        }
        gAlpha := resp.Groups[1]
        if len(gAlpha.Schools) != 1 || gAlpha.Schools[0].SchoolID != "sch-b" || len(gAlpha.Schools[0].Students) != 1 {
                t.Fatalf("CENTRE ALPHA : attendu sch-b avec 1 élève, obtenu %+v", gAlpha.Schools)
        }
        gHors := resp.Groups[2]
        if len(gHors.Schools) != 1 || gHors.Schools[0].SchoolID != "sch-s" || len(gHors.Schools[0].Students) != 1 {
                t.Fatalf("HORS CENTRE : attendu sch-s avec 1 élève, obtenu %+v", gHors.Schools)
        }

        // 4. Notes du module Évaluations attachées, Total calculé ; C1 NULL
        //    tant que les 4 notes ne sont pas présentes (ici 1 seule matière).
        st := gBeta.Schools[0].Students[0]
        if st.StudentID != "stu-a1" && st.StudentID != "stu-a2" {
                t.Fatalf("premier élève de l'École A inattendu : %s", st.StudentID)
        }
        if st.Math == nil || st.Total == nil {
                t.Fatalf("note math et Total attendus pour %s, obtenu %+v", st.StudentID, st)
        }
        if *st.Total != *st.Math {
                t.Fatalf("Total attendu = note unique (%v), obtenu %v", *st.Math, *st.Total)
        }
        if st.C1 != nil {
                t.Fatalf("C1 attendu NULL (1 note sur 4), obtenu %v", *st.C1)
        }

        // Élève du centre ALPHA sans note : Total et C1 NULL, math NULL.
        stB := gAlpha.Schools[0].Students[0]
        if stB.StudentID != "stu-b1" || stB.Math != nil || stB.Total != nil || stB.C1 != nil {
                t.Fatalf("stu-b1 attendu sans notes, obtenu %+v", stB)
        }

        // Compteur global = tous les élèves du périmètre.
        if resp.Count != 4 {
                t.Fatalf("count attendu 4, obtenu %d", resp.Count)
        }
}

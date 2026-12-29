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

// TestCm2ExamBlancRoundsAndChefCentreScope — deux comportements de la
// demande « dans le module evaluation, saisie des notes preciser composition
// ou examens blancs ... toutes les notes saisies se retrouvent aussi dans
// "les fichiers CM2" ... le chef de centre voit uniquement son centre » :
//
//  1. LES EXAMENS BLANCS ALIMENTENT LES FICHIERS CM2 : les rounds du fichier
//     contiennent les COMPOSITIONS et les EXAMENS BLANCS (types DISTINCTS —
//     le N°1 composition et le N°1 examen blanc d'une même année restent
//     deux fichiers séparés, jamais de mélange de notes via cm2GradeNewer) ;
//  2. LE CHEF DE CENTRE NE VOIT QUE SON CENTRE : un utilisateur désigné chef
//     de centre (users.exam_center_id) ne reçoit que les écoles de SON centre,
//     quel que soit son rôle (priorité sur le périmètre du rôle).
func TestCm2ExamBlancRoundsAndChefCentreScope(t *testing.T) {
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/cm2blanc.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.ExamCenter{}, &models.School{}, &models.Class{}, &models.Student{},
                &models.Subject{}, &models.EvaluationSession{}, &models.Grade{}, &models.GradeScale{},
                &models.User{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        // Deux centres : BETA (position 1) et ALPHA (position 2).
        idBeta := "cen-beta"
        idAlpha := "cen-alpha"
        for _, c := range []models.ExamCenter{
                {ID: idBeta, IEPID: "iep-1", Name: "CENTRE BETA", Position: 1},
                {ID: idAlpha, IEPID: "iep-1", Name: "CENTRE ALPHA", Position: 2},
        } {
                if err := db.Create(&c).Error; err != nil {
                        t.Fatalf("create center : %v", err)
                }
        }

        // Écoles : A au centre BETA, B au centre ALPHA.
        schA := models.School{ID: "sch-a", IEPID: "iep-1", Code: "E001", Name: "École A", ExamCenterID: &idBeta}
        schB := models.School{ID: "sch-b", IEPID: "iep-1", Code: "E002", Name: "École B", ExamCenterID: &idAlpha}
        for _, s := range []models.School{schA, schB} {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create school : %v", err)
                }
        }

        mk := func(id, school, first, last string) models.Student {
                return models.Student{ID: id, ClassID: id + "-cls", FirstName: first, LastName: last, Gender: "M"}
        }
        students := []models.Student{
                mk("stu-a1", schA.ID, "Ali", "Kone"),
                mk("stu-b1", schB.ID, "Chaka", "Diallo"),
        }
        classes := []models.Class{
                {ID: "stu-a1-cls", SchoolID: schA.ID, Name: "CM2", Level: "CM", Active: true},
                {ID: "stu-b1-cls", SchoolID: schB.ID, Name: "CM2", Level: "CM", Active: true},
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

        // COMPOSITION N°1 2026 (École A) et EXAMEN BLANC N°1 2026 (École B) :
        // même année, même numéro, types différents.
        sessComp := models.EvaluationSession{ID: "ses-comp", SchoolID: schA.ID, Month: 11, Year: 2026, Status: "closed", EvalType: "composition", EvalNumber: 1}
        sessBlanc := models.EvaluationSession{ID: "ses-blanc", SchoolID: schB.ID, Month: 12, Year: 2026, Status: "open", EvalType: "exam_blanc", EvalNumber: 1,
                ChefCentreName: "OUATTARA Amadou", ExamCenterID: &idBeta}
        for _, s := range []models.EvaluationSession{sessComp, sessBlanc} {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create session : %v", err)
                }
        }
        for _, g := range []models.Grade{
                {ID: "gr-comp-a1", StudentID: "stu-a1", SubjectID: subj.ID, SessionID: sessComp.ID, Value: 40, IsDraft: false},
                {ID: "gr-blanc-b1", StudentID: "stu-b1", SubjectID: subj.ID, SessionID: sessBlanc.ID, Value: 35, IsDraft: false},
        } {
                if err := db.Create(&g).Error; err != nil {
                        t.Fatalf("create grade : %v", err)
                }
        }

        // Chef de centre : directeur de l'École A désigné chef de centre du
        // CENTRE BETA (users.exam_center_id = cen-beta).
        chef := models.User{ID: "usr-chef", FullName: "Chef BETA", Role: models.RoleDirector, SchoolID: &schA.ID, ExamCenterID: &idBeta, Active: true}
        if err := db.Create(&chef).Error; err != nil {
                t.Fatalf("create chef user : %v", err)
        }

        r := chi.NewRouter()
        r.Get("/api/cm2/rounds", ListCm2Rounds)
        r.Get("/api/cm2/files/{year}/{number}", GetCm2File)

        callFile := func(evalType string) (int, []byte) {
                url := "/api/cm2/files/2026/1"
                if evalType == "exam_blanc" {
                        url += "?eval_type=exam_blanc"
                }
                req := httptest.NewRequest("GET", url, nil)
                ctx := context.WithValue(req.Context(), middleware.CtxUserID, "usr-admin")
                ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleAdmin)
                rec := httptest.NewRecorder()
                r.ServeHTTP(rec, req.WithContext(ctx))
                return rec.Code, rec.Body.Bytes()
        }

        // === 1. Les rounds listent les DEUX types, distincts ===
        req := httptest.NewRequest("GET", "/api/cm2/rounds", nil)
        ctx := context.WithValue(req.Context(), middleware.CtxUserID, "usr-admin")
        ctx = context.WithValue(ctx, middleware.CtxRole, models.RoleAdmin)
        rec := httptest.NewRecorder()
        r.ServeHTTP(rec, req.WithContext(ctx))
        if rec.Code != http.StatusOK {
                t.Fatalf("rounds status attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var roundsResp struct {
                Rounds []struct {
                        Year     int    `json:"year"`
                        Number   int    `json:"number"`
                        EvalType string `json:"eval_type"`
                        Notated  int64  `json:"notated"`
                } `json:"rounds"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &roundsResp); err != nil {
                t.Fatalf("unmarshal rounds : %v", err)
        }
        if roundsResp.Count != 2 {
                t.Fatalf("attendu 2 rounds (composition N°1 + examen blanc N°1), obtenu %d : %s", roundsResp.Count, rec.Body.String())
        }
        seenTypes := map[string]bool{}
        for _, rd := range roundsResp.Rounds {
                seenTypes[rd.EvalType] = true
        }
        if !seenTypes["composition"] || !seenTypes["exam_blanc"] {
                t.Fatalf("rounds sans les deux types : %s", rec.Body.String())
        }
        for _, rd := range roundsResp.Rounds {
                if rd.EvalType == "exam_blanc" && rd.Notated != 1 {
                        t.Fatalf("examen blanc : notated attendu 1, obtenu %d", rd.Notated)
                }
        }

        // === 2. Chaque fichier porte SES notes (jamais de mélange) ===
        codeComp, bodyComp := callFile("composition")
        if codeComp != http.StatusOK {
                t.Fatalf("fichier composition : status %d : %s", codeComp, string(bodyComp))
        }
        if want := `"eval_type":"composition"`; !strings.Contains(string(bodyComp), want) {
                t.Fatalf("round composition sans eval_type : %s", bodyComp[:minInt(300, len(bodyComp))])
        }
        if strings.Contains(string(bodyComp), `"note_math":35`) {
                t.Fatalf("le fichier COMPOSITION contient la note de l'EXAMEN BLANC (mélange interdit)")
        }
        if !strings.Contains(string(bodyComp), `"note_math":40`) {
                t.Fatalf("le fichier COMPOSITION a perdu la note de composition")
        }

        codeBlanc, bodyBlanc := callFile("exam_blanc")
        if codeBlanc != http.StatusOK {
                t.Fatalf("fichier examen blanc : status %d : %s", codeBlanc, string(bodyBlanc))
        }
        if !strings.Contains(string(bodyBlanc), `"eval_type":"exam_blanc"`) {
                t.Fatalf("round examen blanc sans eval_type : %s", bodyBlanc[:minInt(300, len(bodyBlanc))])
        }
        if strings.Contains(string(bodyBlanc), `"note_math":40`) {
                t.Fatalf("le fichier EXAMEN BLANC contient la note de la COMPOSITION (mélange interdit)")
        }
        if !strings.Contains(string(bodyBlanc), `"note_math":35`) {
                t.Fatalf("le fichier EXAMEN BLANC a perdu la note d'examen blanc")
        }

        // === 2bis. Sans le paramètre → composition (rétrocompatibilité) ===
        codeLegacy, bodyLegacy := callFile("")
        if codeLegacy != http.StatusOK || strings.Contains(string(bodyLegacy), `"note_math":35`) {
                t.Fatalf("défaut eval_type : attendu composition (200, note 40 seulement) — status %d", codeLegacy)
        }

        // === 3. Le chef de centre ne voit QUE SON CENTRE ===
        reqChef := httptest.NewRequest("GET", "/api/cm2/files/2026/1?eval_type=exam_blanc", nil)
        ctxChef := context.WithValue(reqChef.Context(), middleware.CtxUserID, "usr-chef")
        ctxChef = context.WithValue(ctxChef, middleware.CtxRole, models.RoleDirector)
        ctxChef = context.WithValue(ctxChef, middleware.CtxSchoolID, schA.ID)
        recChef := httptest.NewRecorder()
        r.ServeHTTP(recChef, reqChef.WithContext(ctxChef))
        if recChef.Code != http.StatusOK {
                t.Fatalf("chef de centre status attendu 200, obtenu %d : %s", recChef.Code, recChef.Body.String())
        }
        var chefResp struct {
                Groups []struct {
                        CentreID   *string `json:"centre_id"`
                        CentreName string  `json:"centre_name"`
                        Schools    []struct {
                                SchoolID string `json:"school_id"`
                        } `json:"schools"`
                } `json:"groups"`
                Count int `json:"count"`
        }
        if err := json.Unmarshal(recChef.Body.Bytes(), &chefResp); err != nil {
                t.Fatalf("unmarshal chef : %v", err)
        }
        if len(chefResp.Groups) != 1 || chefResp.Groups[0].CentreName != "CENTRE BETA" {
                t.Fatalf("chef de centre : attendu 1 groupe CENTRE BETA, obtenu %s", recChef.Body.String())
        }
        for _, g := range chefResp.Groups {
                for _, s := range g.Schools {
                        if s.SchoolID != schA.ID {
                                t.Fatalf("chef de centre : école hors centre visible (%s)", s.SchoolID)
                        }
                }
        }
        // L'élève du centre BETA (via sa session exam blanc de l'École B du centre
        // ALPHA) ne doit PAS apparaître : seule l'École A du centre BETA est
        // visible — le fichier du chef de centre est vide de notes mais contient
        // SES écoles (A). La note 35 appartient à B (centre ALPHA) → absente.
        if strings.Contains(string(recChef.Body.Bytes()), "stu-b1") {
                t.Fatalf("chef de centre : l'élève du centre ALPHA est visible (fuite)")
        }
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

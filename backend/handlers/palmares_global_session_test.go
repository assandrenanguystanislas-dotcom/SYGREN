// === Palmarès × SESSION GLOBALE (Examen Blanc réseau) — périmètre école ===
//
// « chaque ecole doit etre capable de consulter et voir les resultats de
// l'examen blanc de son ecole respective » — le palmarès suit le même
// périmètre que les résultats : la session GLOBALE (school_id='') était
// INVISIBLE dans le palmarès (JOIN schools sur school_id) et un directeur
// aurait vu le classement de TOUTES les écoles. Désormais :
//   - directeur/enseignant : top 10 de SON école (rangs recalculés dans
//     son périmètre), l'événement n'apparaît que si SON école a des
//     résultats classables ;
//   - conseiller : écoles de SON secteur ;
//   - admin/inspection : classement réseau complet ;
//   - compteur « N écoles » fidèle au périmètre (1 pour un directeur) ;
//   - nom d'école affiché depuis la CLASSE de l'élève (une session
//     globale n'a pas d'école propre — écoles chargées via classes).
//
// La liste des événements fusionne les sessions PAR ÉCOLE (comptage
// direct) et les sessions GLOBALES (écoles avec résultats, périmètre).
package handlers

import (
        "encoding/json"
        "net/http"
        "testing"

        "sygren-api/database"
        "sygren-api/models"

        "github.com/go-chi/chi/v5"
        "gorm.io/driver/sqlite"
        "gorm.io/gorm"
        "gorm.io/gorm/logger"
)

// setupPalmaresGlobalDB — 1 secteur (A+B), écoles A/B/C, classes CM2,
// élèves (2 filles A : 15 et 12 ; 1 garçon B : 14), session Examen Blanc
// GLOBALE clôturée (school_id='') + 1 composition clôturée de l'école A
// (événement séparé — vérifie la fusion par école / globale).
func setupPalmaresGlobalDB(t *testing.T) {
        t.Helper()
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/palmares-global.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.School{}, &models.Class{}, &models.User{}, &models.Student{},
                &models.EvaluationSession{}, &models.StudentSessionResult{}, &models.Sector{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        sector := "sec-1"
        if err := db.Create(&models.Sector{ID: sector, Name: "SECTEUR 1"}).Error; err != nil {
                t.Fatalf("create sector : %v", err)
        }
        for _, s := range []models.School{
                {ID: "sch-a", IEPID: "iep-1", Code: "EPA", Name: "ÉCOLE A", SectorID: &sector},
                {ID: "sch-b", IEPID: "iep-1", Code: "EPB", Name: "ÉCOLE B", SectorID: &sector},
                {ID: "sch-c", IEPID: "iep-1", Code: "EPC", Name: "ÉCOLE C"},
        } {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create school : %v", err)
                }
        }
        for _, c := range []models.Class{
                {ID: "cls-a-cm2", SchoolID: "sch-a", Name: "CM2", Level: "CM", Active: true},
                {ID: "cls-b-cm2", SchoolID: "sch-b", Name: "CM2", Level: "CM", Active: true},
                {ID: "cls-c-cm2", SchoolID: "sch-c", Name: "CM2", Level: "CM", Active: true},
        } {
                if err := db.Create(&c).Error; err != nil {
                        t.Fatalf("create class : %v", err)
                }
        }
        for _, st := range []models.Student{
                {ID: "st-a1", ClassID: "cls-a-cm2", Matricule: strPtr("MAT-A1"), LastName: "ADJOUA", FirstName: "ANNE", Gender: "F"},
                {ID: "st-a2", ClassID: "cls-a-cm2", Matricule: strPtr("MAT-A2"), LastName: "BAMBA", FirstName: "SARA", Gender: "F"},
                {ID: "st-b1", ClassID: "cls-b-cm2", Matricule: strPtr("MAT-B1"), LastName: "KONE", FirstName: "IBRAHIM", Gender: "M"},
        } {
                if err := db.Create(&st).Error; err != nil {
                        t.Fatalf("create student : %v", err)
                }
        }
        // LA session Examen Blanc GLOBALE, clôturée (classable au palmarès).
        if err := db.Create(&models.EvaluationSession{
                ID: "eb-glob", SchoolID: "", EvalType: "exam_blanc",
                EvalNumber: 1, Year: 2027, Month: 1, Status: "closed",
        }).Error; err != nil {
                t.Fatalf("create global session : %v", err)
        }
        // Une composition clôturée de l'école A (événement PAR ÉCOLE).
        if err := db.Create(&models.EvaluationSession{
                ID: "comp-a", SchoolID: "sch-a", EvalType: "composition",
                EvalNumber: 1, Year: 2027, Month: 1, Status: "closed",
        }).Error; err != nil {
                t.Fatalf("create school session : %v", err)
        }
        // Moyennes précalculées (has_average) — source du palmarès.
        for _, res := range []models.StudentSessionResult{
                {ID: "ssr-1", StudentID: "st-a1", SessionID: "eb-glob", ClassID: "cls-a-cm2", ClassLevel: "CM", Average: 15, AverageScale: 20, HasAverage: true},
                {ID: "ssr-2", StudentID: "st-a2", SessionID: "eb-glob", ClassID: "cls-a-cm2", ClassLevel: "CM", Average: 12, AverageScale: 20, HasAverage: true},
                {ID: "ssr-3", StudentID: "st-b1", SessionID: "eb-glob", ClassID: "cls-b-cm2", ClassLevel: "CM", Average: 14, AverageScale: 20, HasAverage: true},
                {ID: "ssr-4", StudentID: "st-a1", SessionID: "comp-a", ClassID: "cls-a-cm2", ClassLevel: "CM", Average: 14, AverageScale: 20, HasAverage: true},
        } {
                if err := db.Create(&res).Error; err != nil {
                        t.Fatalf("create result : %v", err)
                }
        }
        for _, u := range []models.User{
                {ID: "usr-dir-a", FullName: "Directeur A", Role: models.RoleDirector, SchoolID: &[]string{"sch-a"}[0], Active: true},
                {ID: "usr-dir-c", FullName: "Directeur C", Role: models.RoleDirector, SchoolID: &[]string{"sch-c"}[0], Active: true},
                {ID: "usr-cons", FullName: "Conseiller 1", Role: models.RoleConseiller, SectorID: &[]string{"sec-1"}[0], Active: true},
                {ID: "usr-admin", FullName: "Super Admin", Role: models.RoleAdmin, Active: true},
        } {
                if err := db.Create(&u).Error; err != nil {
                        t.Fatalf("create user : %v", err)
                }
        }
}

// palmaresGlobalRouter — routes du palmarès uniquement.
func palmaresGlobalRouter() *chi.Mux {
        r := chi.NewRouter()
        r.Get("/api/computation/palmares/events", ListPalmaresEvents)
        r.Get("/api/computation/palmares", GetPalmares)
        return r
}

// palmaresTestEntry / Level / Event / Resp — structures de désérialisation.
type palmaresTestEntry struct {
        Rank     int     `json:"rank"`
        School   string  `json:"school"`
        FullName string  `json:"full_name"`
        Average  float64 `json:"average"`
}
type palmaresTestLevel struct {
        Level   string              `json:"level"`
        Filles  []palmaresTestEntry `json:"filles"`
        Garcons []palmaresTestEntry `json:"garcons"`
}
type palmaresTestEvent struct {
        EvalType   string `json:"eval_type"`
        EvalNumber int    `json:"eval_number"`
        Year       int    `json:"year"`
        Schools    int    `json:"schools"`
        Students   int    `json:"students"`
}
type palmaresTestResp struct {
        Event   *palmaresTestEvent  `json:"event"`
        Levels  []palmaresTestLevel `json:"levels"`
        Message string              `json:"message"`
}
type palmaresEventsResp struct {
        Events []palmaresTestEvent `json:"events"`
        Count  int                 `json:"count"`
}

func palmaresGet(t *testing.T, r *chi.Mux, url, userID, role, schoolID string) palmaresTestResp {
        t.Helper()
        rec := globalExamDo(r, "GET", url, userID, role, schoolID, "")
        if rec.Code != http.StatusOK {
                t.Fatalf("%s [%s] : attendu 200, obtenu %d : %s", url, role, rec.Code, rec.Body.String())
        }
        var resp palmaresTestResp
        if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
                t.Fatalf("unmarshal palmares : %v", err)
        }
        return resp
}

func palmaresEventsGet(t *testing.T, r *chi.Mux, userID, role, schoolID string) palmaresEventsResp {
        t.Helper()
        rec := globalExamDo(r, "GET", "/api/computation/palmares/events", userID, role, schoolID, "")
        if rec.Code != http.StatusOK {
                t.Fatalf("events [%s] : attendu 200, obtenu %d : %s", role, rec.Code, rec.Body.String())
        }
        var resp palmaresEventsResp
        if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
                t.Fatalf("unmarshal events : %v", err)
        }
        return resp
}

// findEvent — événement (type, numéro) de l'année 2027 dans la liste.
func findEvent(t *testing.T, list palmaresEventsResp, evalType string) *palmaresTestEvent {
        t.Helper()
        for i := range list.Events {
                if list.Events[i].EvalType == evalType && list.Events[i].Year == 2027 {
                        return &list.Events[i]
                }
        }
        t.Fatalf("événement %s/2027 absent : %+v", evalType, list.Events)
        return nil
}

// TestPalmaresGlobalScopedDirectorSchool — le directeur de l'école A voit
// l'examen blanc global restreint à SON école (2 filles classées, rangs
// recalculés, 1 école au compteur) et la composition de son école.
func TestPalmaresGlobalScopedDirectorSchool(t *testing.T) {
        setupPalmaresGlobalDB(t)
        r := palmaresGlobalRouter()

        // 1. Liste des événements : la session GLOBALE est visible (son école
        //    a des résultats), compteur = 1 école (SON périmètre).
        ev := palmaresEventsGet(t, r, "usr-dir-a", models.RoleDirector, "sch-a")
        if ev.Count != 2 {
                t.Fatalf("directeur A : 2 événements attendus (composition + examen blanc), obtenu %d : %+v", ev.Count, ev.Events)
        }
        eb := findEvent(t, ev, "exam_blanc")
        if eb.Schools != 1 {
                t.Fatalf("directeur A : examen blanc — 1 école attendue (son école), obtenu %d", eb.Schools)
        }
        comp := findEvent(t, ev, "composition")
        if comp.Schools != 1 {
                t.Fatalf("directeur A : composition — 1 école attendue, obtenu %d", comp.Schools)
        }
        // Tri : composition (rang 0) AVANT examen blanc (rang 1), même année.
        if ev.Events[0].EvalType != "composition" {
                t.Fatalf("tri : composition attendue en premier, obtenu %+v", ev.Events)
        }

        // 2. Palmarès de l'examen blanc : SON école seule, rangs recalculés.
        resp := palmaresGet(t, r, "/api/computation/palmares?eval_type=exam_blanc&eval_number=1&year=2027", "usr-dir-a", models.RoleDirector, "sch-a")
        if resp.Event == nil || resp.Event.Schools != 1 || resp.Event.Students != 2 {
                t.Fatalf("directeur A : event=1 école/2 élèves attendu, obtenu %+v", resp.Event)
        }
        if len(resp.Levels) != 1 || resp.Levels[0].Level != "CM2" {
                t.Fatalf("directeur A : 1 niveau CM2 attendu, obtenu %+v", resp.Levels)
        }
        lvl := resp.Levels[0]
        if len(lvl.Filles) != 2 || len(lvl.Garcons) != 0 {
                t.Fatalf("directeur A : 2 filles / 0 garçon attendus, obtenu %d/%d", len(lvl.Filles), len(lvl.Garcons))
        }
        if lvl.Filles[0].FullName != "ADJOUA ANNE" || lvl.Filles[0].Rank != 1 || lvl.Filles[0].Average != 15 {
                t.Fatalf("directeur A : ADJOUA ANNE rang 1 (15) attendu, obtenu %+v", lvl.Filles[0])
        }
        if lvl.Filles[1].FullName != "BAMBA SARA" || lvl.Filles[1].Rank != 2 {
                t.Fatalf("directeur A : BAMBA SARA rang 2 attendu, obtenu %+v", lvl.Filles[1])
        }
        for _, e := range lvl.Filles {
                if e.School != "ÉCOLE A" {
                        t.Fatalf("directeur A : nom d'école « ÉCOLE A » attendu (via la classe), obtenu %q", e.School)
                }
        }
}

// TestPalmaresGlobalAdminNetwork — admin (et inspection) : classement
// RÉSEAU complet des deux écoles (2 filles ÉCOLE A, 1 garçon ÉCOLE B,
// rangs réseau), compteur 2 écoles / 3 élèves.
func TestPalmaresGlobalAdminNetwork(t *testing.T) {
        setupPalmaresGlobalDB(t)
        r := palmaresGlobalRouter()

        for _, role := range []string{models.RoleAdmin, models.RoleInspector} {
                ev := palmaresEventsGet(t, r, "usr-admin", role, "")
                eb := findEvent(t, ev, "exam_blanc")
                if eb.Schools != 2 {
                        t.Fatalf("%s : examen blanc — 2 écoles attendues (réseau), obtenu %d", role, eb.Schools)
                }
                resp := palmaresGet(t, r, "/api/computation/palmares?eval_type=exam_blanc&eval_number=1&year=2027", "usr-admin", role, "")
                if resp.Event == nil || resp.Event.Schools != 2 || resp.Event.Students != 3 {
                        t.Fatalf("%s : event=2 écoles/3 élèves attendu, obtenu %+v", role, resp.Event)
                }
                lvl := resp.Levels[0]
                if len(lvl.Filles) != 2 || len(lvl.Garcons) != 1 {
                        t.Fatalf("%s : 2 filles / 1 garçon attendus, obtenu %d/%d", role, len(lvl.Filles), len(lvl.Garcons))
                }
                if lvl.Filles[0].FullName != "ADJOUA ANNE" || lvl.Filles[0].School != "ÉCOLE A" {
                        t.Fatalf("%s : ADJOUA ANNE (ÉCOLE A) attendu, obtenu %+v", role, lvl.Filles[0])
                }
                if lvl.Garcons[0].FullName != "KONE IBRAHIM" || lvl.Garcons[0].School != "ÉCOLE B" || lvl.Garcons[0].Rank != 1 {
                        t.Fatalf("%s : KONE IBRAHIM rang 1 (ÉCOLE B) attendu, obtenu %+v", role, lvl.Garcons[0])
                }
        }
}

// TestPalmaresGlobalConseillerSector — le conseiller du secteur (A+B) voit
// l'examen blanc limité aux écoles de SON secteur (2 écoles) et la
// composition de l'école A du secteur.
func TestPalmaresGlobalConseillerSector(t *testing.T) {
        setupPalmaresGlobalDB(t)
        r := palmaresGlobalRouter()

        ev := palmaresEventsGet(t, r, "usr-cons", models.RoleConseiller, "")
        if ev.Count != 2 {
                t.Fatalf("conseiller : 2 événements attendus, obtenu %d : %+v", ev.Count, ev.Events)
        }
        eb := findEvent(t, ev, "exam_blanc")
        if eb.Schools != 2 {
                t.Fatalf("conseiller : examen blanc — 2 écoles de son secteur attendues, obtenu %d", eb.Schools)
        }
        resp := palmaresGet(t, r, "/api/computation/palmares?eval_type=exam_blanc&eval_number=1&year=2027", "usr-cons", models.RoleConseiller, "")
        if resp.Event == nil || resp.Event.Schools != 2 || resp.Event.Students != 3 {
                t.Fatalf("conseiller : event=2 écoles/3 élèves attendu, obtenu %+v", resp.Event)
        }
}

// TestPalmaresGlobalNonParticipatingDirector — le directeur d'une école
// SANS résultats dans l'examen blanc (ÉCOLE C) ne voit PAS l'événement
// global et son palmarès est vide (message du backend).
func TestPalmaresGlobalNonParticipatingDirector(t *testing.T) {
        setupPalmaresGlobalDB(t)
        r := palmaresGlobalRouter()

        ev := palmaresEventsGet(t, r, "usr-dir-c", models.RoleDirector, "sch-c")
        if ev.Count != 0 {
                t.Fatalf("directeur C : aucun événement attendu (aucun résultat), obtenu %d : %+v", ev.Count, ev.Events)
        }
        rec := globalExamDo(r, "GET", "/api/computation/palmares?eval_type=exam_blanc&eval_number=1&year=2027", "usr-dir-c", models.RoleDirector, "sch-c", "")
        if rec.Code != http.StatusOK {
                t.Fatalf("directeur C : attendu 200, obtenu %d : %s", rec.Code, rec.Body.String())
        }
        var resp palmaresTestResp
        if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
                t.Fatalf("unmarshal : %v", err)
        }
        if resp.Message == "" || len(resp.Levels) != 0 {
                t.Fatalf("directeur C : message « aucune session » attendu, obtenu %+v", resp)
        }
}

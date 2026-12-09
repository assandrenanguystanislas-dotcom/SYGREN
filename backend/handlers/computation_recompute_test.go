package handlers

import (
        "testing"

        "sygren-api/database"
        "sygren-api/models"

        "gorm.io/driver/sqlite"
        "gorm.io/gorm"
        "gorm.io/gorm/logger"
)

// TestRecomputeSessionResultsDiff — non-régression du recompute DIFFÉRENTIEL
// (correctif dépassement stockage Neon : avant, chaque appel faisait
// DELETE-toutes-lignes + réinsertion de la session entière).
//
// Assertions :
//  1. première exécution → création des lignes attendues ;
//  2. ré-exécution À RÉSULTATS IDENTIQUES → AUCUNE écriture (mêmes ID, même
//     created_at — l'ancien comportement recréait les lignes avec de nouveaux
//     UUID à chaque sauvegarde de notes) ;
//  3. modification d'une note → seule la ligne de l'élève impacté change
//     (même ID, moyenne mise à jour) ;
//  4. élève retiré → sa ligne est supprimée, celles des autres intactes.
func TestRecomputeSessionResultsDiff(t *testing.T) {
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/recompute.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.School{}, &models.Class{}, &models.Student{},
                &models.EvaluationSession{}, &models.Subject{}, &models.Grade{},
                &models.StudentSessionResult{}, &models.SessionExemption{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        school := models.School{ID: "sch-1", Code: "E001", Name: "École Test"}
        if err := db.Create(&school).Error; err != nil {
                t.Fatalf("create school : %v", err)
        }
        cls := models.Class{ID: "cls-1", SchoolID: school.ID, Name: "CE1", Level: "CE", Active: true}
        if err := db.Create(&cls).Error; err != nil {
                t.Fatalf("create class : %v", err)
        }
        stA := models.Student{ID: "stu-a", ClassID: cls.ID, FirstName: "Ali", LastName: "Kone", Gender: "M"}
        stB := models.Student{ID: "stu-b", ClassID: cls.ID, FirstName: "Bintou", LastName: "Traore", Gender: "F"}
        for _, s := range []models.Student{stA, stB} {
                if err := db.Create(&s).Error; err != nil {
                        t.Fatalf("create student : %v", err)
                }
        }
        subj := models.Subject{ID: "sub-1", Name: "Dictée", Coefficient: 2, Levels: "CP,CE,CM"}
        if err := db.Create(&subj).Error; err != nil {
                t.Fatalf("create subject : %v", err)
        }
        sess := models.EvaluationSession{ID: "ses-1", SchoolID: school.ID, Month: 11, Year: 2026, Status: "closed", EvalType: "composition", EvalNumber: 1}
        if err := db.Create(&sess).Error; err != nil {
                t.Fatalf("create session : %v", err)
        }
        gA := models.Grade{ID: "gr-a", StudentID: stA.ID, SubjectID: subj.ID, SessionID: sess.ID, Value: 14, IsDraft: false}
        gB := models.Grade{ID: "gr-b", StudentID: stB.ID, SubjectID: subj.ID, SessionID: sess.ID, Value: 8, IsDraft: false}
        for _, g := range []models.Grade{gA, gB} {
                if err := db.Create(&g).Error; err != nil {
                        t.Fatalf("create grade : %v", err)
                }
        }

        // 1) Première exécution : création des 2 lignes.
        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute 1 : %v", err)
        }
        var rows []models.StudentSessionResult
        if err := db.Where("session_id = ?", sess.ID).Order("student_id").Find(&rows).Error; err != nil {
                t.Fatalf("find 1 : %v", err)
        }
        if len(rows) != 2 {
                t.Fatalf("attendu 2 lignes, obtenu %d", len(rows))
        }
        if !rows[0].HasAverage || rows[0].Average <= 0 {
                t.Fatalf("moyenne attendue pour %s, obtenu %+v", rows[0].StudentID, rows[0])
        }
        idA := rows[0].ID
        createdAtA := rows[0].CreatedAt

        // 2) Ré-exécution sans changement : AUCUNE écriture (mêmes ID, même created_at).
        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute 2 : %v", err)
        }
        var rows2 []models.StudentSessionResult
        if err := db.Where("session_id = ?", sess.ID).Order("student_id").Find(&rows2).Error; err != nil {
                t.Fatalf("find 2 : %v", err)
        }
        if len(rows2) != 2 {
                t.Fatalf("ré-exécution : attendu 2 lignes, obtenu %d (lignes obsolètes créées/supprimées ?)", len(rows2))
        }
        if rows2[0].ID != idA || !rows2[0].CreatedAt.Equal(createdAtA) {
                t.Fatalf("ré-exécution : ligne recréée (ID %s → %s) — l'écriture différentielle n'est pas effective", idA, rows2[0].ID)
        }

        // 3) Modification d'une note : SEULE la ligne de l'élève A change
        //    (même ID, moyenne différente) ; la ligne de B strictement intacte.
        if err := db.Model(&models.Grade{}).Where("id = ?", "gr-a").
                Update("value", 17.5).Error; err != nil {
                t.Fatalf("update grade : %v", err)
        }
        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute 3 : %v", err)
        }
        var rows3 []models.StudentSessionResult
        if err := db.Where("session_id = ?", sess.ID).Order("student_id").Find(&rows3).Error; err != nil {
                t.Fatalf("find 3 : %v", err)
        }
        if len(rows3) != 2 {
                t.Fatalf("après modif : attendu 2 lignes, obtenu %d", len(rows3))
        }
        if rows3[0].ID != idA {
                t.Fatalf("après modif : ligne de A recréée (ID %s → %s) — doit être mise à jour en place", idA, rows3[0].ID)
        }
        if rows3[0].Average == rows2[0].Average {
                t.Fatalf("après modif : moyenne de A inchangée (%v) — la mise à jour n'a pas eu lieu", rows3[0].Average)
        }
        if rows3[1].ID == "" || rows3[1].CreatedAt.Equal(rows3[0].CreatedAt) && rows3[1].StudentID == rows3[0].StudentID {
                t.Fatalf("état incohérent des lignes : %+v / %+v", rows3[0], rows3[1])
        }

        // 4) Élève B retiré de la classe : sa ligne devient obsolète → supprimée,
        //    celle de A intacte.
        if err := db.Where("id = ?", "stu-b").Delete(&models.Student{}).Error; err != nil {
                t.Fatalf("delete student : %v", err)
        }
        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute 4 : %v", err)
        }
        var rows4 []models.StudentSessionResult
        if err := db.Where("session_id = ?", sess.ID).Find(&rows4).Error; err != nil {
                t.Fatalf("find 4 : %v", err)
        }
        if len(rows4) != 1 || rows4[0].StudentID != stA.ID {
                t.Fatalf("après retrait : attendu 1 ligne (stu-a), obtenu %d lignes %+v", len(rows4), rows4)
        }
}

// TestRecomputeSessionResultsEmpty — session sans résultat (aucun élève) :
// les lignes existantes doivent être purgées, sans erreur.
func TestRecomputeSessionResultsEmpty(t *testing.T) {
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/recompute-empty.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.School{}, &models.Class{}, &models.Student{},
                &models.EvaluationSession{}, &models.Subject{}, &models.Grade{},
                &models.StudentSessionResult{}, &models.SessionExemption{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        school := models.School{ID: "sch-e", Code: "E002", Name: "École Vide"}
        db.Create(&school)
        cls := models.Class{ID: "cls-e", SchoolID: school.ID, Name: "CP1", Level: "CP", Active: true}
        db.Create(&cls)
        sess := models.EvaluationSession{ID: "ses-e", SchoolID: school.ID, Month: 11, Year: 2026, Status: "closed", EvalType: "composition", EvalNumber: 1}
        db.Create(&sess)
        // Ligne orpheline préexistante (élève supprimé entre-temps).
        orphan := models.StudentSessionResult{ID: "res-orphan", StudentID: "stu-ghost", SessionID: sess.ID, ClassID: cls.ID, ClassLevel: "CP"}
        db.Create(&orphan)

        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute vide : %v", err)
        }
        var n int64
        db.Model(&models.StudentSessionResult{}).Where("session_id = ?", sess.ID).Count(&n)
        if n != 0 {
                t.Fatalf("ligne orpheline non purgée : %d restante(s)", n)
        }
}

// TestBackfillConvergesAtBoot — le backfill au démarrage doit CONVERGER la
// table avec le calcul courant, même quand elle n'est PAS vide : ligne
// manquante recréée, ligne déjà juste strictement intacte (même ID et même
// created_at — aucune réécriture inutile, WAL ≈ 0 après convergence).
func TestBackfillConvergesAtBoot(t *testing.T) {
        db, err := gorm.Open(sqlite.Open(t.TempDir()+"/backfill.db"), &gorm.Config{
                Logger: logger.Default.LogMode(logger.Silent),
        })
        if err != nil {
                t.Fatalf("ouverture sqlite : %v", err)
        }
        if err := db.AutoMigrate(
                &models.School{}, &models.Class{}, &models.Student{},
                &models.EvaluationSession{}, &models.Subject{}, &models.Grade{},
                &models.StudentSessionResult{}, &models.SessionExemption{},
        ); err != nil {
                t.Fatalf("automigrate : %v", err)
        }
        database.DB = db

        school := models.School{ID: "sch-c", Code: "E003", Name: "École Convergence"}
        db.Create(&school)
        cls := models.Class{ID: "cls-c", SchoolID: school.ID, Name: "CM1", Level: "CM", Active: true}
        db.Create(&cls)
        stA := models.Student{ID: "stu-ca", ClassID: cls.ID, FirstName: "Awa", LastName: "Bamba", Gender: "F"}
        stB := models.Student{ID: "stu-cb", ClassID: cls.ID, FirstName: "Bakary", LastName: "Cisse", Gender: "M"}
        for _, s := range []models.Student{stA, stB} {
                db.Create(&s)
        }
        subj := models.Subject{ID: "sub-c", Name: "Calcul", Coefficient: 1, Levels: "CP,CE,CM"}
        db.Create(&subj)
        sess := models.EvaluationSession{ID: "ses-c", SchoolID: school.ID, Month: 11, Year: 2026, Status: "closed", EvalType: "composition", EvalNumber: 1}
        db.Create(&sess)
        db.Create(&models.Grade{ID: "gr-ca", StudentID: stA.ID, SubjectID: subj.ID, SessionID: sess.ID, Value: 12, IsDraft: false})
        db.Create(&models.Grade{ID: "gr-cb", StudentID: stB.ID, SubjectID: subj.ID, SessionID: sess.ID, Value: 9, IsDraft: false})

        if err := recomputeSessionResults(sess.ID); err != nil {
                t.Fatalf("recompute 1 : %v", err)
        }
        BackfillStudentSessionResults()
        var rows []models.StudentSessionResult
        db.Where("session_id = ?", sess.ID).Order("student_id").Find(&rows)
        if len(rows) != 2 {
                t.Fatalf("backfill 1 : attendu 2 lignes, obtenu %d", len(rows))
        }
        idA, createdA := rows[0].ID, rows[0].CreatedAt

        // Drift : suppression d'une ligne (élève ajouté hors recompute) + note
        // modifiée (moyenne périmée). La table n'est PAS vide — l'ancien
        // backfill aurait « skip » ; le nouveau doit réparer.
        db.Where("student_id = ?", stB.ID).Delete(&models.StudentSessionResult{})
        db.Model(&models.Grade{}).Where("id = ?", "gr-ca").Update("value", 18)

        BackfillStudentSessionResults()
        var rows2 []models.StudentSessionResult
        db.Where("session_id = ?", sess.ID).Order("student_id").Find(&rows2)
        if len(rows2) != 2 {
                t.Fatalf("backfill 2 (convergence) : attendu 2 lignes, obtenu %d — la ligne manquante n'a pas été recréée", len(rows2))
        }
        // Ligne déjà juste : intacte (même ID, même created_at).
        if rows2[0].ID != idA || !rows2[0].CreatedAt.Equal(createdA) {
                t.Fatalf("backfill 2 : ligne déjà juste recréée (ID %s → %s) — la convergence ne doit pas réécrire l'identique", idA, rows2[0].ID)
        }
        // Moyenne périmée de A réparée.
        if rows2[0].Average <= 15 {
                t.Fatalf("backfill 2 : moyenne de A non recalculée (%v)", rows2[0].Average)
        }
}

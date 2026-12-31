package router

import (
        "net/http"

        "github.com/go-chi/chi/v5"
        chimw "github.com/go-chi/chi/v5/middleware"

        "sygren-api/config"
        "sygren-api/handlers"
        "sygren-api/middleware"
        "sygren-api/models"
        "sygren-api/storage"
)

// New builds the main HTTP router with all SYGREN routes.
//
// Architecture D — migration du RBAC statique (RequireRole) vers le RBAC
// dynamique (RequireModule). La matrice seedée dans la DB reflète EXACTEMENT
// le comportement RequireRole précédent — aucun changement visible au
// premier déploiement. Le super admin peut ensuite éditer la matrice via
// le module Permissions (UI).
//
// Routes :
//
//      /api/auth          → authentification (§4.1)
//      /api/iep           → gestion des IEP (Super-Admin + Admin IEP)
//      /api/schools       → gestion des écoles (Module 1)
//      /api/classes       → gestion des classes (Module 1)
//      /api/students      → gestion des élèves (Module 1)
//      /api/teachers      → gestion des enseignants (Module 1)
//      /api/subjects      → gestion des matières (Module 1)
//      /api/sessions      → sessions de saisie mensuelle (Module 2)
//      /api/grades        → saisie des notes (Module 2)
//      /api/dashboard     → tableaux de bord (Module 5)
//      /api/me            → profil utilisateur connecté
//
// Architecture D — nouveaux modules :
//
//      /api/permissions   → matrice RBAC (admin only)
//      /api/audit-logs    → journal d'audit (admin only)
//      /api/users         → gestion admin des comptes (suspend/reactivate) (admin only)
//      /api/me/modules    → liste des modules accessibles au user (pour nav dynamique)
func New(cfg *config.Config) http.Handler {
        r := chi.NewRouter()

        // Global middleware
        r.Use(middleware.CORSMiddleware)
        // P0 audit bande passante — compression gzip de TOUTES les réponses API.
        // La bande passante sortante de Render est plafonnée (5 Go/mois inclus,
        // puis 0,15 $/Go) : le JSON compressé (÷5 à ÷7,4 mesuré sur les données
        // réelles) divise d'autant le trafic facturé. Les navigateurs envoient
        // toujours Accept-Encoding: gzip ; chi ajoute Vary: Accept-Encoding.
        r.Use(chimw.Compress(5))

        // Fichiers du stockage local (DEV UNIQUEMENT) — service public : même
        // modèle d'accès « qui a l'URL lit le fichier » que les URLs présignées
        // R2. Monté seulement si le stockage local est actif (storage.New est
        // appelé AVANT router.New dans main.go).
        if storage.Global != nil && storage.Global.Kind() == "local" {
                r.Handle("/storage/*", http.StripPrefix("/storage/", http.FileServer(http.Dir(cfg.StoragePath))))
        }

        // Public routes
        r.Get("/api/health", handlers.Health)
        r.Post("/api/auth/login", handlers.Login(cfg))
        // Examens blancs par CENTRE — login par code d'accès (route publique,
        // même statut que /api/auth/login) :
        //   - code maître 0011 → rôle exam_admin (gestion « Centres
        //     d'examens », génération des codes des présidents) ;
        //   - code généré actif → rôle center_president (saisie des notes
        //     des écoles de SON centre tant que la session est ouverte).
        r.Post("/api/auth/exam-blanc", handlers.ExamBlancLogin(cfg))
        // Task 26 — auto-inscription (fin de la phase pilote) : les directeurs
        // et enseignants créent leurs accès directement depuis l'interface
        // SYGREN (code école + mot de passe standard = numéro de téléphone).
        r.Post("/api/auth/register", handlers.Register)
        r.Post("/api/auth/reset-request", handlers.ResetRequest)
        r.Post("/api/auth/reset-password", handlers.ResetPasswordWithToken)

        // Authenticated routes
        r.Group(func(r chi.Router) {
                r.Use(middleware.Auth(cfg))

                // v5 (session 26) — périmètre STRICT du rôle conseiller : toute
                // route hors de sa liste blanche (profil, nav, mot de passe,
                // /api/conseiller/*) renvoie 403 — demande utilisateur : « ces
                // conseillers pourront voir seulement leurs directeurs et leurs
                // adjoints aux directeurs ».
                r.Use(middleware.ConseillerScope)
                // Examens blancs par CENTRE — périmètre STRICT des identités
                // par CODE (center_president : saisie de SON centre ;
                // exam_admin : gestion des codes) — liste blanche, tout le
                // reste est refusé (même pattern que ConseillerScope).
                r.Use(middleware.ExamBlancScope)

                r.Get("/api/me", handlers.Me)
                r.Post("/api/auth/change-password", handlers.ChangePassword)

                // === Architecture D — Modules dynamiques pour le user connecté ===
                // Pas de middleware RequireModule : on renvoie juste la liste filtrée
                // par le rôle. C'est l'endpoint qui alimente la nav frontend.
                r.Get("/api/me/modules", handlers.ListUserModules)

                // === Reset Password — gestion admin des demandes ===
                // Anciennement RequireRole(RoleAdmin) → RequireModule("reset-requests", "write")
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleResetRequests, "write"))
                        r.Get("/api/auth/reset-requests", handlers.ListResetRequests)
                        r.Post("/api/auth/reset-requests/{id}/approve", handlers.ApproveResetRequest)
                        r.Post("/api/auth/reset-requests/{id}/reject", handlers.RejectResetRequest)
                })

                // === Module 1 — Gestion Administrative ===

                // IEP — admin + inspector (CRUD)
                // Anciennement RequireRole(RoleAdmin, RoleInspector) → RequireModule("iep", "write")
                r.Get("/api/iep", handlers.ListIEP)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleIEP, "write"))
                        r.Post("/api/iep", handlers.CreateIEP)
                        r.Put("/api/iep/{id}", handlers.UpdateIEP)
                        r.Delete("/api/iep/{id}", handlers.DeleteIEP)
                })

                // Écoles — lecture ouverte (handler scope), écriture admin + inspector
                r.Get("/api/schools", handlers.ListSchools)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSchools, "write"))
                        r.Post("/api/schools", handlers.CreateSchool)
                        r.Put("/api/schools/{id}", handlers.UpdateSchool)
                        r.Delete("/api/schools/{id}", handlers.DeleteSchool)
                        // Logos d'écoles — stockage fichiers (R2 prod / FS dev) ; 503 si
                        // le stockage n'est pas configuré (voir handlers/schools.go)
                        r.Post("/api/schools/{id}/logo", handlers.UploadSchoolLogo)
                        r.Delete("/api/schools/{id}/logo", handlers.DeleteSchoolLogo)
                })

                // Centres d'examen — regroupement des écoles pour les documents
                // officiels du plan IEPP (colonne « CENTRES D'EXAMENS »).
                // Lecture ouverte (scope dans le handler), écriture = mêmes droits
                // que le module Écoles dont le rattachement est l'extension naturelle.
                r.Get("/api/exam-centers", handlers.ListExamCenters)
                // Écoles d'un centre — « le centre regroupe un ensemble d'écoles
                // qui s'affiche lorsque le chef de centre le choisit » (formulaire
                // Chef de centre des examens blancs). Lecture ouverte, scope dans
                // le handler (même convention que ListExamCenters).
                r.Get("/api/exam-centers/{id}/schools", handlers.ListExamCenterSchools)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSchools, "write"))
                        r.Post("/api/exam-centers", handlers.CreateExamCenter)
                        r.Put("/api/exam-centers/{id}", handlers.UpdateExamCenter)
                        r.Delete("/api/exam-centers/{id}", handlers.DeleteExamCenter)
                })

                // Examens blancs par CENTRE — gestion des codes d'accès des
                // présidents (« Saisie des notes examens blancs ») : groupes de
                // sessions, bande déroulante des présidents, génération / liste /
                // révocation des codes. admin + inspector (son IEP) + exam_admin
                // (code maître 0011) — le président, lui, n'accède qu'aux routes
                // de saisie déjà scopingées dans les handlers.
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireRole(models.RoleAdmin, models.RoleInspector, models.RoleExamAdmin))
                        r.Get("/api/exam-blanc/groups", handlers.ListExamBlancGroups)
                        r.Get("/api/exam-blanc/presidents", handlers.ListExamBlancPresidents)
                        r.Get("/api/exam-blanc/codes", handlers.ListExamBlancCodes)
                        r.Post("/api/exam-blanc/codes", handlers.CreateExamBlancCode)
                        r.Delete("/api/exam-blanc/codes/{id}", handlers.RevokeExamBlancCode)
                })

                // Secteurs d'écoles — v5 (session 26) : regroupement des écoles par
                // secteur de conseiller pédagogique. Lecture : admin (tous) +
                // inspector (son IEP) — scope dans le handler ; écriture = mêmes
                // droits que le module Écoles (comme les centres d'examen).
                r.Get("/api/sectors", handlers.ListSectors)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSchools, "write"))
                        r.Post("/api/sectors", handlers.CreateSector)
                        r.Put("/api/sectors/{id}", handlers.UpdateSector)
                        r.Delete("/api/sectors/{id}", handlers.DeleteSector)
                        // Affectations du secteur : écoles (schools.sector_id) et
                        // conseillers (users.sector_id) — remplacement complet.
                        r.Put("/api/sectors/{id}/schools", handlers.SetSectorSchools)
                        r.Put("/api/sectors/{id}/conseillers", handlers.SetSectorConseillers)
                })

                // Comptes conseillers — v5 (session 26) : module Utilisateurs >
                // onglet Conseillers (admin + inspector). Le conseiller lui-même
                // n'y a PAS accès (isolation : il ne voit que son périmètre).
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersConseillers, "read"))
                        r.Get("/api/conseillers", handlers.ListConseillers)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersConseillers, "write"))
                        r.Post("/api/conseillers", handlers.CreateConseiller)
                        r.Put("/api/conseillers/{id}", handlers.UpdateConseiller)
                        r.Delete("/api/conseillers/{id}", handlers.DeleteConseiller)
                })

                // Task 55 — Fichier du personnel (module "staff-data") :
                // fichier Excel à compléter à tout moment (14 colonnes).
                // Lecture + écriture : admin + inspector.
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleStaffData, "read"))
                        r.Get("/api/staff-records", handlers.ListStaffRecords)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleStaffData, "write"))
                        r.Post("/api/staff-records", handlers.CreateStaffRecord)
                        // Task 64 — complément du fichier depuis l'ÉTAT
                        // NOMINATIF (agents ajoutés après le seed one-shot).
                        r.Post("/api/staff-records/sync", handlers.SyncStaffRecords)
                        r.Put("/api/staff-records/{id}", handlers.UpdateStaffRecord)
                        r.Delete("/api/staff-records/{id}", handlers.DeleteStaffRecord)
                })

                // Vue conseiller « Mon Secteur » — v5 (session 26) : périmètre
                // STRICT (directeurs et adjoints au directeur des écoles de SON
                // secteur, déduit côté serveur de users.sector_id). Admin /
                // inspector : consultation d'assistance via ?sector_id=.
                r.Get("/api/conseiller/staff", handlers.ConseillerStaff)

                // Classes — lecture ouverte, écriture admin + inspector + director
                r.Get("/api/classes", handlers.ListClasses)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleClasses, "write"))
                        r.Post("/api/classes", handlers.CreateClass)
                        r.Put("/api/classes/{id}", handlers.UpdateClass)
                        r.Delete("/api/classes/{id}", handlers.DeleteClass)
                })

                // Élèves — lecture ouverte.
                // Écriture (créer / importer / supprimer) : admin + inspector +
                // director (matrice RBAC students:write).
                // La MISE À JOUR (PUT) est traitée à part : le tenant du cours
                // (teacher) peut CORRIGER un élève de SA classe (erreur de
                // saisie sur le nom, les prénoms, l'année de naissance…) —
                // contrôle RBAC + scope effet dans le handler UpdateStudent.
                r.Get("/api/students", handlers.ListStudents)
                // Liste des candidats d'une classe (document officiel
                // « LISTE DES CANDIDATS ... A L'EXAMEN DU CEPE » du module
                // Élèves — lecture, RBAC de périmètre dans le handler).
                r.Get("/api/classes/{id}/candidates", handlers.GetClassCandidates)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleStudents, "write"))
                        r.Post("/api/students", handlers.CreateStudent)
                        r.Post("/api/students/bulk", handlers.BulkCreateStudents)
                        r.Delete("/api/students/{id}", handlers.DeleteStudent)
                })
                r.Put("/api/students/{id}", handlers.UpdateStudent)

                // Enseignants — lecture ouverte, écriture admin + inspector + director
                r.Get("/api/teachers", handlers.ListTeachers)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersTeachers, "write"))
                        r.Post("/api/teachers", handlers.CreateTeacher)
                        r.Put("/api/teachers/{id}", handlers.UpdateTeacher)
                        r.Delete("/api/teachers/{id}", handlers.DeleteTeacher)
                })

                // v12 — Niveaux SANS enseignant titulaire (état nominatif) :
                // l'école saisit SEULEMENT les effectifs et redoublants des
                // cours sans titulaire. Lecture = périmètre état nominatif
                // (contrôlé dans le handler) ; écriture = module Utilisateurs
                // (directeur = son école, admin = toutes — contrôles handler).
                r.Get("/api/schools/{schoolID}/level-reports", handlers.ListLevelReports)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersTeachers, "write"))
                        r.Post("/api/schools/{schoolID}/level-reports", handlers.UpsertLevelReport)
                        r.Delete("/api/level-reports/{id}", handlers.DeleteLevelReport)
                })

                // Directeurs d'école — lecture ouverte, écriture admin seulement
                r.Get("/api/directors", handlers.ListDirectors)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersDirectors, "write"))
                        r.Post("/api/directors", handlers.CreateDirector)
                        r.Put("/api/directors/{id}", handlers.UpdateDirector)
                        r.Delete("/api/directors/{id}", handlers.DeleteDirector)
                })

                // Admins IEP (inspecteurs) — lecture + écriture admin seulement
                // (lecture fermée car la liste expose des emails pro)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersInspectors, "read"))
                        r.Get("/api/inspectors", handlers.ListInspectors)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersInspectors, "write"))
                        r.Post("/api/inspectors", handlers.CreateInspector)
                        r.Put("/api/inspectors/{id}", handlers.UpdateInspector)
                        r.Delete("/api/inspectors/{id}", handlers.DeleteInspector)
                })

                // v2 — Parents (Portail Parent : consultation + impression du
                // bulletin individuel par matricule). Lecture/écriture admin +
                // inspector (module "users.parents").
                r.Get("/api/parents", handlers.ListParents)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersParents, "write"))
                        r.Post("/api/parents", handlers.CreateParent)
                        r.Put("/api/parents/{id}", handlers.UpdateParent)
                        r.Delete("/api/parents/{id}", handlers.DeleteParent)
                })

                // Matières — lecture ouverte, écriture admin + inspector + director
                r.Get("/api/subjects", handlers.ListSubjects)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSubjects, "write"))
                        r.Post("/api/subjects", handlers.CreateSubject)
                        r.Put("/api/subjects/{id}", handlers.UpdateSubject)
                        r.Delete("/api/subjects/{id}", handlers.DeleteSubject)
                })

                // === Module 2 — Sessions de saisie mensuelle ===
                r.Get("/api/sessions", handlers.ListSessions)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSessions, "write"))
                        r.Post("/api/sessions", handlers.CreateSession)
                        r.Post("/api/sessions/bulk", handlers.BulkCreateSessions)
                        r.Put("/api/sessions/{id}/status", handlers.UpdateSessionStatus)
                        r.Put("/api/sessions/{id}/extend", handlers.ExtendSession)
                        r.Put("/api/sessions/{id}/cancel", handlers.CancelSession)
                        r.Put("/api/sessions/{id}/archive", handlers.ArchiveSession)
                        r.Delete("/api/sessions/{id}", handlers.DeleteSession)
                })

                // === Exemptions de session ===
                r.Get("/api/sessions/{id}/exemptions", handlers.ListExemptions)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSessions, "write"))
                        r.Post("/api/sessions/{id}/exemptions", handlers.CreateExemption)
                        r.Delete("/api/sessions/{id}/exemptions/{eid}", handlers.DeleteExemption)
                })

                // === Module 2 — Saisie des notes ===
                // Lecture : tous les rôles (scope dans le handler)
                // Saisie (upsert/bulk/delete) : teacher + director + admin + inspector
                r.Get("/api/grades", handlers.ListGrades)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleGrades, "write"))
                        r.Post("/api/grades", handlers.UpsertGrade)
                        r.Post("/api/grades/bulk", handlers.BulkUpsertGrades)
                        // Suppression en masse (effacement complet d'une saisie
                        // erronée : ligne élève, classe ou session entière) —
                        // segment statique « session » prioritaire sur {id} (chi).
                        r.Delete("/api/grades/session/{sessionID}", handlers.BulkDeleteGrades)
                        r.Delete("/api/grades/{id}", handlers.DeleteGrade)
                        // Examens blancs : formulaire « Chef de centre » (nom &
                        // prénoms + centre d'examen) affiché AVANT la saisie des
                        // notes — même droits que la saisie ; le nom enregistré
                        // alimente la case « Le Directeur » des synthèses et
                        // relevés de notes (module Résultats).
                        r.Put("/api/sessions/{id}/chef-centre", handlers.UpdateChefCentre)
                        // Examens blancs GLOBAUX (« une seule session concerne
                        // tous les centres donc toutes les écoles ») : OUVERTURE
                        // d'un centre d'examen par son chef (choix du centre +
                        // nom du chef commun à toutes les écoles du centre) et
                        // liste des centres ouverts dans la session.
                        r.Post("/api/sessions/{id}/open-center", handlers.OpenExamCenter)
                        r.Get("/api/sessions/{id}/centers", handlers.ListSessionCenters)
                })

                // === Barèmes de notation ===
                r.Get("/api/grade-scales", handlers.ListGradeScales)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleGradeScales, "write"))
                        r.Post("/api/grade-scales", handlers.CreateGradeScale)
                        r.Put("/api/grade-scales/{id}", handlers.UpdateGradeScale)
                        r.Delete("/api/grade-scales/{id}", handlers.DeleteGradeScale)
                })

                // === Module 3 — Traitement mathématique ===
                // Read-only for all authed (RBAC par périmètre dans getSessionForUser)
                r.Get("/api/computation/session/{id}", handlers.GetSessionResults)
                r.Get("/api/computation/student/{id}/annual", handlers.GetStudentAnnualResults)

                // === Palmarès — TOP 10 par niveau (CP1..CM2) et par sexe
                // (FILLES / GARÇONS) après chaque composition / examen blanc
                // (Task 70). Read-only for all authed (RBAC par périmètre
                // dans les handlers — même convention que /api/computation).
                r.Get("/api/computation/palmares/events", handlers.ListPalmaresEvents)
                r.Get("/api/computation/palmares", handlers.GetPalmares)

                // === PDA IEPP — Plan d'Action Pluriannuel (compositions mensuelles
                // + examens blancs CE/CM) ===
                // Reproduction du document officiel « SUIVI DU PLAN D'ACTION
                // PLURIANNUEL DE L'IEPP » : les compositions mensuelles sont dérivées
                // du module Notes (lecture seule), les examens blancs sont saisis
                // manuellement. Lecture : tous les rôles authentifiés (scope par
                // périmètre dans les handlers). Écriture : mêmes droits que la saisie
                // des notes (ModuleGrades — teacher+director+admin+inspector).
                r.Get("/api/pda/exams", handlers.ListPDAExams)
                r.Get("/api/pda/exams/{id}/results", handlers.GetPDAResults)
                r.Get("/api/pda/exams/{id}/remediation", handlers.GetPDARemediation)
                r.Get("/api/pda/exams/{id}/summary", handlers.GetPDASummary)
                r.Get("/api/pda/timeline", handlers.GetPDATimeline)
                // Document réseau « PLAN D'ACTION PLURIANNUEL DE L'IEPP » :
                // toutes les écoles du périmètre pour UNE évaluation
                // (année+numéro+type), groupées par CENTRE D'EXAMEN.
                r.Get("/api/pda/plan-action", handlers.GetPDAPlanAction)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleGrades, "write"))
                        r.Post("/api/pda/exams", handlers.CreatePDAExam)
                        // Rattrapage : abonne les compositions actives non suivies
                        // (sessions créées avant l'auto-abonnement). Idempotent.
                        r.Post("/api/pda/exams/backfill", handlers.BackfillPDAExams)
                        r.Delete("/api/pda/exams/{id}", handlers.DeletePDAExam)
                        r.Post("/api/pda/exams/{id}/results", handlers.SavePDAResults)
                        r.Put("/api/pda/exams/{id}/remediation", handlers.SavePDARemediation)
                })

                // === Module 4 — Bulletins ===
                // Endpoints de génération PDF retirés (le module est passé 100 % sur
                // l'impression A5 côté navigateur — /bulletins + releve-data/computation).
                // L'entité models.ReportCard et la table report_cards sont conservées
                // (données historiques + rollback possible).

                // === Synthèse + Relevé (données JSON pour rendu HTML frontend) ===
                // RBAC : scope vérifié dans le handler (admin = toutes, director = son école, etc.)
                r.Get("/api/reports/synthese-data", handlers.GetSyntheseData)
                // Document « SYNTHÈSE GLOBALE DES COMPOSITIONS » (module Résultats
                // → onglet « Synthèse globale ») : toutes les écoles du périmètre
                // pour UN mois (composition mensuelle) — effectifs, présents,
                // admis G/F/T + taux + moyenne /20 normalisée, groupées par IEP.
                // RBAC : admin = toute la DREN, inspector = son IEP,
                // conseiller = son secteur, director/teacher = leur école
                // (vérifiés dans le handler — même convention que le palmarès).
                r.Get("/api/reports/global-synthese", handlers.GetGlobalSyntheseData)
                r.Get("/api/reports/releve-data", handlers.GetReleveData)
                r.Get("/api/reports/releve-classes", handlers.ListReleveClasses)
                // Document « ÉTAT NOMINATIF DU PERSONNEL » (module Utilisateurs) :
                // école + IEP + agents (dossier personnel) pour une école.
                r.Get("/api/reports/personnel", handlers.GetPersonnelSheet)
                // Documents « LISTE NOMINATIVE DES DIRECTEURS D'ECOLE » et
                // « LISTE NOMINATIVE DES MAITRES DE CM2 » (module Fichier du
                // personnel, Task 74) : entête de l'état nominatif (IEP +
                // année scolaire) + lignes N°/NOM/MATRICULE/DATE DE 1ERE
                // PRISE DE SERVICE/ECOLE/CODE ECOLE/EFFECTIF/EMARGEMENT.
                // RBAC : inspector = son IEP, admin = tout (?iep_id= pour
                // restreindre), conseiller = SON SECTEUR (Task 77 — ?iep_id=
                // ignoré) — périmètre contrôlé dans le handler.
                r.Get("/api/reports/personnel-list", handlers.GetPersonnelList)
                // Document « RESULTATS DE FIN D'ANNEE » (module Résultats → onglet
                // Fin d'année) : élèves d'une classe avec âge, scolarités (1..10),
                // moyennes (compositions / composition de passage / annuelle),
                // décision du conseil des maîtres (A|R|ABD) + tableau récapitulatif
                // Effectif/Admis/Redoublants (calculés) + Exclus/Abandons (manuels).
                r.Get("/api/reports/end-of-year", handlers.GetEndOfYearSheet)

                // === Module 5 — Tableau de bord analytique ===
                r.Get("/api/dashboard", handlers.GetDashboard)

                // Bande « Infos SYGREN » de l'en-tête — téléphone admin +
                // annonces défilantes. Accessible à TOUT utilisateur connecté
                // (aucun module requis — l'en-tête est visible de tous les
                // rôles ; cf. handlers.GetPublicInfos).
                r.Get("/api/public/infos", handlers.GetPublicInfos)

                // === Paramètres système (admin uniquement) ===
                // Anciennement RequireRole(RoleAdmin) → RequireModule("settings", "read"|"write")
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSettings, "read"))
                        r.Get("/api/settings", handlers.ListSettings)
                        r.Get("/api/settings/{key}", handlers.GetSetting)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleSettings, "write"))
                        r.Put("/api/settings/{key}", handlers.UpdateSetting)
                })

                // === Architecture D — Nouveaux modules ===

                // Matrice des permissions (admin only)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModulePermissions, "read"))
                        r.Get("/api/permissions", handlers.ListPermissions)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModulePermissions, "write"))
                        r.Put("/api/permissions", handlers.UpdatePermission)
                })

                // Journal d'audit (admin only, lecture seule)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleAudit, "read"))
                        r.Get("/api/audit-logs", handlers.ListAuditLogs)
                })

                // Gestion admin des comptes (suspend/reactivate)
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersAdmin, "read"))
                        r.Get("/api/users", handlers.ListAllUsers)
                        // CONTRÔLE ADMIN DES MOTS DE PASSE — « faire apparaître
                        // les mots de passe changés par les directeurs et des
                        // adjoints aux directeurs » : mots de passe EN CLAIR du
                        // personnel (copie users.password_visible, cf.
                        // models.User.SetPassword). Super admin seul.
                        r.Get("/api/users/passwords", handlers.ListUserPasswords)
                })
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleUsersAdmin, "write"))
                        r.Post("/api/users/{id}/suspend", handlers.SuspendUser)
                        r.Post("/api/users/{id}/reactivate", handlers.ReactivateUser)
                })

                // === v2 — Portail Parent ===
                // Le parent consulte (et imprime) le bulletin individuel de son
                // enfant par matricule : fin d'année (module Résultats) et
                // périodes (module Bulletins). Accès : parent + admin + inspector
                // (module "parent-portal").
                r.Group(func(r chi.Router) {
                        r.Use(middleware.RequireModule(models.ModuleParentPortal, "read"))
                        r.Get("/api/parent/student", handlers.GetParentStudent)
                        r.Get("/api/parent/end-of-year", handlers.GetParentEndOfYear)
                        r.Get("/api/parent/period-bulletin", handlers.GetParentPeriodBulletin)
                })

                // === Task 84 — Fichiers CM2 par secteur (module Résultats) :
                // notes GÉNÉRÉES depuis le module Évaluations (aucune saisie
                // ici — les directeurs/enseignants notent dans leurs sessions
                // de composition habituelles). Les « sessions » du fichier sont
                // les rounds (année, N°) détectés dans les EvaluationSession
                // éligibles. Lecture seule : personnel (parent refusé) ;
                // périmètre par rôle dans le handler (conseiller = son
                // secteur, director = son école, teacher = ses classes CM2).
                r.Get("/api/cm2/rounds", handlers.ListCm2Rounds)
                r.Get("/api/cm2/files/{year}/{number}", handlers.GetCm2File)
        })

        return r
}

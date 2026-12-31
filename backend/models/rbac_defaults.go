package models

// Architecture D — Default RBAC matrix (v2)
//
// This file defines the default Role seeds and RoleModule matrix.
//
// === v2 (politique d'accès — session 19) ===
//
//   - Enseignant (teacher) : module Élèves (lecture + ÉCRITURE) et saisie
//     des notes dans le module Évaluations. AUCUN accès aux documents
//     imprimables (modules Résultats / Bulletins) ni au module Utilisateurs.
//   - Directeur (director) : Élèves + saisie des notes + CONSULTATION des
//     documents imprimables (Résultats / Bulletins). L'IMPRESSION est
//     verrouillée (frontend : boutons masqués + CSS @media print bloque le
//     document — seul le personnel autorisé imprime).
//   - Admin IEP (inspector) et Super Admin (admin) : TOUT, y compris
//     l'impression des documents.
//   - Parent (NOUVEAU) : Portail Parent uniquement — consultation et
//     impression du bulletin individuel de son enfant (recherche par
//     matricule) dans les modules Résultats (fin d'année) et Bulletins
//     (bulletins de période).
//
// === v3 (session 20 — modifications du personnel par l'école) ===
//
//   - Directeur : écriture sur Utilisateurs · Directeurs — il modifie SON
//     PROPRE compte (le handler borne le champ d'action : ni réaffectation
//     d'école, ni changement de statut, pas de suppression de compte) ;
//   - Adjoint(e) au directeur (teacher) : écriture sur Utilisateurs ·
//     Adjoints (SA PROPRE fiche uniquement) et sur Utilisateurs · Directeurs
//     (LE directeur de SON école — identité/contacts/dossier ; mot de passe
//     du directeur, réaffectation d'école, statut et suppression exclus) ;
//   - Admin IEP : écriture sur Utilisateurs · Directeurs conservée (v3) ;
//   - Super Admin : écriture sur le Tableau de bord conservée
//     (personnalisation runtime v2 préservée dans les défauts v3).
//
// Les garde-fous fins (auto-réaffectation, auto-désactivation, suppression
// de son propre compte…) sont appliqués dans les HANDLERS (directors.go /
// teachers.go) — la matrice, elle, reste binaire lecture/écriture.
//
// === v4 (correction — périmètre strictement personnel) ===
//
//   - Chacun ne gère que SON PROPRE compte : le directeur modifie son
//     compte directeur (ListDirectors le limite déjà à sa seule fiche) et
//     l'adjoint(e) sa fiche adjoint — JAMAIS le compte d'un autre.
//   - L'adjoint(e) au directeur n'accède PLUS aux comptes directeurs
//     (v3 retiré) : users.directors lui est fermé en lecture comme en
//     écriture, et les handlers renvoient un 403 explicite par précaution
//     (défense en profondeur, la matrice étant modifiable à chaud).
//
// === v6 (session 34 — consultation des documents du secteur) ===
//
//   - Conseiller : lecture (CONSULTATION) des documents officiels des
//     écoles de SON secteur — modules Résultats (reports) et Bulletins
//     (report-cards). L'IMPRESSION reste verrouillée (print-guard.tsx :
//     zone « Imprimer / PDF » grisée + blocage @media print) — seuls
//     l'Admin IEP et le Super Admin impriment. Le périmètre SECTORIEL
//     est appliqué dans les HANDLERS (schools/sessions/classes/computation/
//     synthese/end_of_year/personnel/students/pda) ET dans le middleware
//     ConseillerScope (liste blanche des routes de consultation).
//
// === v7 (session 41 — la main TOTALE au Super Admin) ===
//
//   - Demande utilisateur : « il faut donner la main au super admin pour
//     toutes modifications des données ». Le Super Admin obtient lecture
//     + ÉCRITURE sur TOUS les modules de données (y compris le journal
//     d'audit, sans route d'écriture de toute façon) — seule la vue
//     personnelle du conseiller (users.conseiller, module de NAVIGATION
//     et non de données) lui reste fermée pour ne pas polluer sa nav.
//   - GARANTIE STRUCTURELLE : IsIrreducible renvoie true pour le Super
//     Admin sur tous ces modules — la matrice ne peut PLUS jamais lui
//     retirer la main (même via l'UI Permissions, la ligne Super Admin
//     est verrouillée lecture+écriture partout).
//
// === v8 (session 40 — le conseiller CORRIGE les inscriptions de son secteur) ===
//
//   Demande utilisateur : « je n'arrive pas à faire des corrections sur des
//   erreurs faites par les directeurs et leurs adjoints. exemple sur des
//   inscriptions ». Depuis la v6 le conseiller CONSULTE les documents
//   officiels de son secteur (synthèses, relevés, bulletins…) — il y voit
//   des erreurs de saisie (nom, prénoms, naissance, classe d'inscription…)
//   sans aucun moyen de les corriger : le module Élèves lui était fermé
//   (matrice false/false + middleware ConseillerScope). Le conseiller
//   obtient désormais lecture + ÉCRITURE sur le module Élèves, bornée par
//   le PÉRIMÈTRE SECTORIEL appliqué dans les HANDLERS :
//
//   - ListStudents : élèves des écoles de SON secteur (sous-requête) ;
//   - UpdateStudent : l'élève ET la classe cible doivent appartenir à son
//     secteur (la CORRECTION peut inclure le déplacement d'un élève vers
//     la bonne classe et la rectification du matricule) ;
//   - CreateStudent / BulkCreateStudents / DeleteStudent : 403 explicite —
//     la CORRECTION n'inclut ni l'inscription ni la suppression (défense
//     en profondeur, la matrice restant binaire) ;
//   - middleware ConseillerScope : liste blanche étendue à /api/students.
//
//   Les autres modules de données restent fermés au conseiller (matrice
//   v6 inchangée pour classes/sessions/grades : lecture seule ou rien).
//
// La matrice MIRRORS the RequireModule(...) calls in router.go. After seed,
// every dynamic permission check returns the intended result. The super
// admin can then edit the matrix via the /api/permissions UI.
// Migration : la constante RbacMatrixVersion + le setting "rbac.matrix_version"
// (voir database/seedRBAC) permettent d'appliquer la matrice à une base
// EXISTANTE sans écraser d'éventuelles personnalisations ultérieures.

// === Module keys (mirror the router's RequireModule groups) ===
const (
	ModuleDashboard       = "dashboard"        // any authed — no writes
	ModuleIEP             = "iep"              // admin+inspector
	ModuleSchools         = "schools"          // write: admin+inspector
	ModuleClasses         = "classes"          // write: admin+inspector+director
	ModuleStudents        = "students"         // v2 write: admin+inspector+director+TEACHER — v8: conseiller (correction sectorielle, handlers)
	ModuleUsersTeachers   = "users.teachers"   // write: admin+inspector+director+teacher(self, v3)
	ModuleUsersDirectors  = "users.directors"  // write: admin+inspector+director(self) — v4 : l'adjoint n'y accède pas
	ModuleUsersInspectors = "users.inspectors" // write+read: admin only
	ModuleUsersParents    = "users.parents"    // v2 NEW — CRUD comptes parents: admin+inspector
	ModuleSubjects        = "subjects"         // write: admin+inspector+director
	ModuleSessions        = "sessions"         // write: admin+inspector+director
	ModuleGrades          = "grades"           // write: teacher+director+admin+inspector
	ModuleGradeScales     = "grade-scales"     // write: admin+inspector
	ModuleReportCards     = "report-cards"     // v2 read: admin+inspector+DIRECTOR (impression: admin+inspector)
	ModuleReports         = "reports"          // v2 read: admin+inspector+DIRECTOR (impression: admin+inspector)
	ModuleSettings        = "settings"         // write+read: admin only
	ModuleResetRequests   = "reset-requests"   // write+read: admin only
	// Architecture D — NEW modules
	ModulePermissions = "permissions" // NEW — admin only
	ModuleAudit       = "audit"       // NEW — admin only
	ModuleUsersAdmin  = "users-admin" // NEW — suspend/reactivate, admin only
	// v2 — Portail Parent
	ModuleParentPortal = "parent-portal" // v2 NEW — consultation + impression bulletin individuel: parent (+admin+inspector)
	// v5 (session 26) — Secteurs d'écoles & Conseillers
	ModuleUsersConseillers = "users.conseillers" // CRUD comptes conseillers: admin+inspector
	ModuleUsersConseiller  = "users.conseiller"  // vue « Mon Secteur » du conseiller (périmètre strict)
	// Task 55 — Fichier du personnel (fichier Excel à compléter)
	ModuleStaffData = "staff-data" // CRUD du fichier du personnel: admin+inspector
)

// RbacMatrixVersion — version de la matrice par défaut (voir seedRBAC).
// Incrémenter à chaque changement de politique pour que les bases existantes
// soient re-synchronisées au démarrage.
// v7 : la main TOTALE au Super Admin — lecture + écriture sur TOUS les
// modules de données, irréductible (session 41).
// v8 : le conseiller obtient lecture + écriture sur le module Élèves
// (correction des inscriptions de son secteur — périmètre dans les
// handlers).
const RbacMatrixVersion = 8

// RbacMatrixVersionKey — clé du setting stockant la version appliquée.
const RbacMatrixVersionKey = "rbac.matrix_version"

// AllModuleKeys returns the list of all module keys for the matrix.
// Used by the seed to populate every (role × module) cell.
func AllModuleKeys() []string {
	return []string{
		ModuleDashboard, ModuleIEP, ModuleSchools, ModuleClasses,
		ModuleStudents, ModuleUsersTeachers, ModuleUsersDirectors, ModuleUsersInspectors,
		ModuleUsersParents, ModuleSubjects, ModuleSessions, ModuleGrades, ModuleGradeScales,
		ModuleReportCards, ModuleReports, ModuleSettings, ModuleResetRequests,
		// Architecture D — NEW
		ModulePermissions, ModuleAudit, ModuleUsersAdmin,
		// v2
		ModuleParentPortal,
		// v5 (session 26) — Secteurs d'écoles & Conseillers
		ModuleUsersConseillers, ModuleUsersConseiller,
		// Task 55 — Fichier du personnel
		ModuleStaffData,
	}
}

// ModuleMeta describes a module for UI display.
type ModuleMeta struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	IconHint    string `json:"icon_hint"` // for frontend; the frontend maps icons by key
}

// AllModuleMetas returns metadata for each module (used by /api/permissions).
func AllModuleMetas() []ModuleMeta {
	return []ModuleMeta{
		{Key: ModuleDashboard, Label: "Tableau de bord", Description: "Indicateurs et statistiques agrégées", IconHint: "LayoutDashboard"},
		{Key: ModuleIEP, Label: "Inspections (IEP)", Description: "Circonscriptions et inspecteurs titulaires", IconHint: "BarChart3"},
		{Key: ModuleSchools, Label: "Écoles", Description: "CRUD des établissements", IconHint: "School"},
		{Key: ModuleClasses, Label: "Classes", Description: "CP1-CM2 par école (soft-delete)", IconHint: "Layers"},
		{Key: ModuleStudents, Label: "Élèves", Description: "CRUD élèves + import Excel", IconHint: "Users"},
		{Key: ModuleUsersTeachers, Label: "Utilisateurs · Adjoint(e)s au directeur", Description: "CRUD adjoint(e)s au directeur", IconHint: "GraduationCap"},
		{Key: ModuleUsersDirectors, Label: "Utilisateurs · Directeurs", Description: "CRUD directeurs (1 actif/école)", IconHint: "UserCog"},
		{Key: ModuleUsersInspectors, Label: "Utilisateurs · Admins IEP", Description: "CRUD admins IEP (super admin seul)", IconHint: "ShieldCheck"},
		{Key: ModuleUsersParents, Label: "Utilisateurs · Parents", Description: "CRUD comptes parents (portail bulletin individuel)", IconHint: "UserRound"},
		{Key: ModuleSubjects, Label: "Matières", Description: "CRUD matières + niveaux (CP/CE/CM)", IconHint: "BookOpen"},
		{Key: ModuleSessions, Label: "Sessions d'évaluation", Description: "CRUD + cycle de vie (draft→open→validated→archived)", IconHint: "CalendarDays"},
		{Key: ModuleGrades, Label: "Saisie des notes", Description: "Upsert/bulk/delete (autosave 800ms)", IconHint: "Pencil"},
		{Key: ModuleGradeScales, Label: "Barèmes de notation", Description: "CRUD barèmes (CP/10, CE/30, CM/50)", IconHint: "Ruler"},
		{Key: ModuleReportCards, Label: "Bulletins", Description: "Bulletins individuels de période (impression réservée)", IconHint: "FileText"},
		{Key: ModuleReports, Label: "Résultats", Description: "Documents officiels (impression réservée)", IconHint: "FileBarChart"},
		{Key: ModuleSettings, Label: "Paramètres système", Description: "Configuration générale (irréductible admin)", IconHint: "Settings"},
		{Key: ModuleResetRequests, Label: "Demandes reset password", Description: "Validation admin des demandes de reset", IconHint: "KeyRound"},
		// Architecture D — NEW
		{Key: ModulePermissions, Label: "Permissions (matrice RBAC)", Description: "Édition dynamique des permissions rôle × module", IconHint: "ShieldCheck"},
		{Key: ModuleAudit, Label: "Journal d'audit", Description: "Trace des actions sensibles", IconHint: "History"},
		{Key: ModuleUsersAdmin, Label: "Suspension/Réactivation", Description: "Gestion fine des statuts de comptes", IconHint: "UserX"},
		// v2
		{Key: ModuleParentPortal, Label: "Portail Parent", Description: "Consultation + impression du bulletin individuel de l'enfant (par matricule)", IconHint: "Home"},
		// v5 (session 26) — Secteurs d'écoles & Conseillers
		{Key: ModuleUsersConseillers, Label: "Utilisateurs · Conseillers", Description: "CRUD des comptes conseillers pédagogiques", IconHint: "UsersRound"},
		{Key: ModuleUsersConseiller, Label: "Mon Secteur", Description: "Vue conseiller — directeurs et adjoints au directeur des écoles de son secteur", IconHint: "Network"},
		// Task 55 — Fichier du personnel
		{Key: ModuleStaffData, Label: "Fichier du personnel", Description: "Fichier Excel du personnel à compléter — secteur, identité, catégorie, matricule, entrée FP, ancienneté, cours, fonction, contact, effectif", IconHint: "IdCard"},
	}
}

// === Default roles (5 system roles, immutable via UI) ===
type DefaultRoleSeed struct {
	Name        string
	Label       string
	Description string
	IsSystem    bool
	SortOrder   int
}

func DefaultRoles() []DefaultRoleSeed {
	return []DefaultRoleSeed{
		{Name: RoleAdmin, Label: "Super Admin", Description: "Contrôle total du système (irréductible)", IsSystem: true, SortOrder: 1},
		{Name: RoleInspector, Label: "Admin IEP", Description: "Fonctionnaire de l'IEP — gestion multi-écoles (sauf paramètres généraux)", IsSystem: true, SortOrder: 2},
		{Name: RoleDirector, Label: "Directeur", Description: "Directeur d'école — gestion de son établissement (documents consultables, impression verrouillée)", IsSystem: true, SortOrder: 3},
		{Name: RoleTeacher, Label: "Adjoint(e) au directeur", Description: "Adjoint(e) au directeur — module Élèves et saisie des notes de sa classe", IsSystem: true, SortOrder: 4},
		// v2 — Portail Parent
		{Name: RoleParent, Label: "Parent", Description: "Parent — consultation et impression du bulletin individuel de son enfant (par matricule)", IsSystem: true, SortOrder: 5},
		// v5 (session 26) — Conseiller pédagogique
		{Name: RoleConseiller, Label: "Conseiller", Description: "Conseiller pédagogique — suivi des écoles de son secteur : voit uniquement leurs directeurs et adjoints au directeur", IsSystem: true, SortOrder: 6},
	}
}

// === Default permission matrix (v3) ===
// (role_name, module_key, can_read, can_write).
// Read  = can see in nav + can call GET (where the route uses RequireModule("X", "read"))
// Write = can call POST/PUT/DELETE (where the route uses RequireModule("X", "write"))
type DefaultRoleModuleSeed struct {
	RoleName string
	Module   string
	CanRead  bool
	CanWrite bool
}

func DefaultRoleModules() []DefaultRoleModuleSeed {
	all := []string{RoleAdmin, RoleInspector, RoleDirector, RoleTeacher, RoleParent,
		RoleConseiller}
	var out []DefaultRoleModuleSeed

	// Pré-allouer TOUTES les cellules (rôle × module) à false/false —
	// aucun accès par défaut (le parent n'a QUE le portail parent).
	for _, mod := range AllModuleKeys() {
		for _, r := range all {
			out = append(out, DefaultRoleModuleSeed{RoleName: r, Module: mod, CanRead: false, CanWrite: false})
		}
	}

	// --- Lecture commune aux 4 rôles "internes" (admin, inspector, director,
	// teacher) — le PARENT n'y accède PAS (portail parent uniquement) ---
	internal := []string{RoleAdmin, RoleInspector, RoleDirector, RoleTeacher}
	readableForInternal := []string{
		ModuleDashboard, ModuleClasses, ModuleStudents, ModuleSubjects,
		ModuleSessions, ModuleGrades,
	}
	for _, mod := range readableForInternal {
		for _, r := range internal {
			out = setDefault(out, r, mod, true, false)
		}
	}
	// v3 — Super Admin : écriture sur le Tableau de bord (personnalisation
	// runtime constatée en production, préservée dans les défauts v3 pour
	// que la re-synchronisation v3 ne l'écrase pas).
	out = setDefault(out, RoleAdmin, ModuleDashboard, true, true)

	// Classes : ÉCRITURE admin + inspector + director (inchangé).
	out = setDefault(out, RoleAdmin, ModuleClasses, true, true)
	out = setDefault(out, RoleInspector, ModuleClasses, true, true)
	out = setDefault(out, RoleDirector, ModuleClasses, true, true)
	// Élèves : ÉCRITURE admin + inspector + director + ENSEIGNANT (v2 — les
	// enseignants travaillent dans le module Élèves).
	out = setDefault(out, RoleAdmin, ModuleStudents, true, true)
	out = setDefault(out, RoleInspector, ModuleStudents, true, true)
	out = setDefault(out, RoleDirector, ModuleStudents, true, true)
	out = setDefault(out, RoleTeacher, ModuleStudents, true, true)

	// Saisie des notes : teacher + director + admin + inspector (inchangé).
	out = setDefault(out, RoleTeacher, ModuleGrades, true, true)
	out = setDefault(out, RoleDirector, ModuleGrades, true, true)
	out = setDefault(out, RoleAdmin, ModuleGrades, true, true)
	out = setDefault(out, RoleInspector, ModuleGrades, true, true)

	// --- Admin IEP + Super Admin ---
	out = setDefault(out, RoleAdmin, ModuleIEP, true, true)
	out = setDefault(out, RoleInspector, ModuleIEP, true, true)
	out = setDefault(out, RoleAdmin, ModuleSchools, true, true)
	out = setDefault(out, RoleInspector, ModuleSchools, true, true)
	out = setDefault(out, RoleAdmin, ModuleUsersTeachers, true, true)
	out = setDefault(out, RoleInspector, ModuleUsersTeachers, true, true)
	out = setDefault(out, RoleDirector, ModuleUsersTeachers, true, true)
	// v3 — l'adjoint(e) au directeur modifie SA PROPRE fiche (le handler
	// ListTeachers limite déjà la lecture à sa propre fiche ; le handler
	// UpdateTeacher borne l'écriture au même périmètre).
	out = setDefault(out, RoleTeacher, ModuleUsersTeachers, true, true)
	// Utilisateurs · Directeurs — v4 : écriture admin + inspector
	// (gestion IEP) + director (SON PROPRE compte uniquement, borne par
	// UpdateDirector). L'adjoint(e) au directeur n'y accède PAS (ni
	// lecture ni écriture — cellule false/false pré-allouée) ; les
	// handlers ListDirectors/UpdateDirector/DeleteDirector renvoient un
	// 403 explicite au rôle teacher (défense en profondeur).
	out = setDefault(out, RoleAdmin, ModuleUsersDirectors, true, true)
	out = setDefault(out, RoleInspector, ModuleUsersDirectors, true, true)
	out = setDefault(out, RoleDirector, ModuleUsersDirectors, true, true)
	// Utilisateurs · Admins IEP : Super Admin seul (irréductible).
	out = setDefault(out, RoleAdmin, ModuleUsersInspectors, true, true)
	// v2 — Utilisateurs · Parents : admin + inspector (les parents ne sont
	// pas rattachés à une école → pas de gestion par le directeur).
	out = setDefault(out, RoleAdmin, ModuleUsersParents, true, true)
	out = setDefault(out, RoleInspector, ModuleUsersParents, true, true)

	out = setDefault(out, RoleAdmin, ModuleSubjects, true, true)
	out = setDefault(out, RoleInspector, ModuleSubjects, true, true)
	out = setDefault(out, RoleDirector, ModuleSubjects, true, true)
	out = setDefault(out, RoleAdmin, ModuleSessions, true, true)
	out = setDefault(out, RoleInspector, ModuleSessions, true, true)
	out = setDefault(out, RoleDirector, ModuleSessions, true, true)
	out = setDefault(out, RoleAdmin, ModuleGradeScales, true, true)
	out = setDefault(out, RoleInspector, ModuleGradeScales, true, true)

	// --- Documents imprimables (v2 — IMPRESSION VERROUILLÉE) ---
	// Lecture (consultation à l'écran) : admin + inspector + DIRECTOR.
	// L'enseignant n'a AUCUN accès (ni consultation ni impression).
	// L'impression est bloquée côté FRONTEND pour le directeur
	// (bouton masqué + @media print) ; l'Admin IEP et le Super Admin
	// impriment librement.
	out = setDefault(out, RoleAdmin, ModuleReports, true, true)
	out = setDefault(out, RoleInspector, ModuleReports, true, true)
	out = setDefault(out, RoleDirector, ModuleReports, true, false)
	out = setDefault(out, RoleAdmin, ModuleReportCards, true, true)
	out = setDefault(out, RoleInspector, ModuleReportCards, true, true)
	out = setDefault(out, RoleDirector, ModuleReportCards, true, false)

	// --- Modules Super Admin (irréductibles) ---
	out = setDefault(out, RoleAdmin, ModuleSettings, true, true)
	out = setDefault(out, RoleAdmin, ModuleResetRequests, true, true)
	out = setDefault(out, RoleAdmin, ModulePermissions, true, true)
	out = setDefault(out, RoleAdmin, ModuleAudit, true, false)
	out = setDefault(out, RoleAdmin, ModuleUsersAdmin, true, true)

	// --- v2 — Portail Parent ---
	// Le PARENT consulte et imprime le bulletin individuel de son enfant.
	// Admin + Inspector accèdent aussi au portail (assistance).
	out = setDefault(out, RoleParent, ModuleParentPortal, true, false)
	out = setDefault(out, RoleAdmin, ModuleParentPortal, true, true)
	out = setDefault(out, RoleInspector, ModuleParentPortal, true, true)

	// --- v5 (session 26) — Secteurs d'écoles & Conseillers ---
	// Le CONSEILLER accède à sa vue « Mon Secteur » (directeurs et
	// adjoints au directeur des écoles de son secteur) : aucun module de
	// gestion de comptes (demande utilisateur : « ces conseillers
	// pourront voir seulement leurs directeurs et leurs adjoints aux
	// directeurs »).
	out = setDefault(out, RoleConseiller, ModuleUsersConseiller, true, false)
	// --- v6 (session 34) — Documents du secteur : CONSULTATION seule ---
	// Le conseiller consulte les documents officiels (synthèses, relevés,
	// résultats de fin d'année, bulletins A5, plan d'action) des écoles
	// de SON secteur (périmètre appliqué dans les handlers + middleware
	// ConseillerScope). L'impression reste verrouillée (print-guard).
	out = setDefault(out, RoleConseiller, ModuleReports, true, false)
	out = setDefault(out, RoleConseiller, ModuleReportCards, true, false)
	// --- v8 (session 40) — CORRECTION des inscriptions de son secteur ---
	// Demande : « je n'arrive pas à faire des corrections sur des erreurs
	// faites par les directeurs et leurs adjoints. exemple sur des
	// inscriptions ». Le conseiller voit les erreurs dans les documents
	// (v6) sans pouvoir les corriger : il obtient lecture + écriture sur
	// le module Élèves. Le PÉRIMÈTRE SECTORIEL est appliqué dans les
	// handlers (ListStudents sous-requête secteur ; UpdateStudent exige
	// élève ET classe cible de son secteur) et la CORRECTION ne couvre
	// NI création NI suppression (403 explicites dans les handlers —
	// CreateStudent / BulkCreateStudents / DeleteStudent). Le middleware
	// ConseillerScope liste /api/students (défense en profondeur).
	out = setDefault(out, RoleConseiller, ModuleStudents, true, true)
	// CRUD des comptes conseillers (Utilisateurs > onglet Conseillers) :
	// admin + inspector. L'affectation des conseillers AUX secteurs passe
	// par le module Écoles > SECTEURS D'ECOLES (schools write, comme les
	// centres d'examen).
	out = setDefault(out, RoleAdmin, ModuleUsersConseillers, true, true)
	out = setDefault(out, RoleInspector, ModuleUsersConseillers, true, true)

	// --- Task 55 — Fichier du personnel (fichier Excel à compléter) ---
	// Fichier administratif tenu par l'IEP : lecture + écriture pour
	// l'Admin IEP (le Super Admin a la main totale via la boucle v7
	// ci-dessous). Le directeur n'y a pas accès : il dispose déjà de
	// l'État nominatif de SON école (module Résultats).
	out = setDefault(out, RoleInspector, ModuleStaffData, true, true)

	// --- v7 (session 41) — LA MAIN TOTALE AU SUPER ADMIN ---
	// Demande : « il faut donner la main au super admin pour toutes
	// modifications des données ». Boucle finale : lecture + ÉCRITURE
	// sur TOUS les modules de données. Seule exception : users.conseiller
	// (vue personnelle « Mon Secteur » du conseiller — module de
	// navigation, aucune donnée de modification derrière ; conservé
	// false/false pour que l'item n'apparaisse pas dans la nav admin).
	// IsIrreducible (ci-dessous) verrouille structurellement ces
	// cellules : aucune édition de la matrice ne peut retirer la main
	// au Super Admin.
	for _, mod := range AllModuleKeys() {
		if mod == ModuleUsersConseiller {
			continue
		}
		out = setDefault(out, RoleAdmin, mod, true, true)
	}

	return out
}

// setDefault finds the (role, module) cell and updates CanRead/CanWrite.
// If the cell doesn't exist (shouldn't happen due to pre-allocation), it appends.
func setDefault(slice []DefaultRoleModuleSeed, roleName, module string, canRead, canWrite bool) []DefaultRoleModuleSeed {
	for i, e := range slice {
		if e.RoleName == roleName && e.Module == module {
			slice[i].CanRead = canRead
			slice[i].CanWrite = canWrite
			return slice
		}
	}
	return append(slice, DefaultRoleModuleSeed{RoleName: roleName, Module: module, CanRead: canRead, CanWrite: canWrite})
}

// === Irreducible permissions ===
// These (role × module) pairs cannot be revoked via the UI even by the super admin.
// Prevents self-lockout and ensures audit trail integrity.
// The middleware asserts these are always true regardless of DB state.
//
// v7 (session 41) — le Super Admin garde la main sur TOUTES les données,
// par construction : tous ses modules de données sont irréductibles
// (lecture + écriture forcées dans le cache rbac, cellules verrouillées
// dans l'UI Permissions). Seule exception : users.conseiller (vue
// personnelle du conseiller, non irréductible — pas une donnée).
func IsIrreducible(roleName, module string) bool {
	switch roleName {
	case RoleAdmin:
		return module != ModuleUsersConseiller
	case RoleCenterPresident:
		// Examens blancs par centre — le président de centre saisit (et
		// corrige/efface) les notes d'examen blanc des écoles de SON centre
		// tant que la session est ouverte : la route d'écriture des notes
		// est protégée par RequireModule(grades, write) que le président
		// n'a pas dans la matrice (rôle technique hors UI Permissions).
		// Le PÉRIMÈTRE reste garanti par les handlers : getSessionForUser
		// vérifie session exam_blanc ∈ écoles de SON centre + groupe
		// (année, numéro) de SON code, et le statut open de la session.
		return module == ModuleGrades
	}
	return false
}

// AdminIEPServices lists the suggested services for the Admin IEP "service" field.
// Free-text input, but the UI shows these as datalist suggestions.
func AdminIEPServices() []string {
	return []string{
		"Service Examen & Concours",
		"Service Statistique",
		"Service Pédagogique",
		"Service Administration Générale",
		"Service Affaires Sociales",
	}
}

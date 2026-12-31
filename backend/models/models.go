package models

import (
        "time"

        "github.com/google/uuid"
        "gorm.io/gorm"

        "sygren-api/utils"
)

// Role constants for RBAC
const (
        RoleTeacher   = "teacher"
        RoleDirector  = "director"
        RoleInspector = "inspector"
        RoleAdmin     = "admin"
        // v2 — Portail Parent : consultation + impression du bulletin
        // individuel de l'enfant (recherche par matricule).
        RoleParent = "parent"
        // v5 (session 26) — CONSEILLER pédagogique : suit les écoles de SON
        // secteur (module Écoles > SECTEURS D'ECOLES) — voit uniquement les
        // directeurs et les adjoints au directeur des écoles de son secteur.
        RoleConseiller = "conseiller"
        // Examens blancs par CENTRE — identités SANS compte users (token
        // seul, l'Auth ne consulte pas users) :
        //   - exam_admin : accès à l'écran de gestion « Centres d'examens »
        //     via le code d'accès maître 0011 (génération des codes des
        //     présidents) — pilule insérée ENTRE Admin et Directeur ;
        //   - center_president : président d'un centre d'examen — saisit les
        //     notes d'examen blanc des écoles de SON centre avec le code
        //     généré pour lui. Validité : tant que la session d'examen blanc
        //     est ouverte ; dès la clôture, le code n'est plus valable
        //     (contrôle serveur au login comme à chaque écriture de notes).
        RoleExamAdmin       = "exam_admin"
        RoleCenterPresident = "center_president"
)

// AllRoles returns the list of valid roles (used by RBAC middleware)
func AllRoles() []string {
        return []string{RoleTeacher, RoleDirector, RoleInspector, RoleAdmin, RoleParent,
                RoleConseiller}
}

// === User ===
// Base authentication entity. Login via phone OR email (cahier des charges §4.1).
type User struct {
        ID       string  `gorm:"primaryKey;type:text" json:"id"`
        Phone    *string `gorm:"uniqueIndex;type:text" json:"phone,omitempty"`
        Email    *string `gorm:"uniqueIndex;type:text" json:"email,omitempty"`
        Password string  `gorm:"type:text" json:"-"` // bcrypt hash, never serialized
        FullName string  `gorm:"type:text" json:"full_name"`
        Role     string  `gorm:"type:text;index" json:"role"`
        IEPID    *string `gorm:"type:text" json:"iep_id,omitempty"`    // inspecteur / admin scope
        SchoolID *string `gorm:"type:text" json:"school_id,omitempty"` // directeur / teacher scope
        // v5 (session 26) — Secteur d'écoles du CONSEILLER (affectation via
        // PUT /api/sectors/{id}/conseillers). NULL pour tous les autres rôles
        // (le directeur / l'adjoint sont rattachés à une école via SchoolID).
        SectorID *string `gorm:"type:text" json:"sector_id,omitempty"` // conseiller : son secteur
        // === Chef de centre — Examens blancs ===
        // Désignation administrative : l'utilisateur (typiquement un directeur)
        // nommé CHEF DE CENTRE d'un centre d'examen (table exam_centers). Un
        // utilisateur avec un centre affecté ne voit dans les FICHIERS CM2 que
        // les écoles de SON centre (« le chef de centre voit uniquement son
        // centre »). NULL = périmètre standard du rôle.
        ExamCenterID *string `gorm:"type:text" json:"exam_center_id,omitempty"`
        Active             bool    `gorm:"default:true" json:"active"`
        MustChangePassword bool    `gorm:"default:false" json:"must_change_password"` // temp password → user must change on first login
        Service            string  `gorm:"type:text" json:"service,omitempty"`        // service au sein de l'IEP (ex: "Examen & Concours", "Statistique") — pour les Admins IEP
        // v2 — Portail Parent : matricule de l'enfant (pré-remplit la
        // recherche du portail ; le parent peut toujours saisir un autre
        // matricule — convention « le parent avec le matricule de son enfant »).
        ChildMatricule *string `gorm:"type:text" json:"child_matricule,omitempty"`
        // === Dossier personnel (module Utilisateurs) ===
        // Champs administratifs du document officiel « ÉTAT NOMINATIF DU
        // PERSONNEL » (une ligne = un agent : directeur ou enseignant).
        // Tous optionnels (les comptes créés avant ce dossier restent valides).
        Matricule     *string    `gorm:"type:text" json:"matricule,omitempty"`
        Sexe          *string    `gorm:"type:text" json:"sexe,omitempty"` // F | G (« N.B : écrire le nom des femmes en rouge »)
        DateNaissance *time.Time `json:"date_naissance,omitempty"`        // « Date et lieu de naissance »
        LieuNaissance *string    `gorm:"type:text" json:"lieu_naissance,omitempty"`
        Categorie     *string    `gorm:"type:text" json:"categorie,omitempty"` // IO | IA | IS | IAS
        ClasseGrade   *int       `json:"classe_grade,omitempty"`               // classe administrative 1..4
        Echelon       *int       `json:"echelon,omitempty"`                    // échelon 1..4
        DateEntreeFP  *time.Time `json:"date_entree_fp,omitempty"`             // date d'entrée à la Fonction Publique
        Fonction      *string    `gorm:"type:text" json:"fonction,omitempty"`  // DIRECTEUR | ADJOINT(E)
        // Cours tenu — plage « COURS » du dossier personnel (bande
        // déroulante PS | MS | GS | CP1 | CP2 | CE1 | CE2 | CM1 | CM2 |
        // RPL | MAC).
        // Optionnel : un agent sans affectation (adjoint, directeur non
        // titulaire) reste NULL ; alimente la colonne COURS de l'état
        // nominatif en PRIORITÉ sur la classe affectée (voir
        // handlers/personnel.go).
        Cours          *string    `gorm:"type:text" json:"cours,omitempty"`
        DateEntreeDREN *time.Time `json:"date_entree_dren,omitempty"` // entrée DREN
        DateEntreeIEP  *time.Time `json:"date_entree_iep,omitempty"`  // entrée IEP
        // Date d'ARRIVÉE AU POSTE — distincte des entrées F.P / DREN / IEP
        // (demande utilisateur) : jour d'arrivée sur le poste actuel (école),
        // colonne « Arrivée au poste » de l'État nominatif.
        DateArriveePoste *time.Time `json:"date_arrivee_poste,omitempty"`
        EffectifF        *int       `json:"effectif_f,omitempty"`   // effectif du cours tenu — Filles
        EffectifG        *int       `json:"effectif_g,omitempty"`   // effectif du cours tenu — Garçons
        EffectifT        *int       `json:"effectif_t,omitempty"`   // effectif du cours tenu — Total
        RedoublantF      *int       `json:"redoublant_f,omitempty"` // redoublants — Filles
        RedoublantG      *int       `json:"redoublant_g,omitempty"` // redoublants — Garçons
        RedoublantT      *int       `json:"redoublant_t,omitempty"` // redoublants — Total
        // CONTRÔLE ADMIN DES MOTS DE PASSE (demande utilisateur : « désormais
        // faire apparaître les mots de passe changés par les directeurs et des
        // adjoints aux directeurs pour mieux contrôler leur travail ») —
        // PasswordVisible : copie EN CLAIR du mot de passe courant, maintenue
        // automatiquement à CHAQUE définition du mot de passe (création —
        // standard téléphone, changement volontaire « Modifier votre mot de
        // passe », réinitialisation admin / lien) via User.SetPassword.
        // JAMAIS sérialisé ici (json:"-") : exposé UNIQUEMENT par
        // GET /api/users/passwords (module users-admin — super admin seul),
        // voir handlers/user_passwords.go. PasswordChangedAt : date de la
        // dernière définition du mot de passe (NULL = initial antérieur à
        // cette fonctionnalité, la copie est alors remplie par le backfill
        // pour les comptes au standard téléphone).
        PasswordVisible   *string    `gorm:"type:text" json:"-"`
        PasswordChangedAt *time.Time `json:"-"`
        // Architecture D — Suspension (Palier 1)
        SuspendedAt     *time.Time     `gorm:"index" json:"suspended_at,omitempty"`
        SuspendedByID   *string        `gorm:"type:text;index" json:"suspended_by_id,omitempty"`
        SuspendedReason string         `gorm:"type:text" json:"suspended_reason,omitempty"`
        CreatedAt       time.Time      `json:"created_at"`
        UpdatedAt       time.Time      `json:"updated_at"`
        DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
}

// BeforeCreate generates a UUID for new users.
func (u *User) BeforeCreate(tx *gorm.DB) error {
        if u.ID == "" {
                u.ID = uuid.NewString()
        }
        return nil
}

// SetPassword définit le hash bcrypt ET la copie en clair de contrôle
// (PasswordVisible + PasswordChangedAt). À utiliser à CHAQUE définition
// d'un mot de passe — création, changement volontaire, réinitialisation —
// car le contrôle admin (« faire apparaître les mots de passe changés par
// les directeurs et les adjoints ») repose sur cette copie.
func (u *User) SetPassword(plain string) error {
        hash, err := utils.HashPassword(plain)
        if err != nil {
                return err
        }
        u.Password = hash
        p := plain
        u.PasswordVisible = &p
        now := time.Now()
        u.PasswordChangedAt = &now
        return nil
}

// === IEP — Inspection de l'Enseignement Primaire ===
// Représente une circonscription (Inspection) et son titulaire.
// Les informations de l'inspecteur (nom, contact, BP) sont utilisées pour
// remplir automatiquement le document de synthèse des résultats (signatures,
// en-tête "BP : ... / Tel : ..."). Évite de les ressaisir à chaque impression.
type IEP struct {
        ID             string    `gorm:"primaryKey;type:text" json:"id"`
        Name           string    `gorm:"type:text" json:"name"`
        Region         string    `gorm:"type:text" json:"region"`
        InspectorName  string    `gorm:"type:text" json:"inspector_name"`  // Nom + prénom de l'inspecteur titulaire
        InspectorEmail string    `gorm:"type:text" json:"inspector_email"` // Courriel officiel
        InspectorPhone string    `gorm:"type:text" json:"inspector_phone"` // Téléphone officiel
        BP             string    `gorm:"type:text" json:"bp"`              // Boîte postale de l'IEP
        CreatedAt      time.Time `json:"created_at"`
}

func (i *IEP) BeforeCreate(tx *gorm.DB) error {
        if i.ID == "" {
                i.ID = uuid.NewString()
        }
        return nil
}

// === ExamCenter (Centre d'examen) ===
// Lieu de regroupement des écoles pour les examens (documents officiels
// « PLAN D'ACTION PLURIANNUEL DE L'IEPP » : la colonne CENTRES D'EXAMENS
// groupe les lignes écoles). Rattaché à une IEP ; l'ordre d'affichage
// (Position) respecte le classement de l'inspection dans ses documents.
// === Task 84 — Fichiers CM2 (module Résultats) : notes GÉNÉRÉES depuis
// le module Évaluations — plus de tables dédiées (cm2_sessions /
// cm2_results de la Task 83 supprimées) : le fichier CM2 agrège les
// grades des compositions (EvaluationSession) en lecture seule.

type ExamCenter struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        IEPID     string    `gorm:"type:text;index" json:"iep_id"`
        Name      string    `gorm:"type:text" json:"name"`     // ex : « BOUBOURY », « DABOU AGNIMEL »
        Position  int       `gorm:"default:0" json:"position"` // ordre d'affichage dans les documents
        // ChefCentreName — chef de centre désigné pour les EXAMENS BLANCS
        // (nom & prénoms, recueillis par le formulaire « Chef de centre »
        // affiché avant la saisie des notes). Le centre regroupe un ensemble
        // d'écoles (schools.exam_center_id) : le nom du chef de centre est
        // inscrit AUTOMATIQUEMENT dans la case « Le Directeur » de TOUS les
        // relevés de notes et synthèses des écoles de ce centre.
        ChefCentreName string    `gorm:"type:text;default:''" json:"chef_centre_name"`
        CreatedAt      time.Time `json:"created_at"`
}

func (c *ExamCenter) BeforeCreate(tx *gorm.DB) error {
        if c.ID == "" {
                c.ID = uuid.NewString()
        }
        return nil
}

// === SessionExamCenter (Ouverture d'un centre d'examen dans une session) ===
//
// « chaque école ne doit pas avoir sa session en ce qui concerne les examens
// blancs. UNE SEULE session concerne tous les centres donc toutes les écoles.
// L'OUVERTURE d'un centre enclenche toutes les écoles d'un centre avec un
// chef de centre commun à toutes les écoles de ce centre. »
//
// Une session Examen Blanc est donc GLOBALE (evaluation_sessions.school_id =
// '' — pas de session par école). Le chef de centre OUVERT son centre dans
// cette session : l'ouverture (une ligne ici, unique par session+centre)
// enclenche TOUTES les écoles rattachées au centre (schools.exam_center_id) :
//   - les notes deviennent saisissables pour les élèves CM2 de ces écoles ;
//   - les classes non-CM2 de chaque école sont exemptées automatiquement ;
//   - le nom du chef (ChefCentreName) signe « Le Directeur » des relevés et
//     synthèses de TOUTES les écoles du centre pour CETTE session.
type SessionExamCenter struct {
        ID           string `gorm:"primaryKey;type:text" json:"id"`
        SessionID    string `gorm:"type:text;index" json:"session_id"`
        ExamCenterID string `gorm:"type:text;index" json:"exam_center_id"`
        // ChefCentreName — nom & prénoms écrits par le chef de centre au moment
        // de l'ouverture ; commun à toutes les écoles du centre pour la session.
        ChefCentreName string `gorm:"type:text;default:''" json:"chef_centre_name"`
        OpenedAt       time.Time `json:"opened_at"`
        OpenedBy       string    `gorm:"type:text;default:''" json:"opened_by"`
        CreatedAt      time.Time `json:"created_at"`
        UpdatedAt      time.Time `json:"updated_at"`
}

func (s *SessionExamCenter) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// === ExamCenterCode (code d'accès du président de centre — examens blancs) ===
// Un code d'accès numérique (6 chiffres) généré par l'admin IEP / le Super
// Admin / le titulaire du code maître 0011 pour UN centre d'examen, LA
// session Examen Blanc GLOBALE (groupe année + numéro) et UN président
// désigné (nom et prénoms de la bande déroulante). Le président saisit ce
// code à l'écran de connexion (pilule « Examens blancs ») pour accéder à
// SON centre.
//
// VALIDITÉ — « une fois la session terminée ce code n'est plus valable » :
// aucune date d'expiration stockée — le serveur recalcule à chaque accès la
// présence de LA session exam_blanc GLOBALE du groupe (année, numéro) dans
// sa phase de saisie avec le centre OUVERT (participation
// session_exam_centers). Session validée / annulée / archivée → code refusé
// (login comme écriture de notes).
//
// Statut : active | revoked (révocation manuelle avant la clôture).
// Unicité : index unique PARTIEL sur code parmi les actifs (les codes des
// anciennes sessions ne bloquent pas les nouveaux) — créé en SQL brut au
// boot (database.go) et synchronisé Neon avant push.
type ExamCenterCode struct {
        ID            string         `gorm:"primaryKey;type:text" json:"id"`
        Code          string         `gorm:"type:text;index" json:"code"`
        CenterID      string         `gorm:"type:text;index" json:"center_id"`
        IEPID         string         `gorm:"type:text;index" json:"iep_id"`
        PresidentName string         `gorm:"type:text" json:"president_name"` // nom et prénoms
        SessionMonth  int            `json:"session_month"`
        SessionYear   int            `json:"session_year"`
        EvalNumber    int            `json:"eval_number"` // N° de l'examen blanc
        Status        string         `gorm:"type:text;default:active" json:"status"`
        CreatedBy     *string        `gorm:"type:text" json:"created_by,omitempty"`
        CreatedAt     time.Time      `json:"created_at"`
        UpdatedAt     time.Time      `json:"updated_at"`
        DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}

func (c *ExamCenterCode) BeforeCreate(tx *gorm.DB) error {
        if c.ID == "" {
                c.ID = uuid.NewString()
        }
        return nil
}

// === School ===
type School struct {
        ID      string `gorm:"primaryKey;type:text" json:"id"`
        IEPID   string `gorm:"type:text;index" json:"iep_id"`
        Code    string `gorm:"uniqueIndex;type:text" json:"code"` // code unique identifiant l'école dans le système IEP
        Name    string `gorm:"type:text" json:"name"`
        Address string `gorm:"type:text" json:"address"`
        Status  string `gorm:"type:text;default:public" json:"status"` // public | private | community
        // LogoPath — clé de l'objet logo dans le stockage fichiers (R2 en prod,
        // filesystem en dev). Nullable : NULL = aucun logo. L'URL de lecture
        // (présignée) est calculée par les handlers, jamais stockée.
        LogoPath *string `gorm:"type:text" json:"logo_path,omitempty"`
        // ExamCenterID — centre d'examen de rattachement (documents officiels
        // « PLAN D'ACTION PLURIANNUEL DE L'IEPP » : les écoles y sont groupées
        // par CENTRES D'EXAMENS). Nullable : NULL = école non encore affectée
        // (affichée hors groupe dans les documents IEPP).
        ExamCenterID *string `gorm:"type:text;index" json:"exam_center_id,omitempty"`
        // v5 (session 26) — SECTEURS D'ECOLES de rattachement (module Écoles
        // > plage « Secteurs d'écoles » : COSROU, VIEUX-BADIEN, TOUPAH,
        // OUSROU, LEBOUTOU, BOUBOURY…). Nullable : NULL = école hors secteur.
        // L'affectation se fait via PUT /api/sectors/{id}/schools.
        SectorID  *string   `gorm:"type:text;index" json:"sector_id,omitempty"`
        CreatedAt time.Time `json:"created_at"`
}

func (s *School) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// === Sector (Secteur d'écoles) — v5 session 26 ===
// Regroupement d'écoles confié à un ou plusieurs CONSEILLERS (users avec
// role=conseiller et sector_id pointant ici). Chaque école est rattachée
// à un secteur via schools.sector_id. Modèle calqué sur ExamCenter :
// rattaché à une IEP, ordonné par Position dans les vues.
type Sector struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        IEPID     string    `gorm:"type:text;index" json:"iep_id"`
        Name      string    `gorm:"type:text" json:"name"`     // ex : « COSROU »
        Position  int       `gorm:"default:0" json:"position"` // ordre d'affichage
        CreatedAt time.Time `json:"created_at"`
}

func (s *Sector) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// === Class (CP1, CP2, CE1, CE2, CM1, CM2) ===
// Auto-créées à la création d'une école (cahier des charges §3 Module 1).
// Le directeur peut désactiver une classe (soft-delete) — l'historique
// (notes, bulletins) est conservé, mais la classe n'apparaît plus dans les
// selects de saisie/élèves tant qu'elle est inactive.
type Class struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        SchoolID  string    `gorm:"type:text;index" json:"school_id"`
        Name      string    `gorm:"type:text" json:"name"`  // "CP1", "CP2"...
        Level     string    `gorm:"type:text" json:"level"` // "CP", "CE", "CM"
        TeacherID *string   `gorm:"type:text;index" json:"teacher_id,omitempty"`
        Active    bool      `gorm:"default:true" json:"active"`
        CreatedAt time.Time `json:"created_at"`
        // === Résultats de fin d'année — compteurs MANUELS du tableau
        // récapitulatif (lignes « Exclus » et « Abandons », colonnes
        // Garçons/Filles ; Total = G+F calculé à l'affichage). Saisis par le
        // conseil des maîtres (listes 1..15), NULL = case vide du document.
        // L'entité Class est pérenne : ces compteurs portent l'année courante
        // et sont réajustables à chaque fin d'année.
        ExclusGarcons   *int `gorm:"type:integer" json:"exclus_garcons,omitempty"`
        ExclusFilles    *int `gorm:"type:integer" json:"exclus_filles,omitempty"`
        AbandonsGarcons *int `gorm:"type:integer" json:"abandons_garcons,omitempty"`
        AbandonsFilles  *int `gorm:"type:integer" json:"abandons_filles,omitempty"`
}

func (c *Class) BeforeCreate(tx *gorm.DB) error {
        if c.ID == "" {
                c.ID = uuid.NewString()
        }
        return nil
}

// === Student ===
// Matricule fourni par le Ministère de l'Éducation (optionnel).
// Si absent à la saisie → NULL en base + affichage "N/A" côté frontend.
// (PostgreSQL autorise plusieurs NULL dans un unique index, donc plusieurs
// élèves sans matricule peuvent coexister sans conflit.)
type Student struct {
        ID        string  `gorm:"primaryKey;type:text" json:"id"`
        Matricule *string `gorm:"uniqueIndex;type:text" json:"matricule,omitempty"`
        ClassID   string  `gorm:"type:text;index" json:"class_id"`
        FirstName string  `gorm:"type:text" json:"first_name"`
        LastName  string  `gorm:"type:text" json:"last_name"`
        Gender    string  `gorm:"type:text" json:"gender"` // M / F
        // BirthYear — année de naissance seule (format court, ex: 2006).
        // Nullable : NULL = non renseignée (les élèves existants ne sont pas
        // impactés — AutoMigrate ajoute la colonne sans backfill). Le champ
        // BirthDate (date complète ISO) est conservé pour compatibilité API
        // mais n'est pas exposé dans l'UI (champ dormant depuis l'origine).
        BirthYear *int       `gorm:"type:integer" json:"birth_year,omitempty"`
        BirthDate *time.Time `json:"birth_date,omitempty"`
        // === Identité civile étendue (demande utilisateur — inscription) ===
        // Jour + mois complètent l'année de naissance (BirthYear) pour former
        // la date complète ; les champs texte sont trimés, "" → NULL.
        // Nullable : NULL = non renseigné (les élèves existants ne sont pas
        // impactés — AutoMigrate ajoute les colonnes sans backfill).
        BirthDay    *int    `gorm:"type:integer" json:"birth_day,omitempty"`   // 1..31
        BirthMonth  *int    `gorm:"type:integer" json:"birth_month,omitempty"` // 1..12
        BirthPlace  *string `gorm:"type:text" json:"birth_place,omitempty"`    // lieu de naissance
        Nationality *string `gorm:"type:text" json:"nationality,omitempty"`    // nationalité
        FatherName  *string `gorm:"type:text" json:"father_name,omitempty"`    // nom et prénoms du père
        MotherName  *string `gorm:"type:text" json:"mother_name,omitempty"`    // nom et prénoms de la mère
        ActeNumber  *string `gorm:"type:text" json:"acte_number,omitempty"`    // n° de l'acte de naissance
        ActeDate    *string `gorm:"type:text" json:"acte_date,omitempty"`      // date de l'acte de naissance (jj/mm/aaaa)
        ActePlace   *string `gorm:"type:text" json:"acte_place,omitempty"`     // lieu d'établissement de l'acte
        // === Résultats de fin d'année (document officiel « RESULTATS DE FIN
        // D'ANNEE ») ===
        // ScolariteCours — scolarité dans le cours (années passées dans l'école),
        // liste déroulante 1..10. Nullable : NULL = non renseigné (case vide du
        // document). AutoMigrate ajoute les colonnes sans backfill.
        ScolariteCours *int `gorm:"type:integer" json:"scolarite_cours,omitempty"`
        // ScolariteTotale — scolarité totale (toutes écoles confondues), 1..10.
        ScolariteTotale *int `gorm:"type:integer" json:"scolarite_totale,omitempty"`
        // DecisionConseil — décision du conseil des maîtres :
        //   "A" = Admis, "R" = Redoublant, "ABD" = Abandon.
        // Saisie en fin d'année ; NULL = pas encore statué (case vide).
        DecisionConseil *string   `gorm:"type:text" json:"decision_conseil,omitempty"`
        CreatedAt       time.Time `json:"created_at"`
}

func (s *Student) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// === Subject (Matière) ===
// Coefficient par défaut = 1 pour les compositions mensuelles (cahier des charges §3)
// Levels : niveaux où la matière est enseignée (CP, CE, CM) — string séparée par virgules.
// Ex: "CP,CE,CM" = tous niveaux ; "CP" = CP uniquement (CP1+CP2).
//
// Coefficients PAR NIVEAU (demandes utilisateurs : « les coefficients des
// classes de CE changent — Etude du Milieu, Exploitation de Texte,
// Mathématiques = 3 ; CM — mêmes matières = 5, Dictée = 2, EPS = 2 » puis
// « dictée CE … le coefficient est 1 ») : une même matière trans-niveaux
// (ex. Mathématiques CP,CE,CM) peut avoir un coefficient différent selon
// le niveau (CP 1 · CE 3 · CM 5 ; Dictée CP 1 · CE 1 · CM 2).
// NULL = utiliser le coefficient global (repli) — CP non concerné reste 1.
type Subject struct {
        ID          string    `gorm:"primaryKey;type:text" json:"id"`
        Name        string    `gorm:"uniqueIndex;type:text" json:"name"`
        Coefficient float64   `gorm:"default:1" json:"coefficient"`
        CoefCP      *float64  `gorm:"column:coef_cp;type:double precision" json:"coef_cp"`
        CoefCE      *float64  `gorm:"column:coef_ce;type:double precision" json:"coef_ce"`
        CoefCM      *float64  `gorm:"column:coef_cm;type:double precision" json:"coef_cm"`
        Levels      string    `gorm:"type:text;default:CP,CE,CM" json:"levels"` // "CP,CE,CM" | "CP" | "CP,CE" etc.
        CreatedAt   time.Time `json:"created_at"`
}

// CoefficientFor — coefficient EFFECTIF de la matière pour le niveau d'une
// classe (cls.Level : "CP"/"CE"/"CM" ; maternelle PS/MS/GS → repli global).
// Priorité : coef par niveau (> 0) > coefficient global (> 0) > 1.
func (s Subject) CoefficientFor(level string) float64 {
        var per *float64
        switch level {
        case "CP":
                per = s.CoefCP
        case "CE":
                per = s.CoefCE
        case "CM":
                per = s.CoefCM
        }
        if per != nil && *per > 0 {
                return *per
        }
        if s.Coefficient > 0 {
                return s.Coefficient
        }
        return 1
}

func (s *Subject) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// === EvaluationSession ===
// Session d'évaluation. Cycle de vie complet :
//
//      draft ──open──► open ──close──► closed ──validate──► validated ──archive──► archived
//        │                  │
//        └──cancel──► cancelled
//                      ▲
//                      └── (cancel autorisé depuis open si 0 note saisie, sinon
//                           suppression explicite des notes avec delete_grades=true)
//
// Statuts terminaux (lecture seule, plus de modification possible) :
//   - cancelled : session annulée (examen reporté, erreur de planification, force
//     majeure). Les notes saisies sont supprimées au moment de l'annulation. La
//     session reste visible pour l'audit pédagogique (qui, quand, pourquoi).
//   - archived   : session validée puis archivée (manuellement ou automatiquement
//     en fin d'année scolaire via le cron de main.go). Les notes sont conservées
//     et restent utilisées par le bilan annuel élève + la comparaison inter-annuelle.
//     Masquée de l'UI active par défaut (filtre include_archived=false).
//
// RBAC annulation/archivage :
//   - admin : toutes les sessions
//   - director : uniquement les sessions de son école
//   - inspector/teacher : lecture seule (pas d'annulation ni d'archivage)
//
// Type : "composition" (défaut) ou "exam_blanc" (réservé au CM2, inclut EPS)
// Number : numéro de l'évaluation dans l'année (Composition N°1, etc.)
// SchoolID : 1 session par ÉCOLE (pas par classe). Les notes sont rattachées
//
//      via Grade.StudentID → Student.ClassID (l'élève sait dans quelle classe il est)
//
// OpenAt/CloseAt : dates d'ouverture et de clôture obligatoires
// AutoOpen : si true, ouverture automatique à OpenAt (goroutine main.go)
type EvaluationSession struct {
        ID         string     `gorm:"primaryKey;type:text" json:"id"`
        SchoolID   string     `gorm:"type:text;index" json:"school_id"`
        Month      int        `json:"month"`
        Year       int        `json:"year"`
        Status     string     `gorm:"type:text;default:draft" json:"status"`
        EvalType   string     `gorm:"type:text;default:composition" json:"eval_type"`
        EvalNumber int        `gorm:"default:1" json:"eval_number"`
        OpenAt     *time.Time `gorm:"type:timestamp" json:"open_at"`
        CloseAt    *time.Time `gorm:"type:timestamp" json:"close_at"`
        AutoOpen   bool       `gorm:"default:false" json:"auto_open"`
        // === Examens Blancs — Chef de centre ===
        // Avant la saisie des notes d'un examen blanc, un formulaire recueille
        // l'identité du chef de centre (nom & prénoms) et son centre d'examen
        // (table exam_centers — les centres groupent les écoles). Le nom du
        // chef de centre remplace automatiquement celui du directeur dans la
        // case « Le Directeur » des documents du module Résultats (synthèses
        // et relevés de notes). Laissons vide = documents signés par le
        // directeur de l'école, comportement historique.
        ChefCentreName string  `gorm:"type:text;default:''" json:"chef_centre_name"`
        ExamCenterID   *string `gorm:"type:text" json:"exam_center_id,omitempty"`
        // Champs d'annulation (soft cancel — pas de hard delete pour préserver l'audit)
        CancelReason string     `gorm:"type:text" json:"cancel_reason,omitempty"`
        CancelledBy  *string    `gorm:"type:text" json:"cancelled_by,omitempty"`
        CancelledAt  *time.Time `gorm:"type:timestamp" json:"cancelled_at,omitempty"`
        // Champs d'archivage (manuel ou auto via cron de fin d'année scolaire)
        ArchivedAt *time.Time `gorm:"type:timestamp" json:"archived_at,omitempty"`
        ArchivedBy *string    `gorm:"type:text" json:"archived_by,omitempty"`
        CreatedAt  time.Time  `json:"created_at"`
        UpdatedAt  time.Time  `json:"updated_at"`
}

func (e *EvaluationSession) BeforeCreate(tx *gorm.DB) error {
        if e.ID == "" {
                e.ID = uuid.NewString()
        }
        return nil
}

// === Grade (Note) ===
// Value = note brute (MinScore à MaxScore, dépendant du barème de la
// matière+classe). MaxScore est déterminé dynamiquement via la table
// GradeScale (cahier des charges §3 Module 2 : CP et CE sur /10, CM sur /20,
// Dictée /20, etc.) ; MinScore est la note plancher du barème (ex : CP 1–10,
// CM 2–50 — une note de 0 n'est plus acceptée).
type Grade struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        StudentID string    `gorm:"type:text;index" json:"student_id"`
        SubjectID string    `gorm:"type:text;index" json:"subject_id"`
        SessionID string    `gorm:"type:text;index" json:"session_id"`
        Value     float64   `json:"value"` // note brute (entre MinScore et MaxScore)
        IsDraft   bool      `gorm:"default:true" json:"is_draft"`
        UpdatedAt time.Time `json:"updated_at"`
}

func (g *Grade) BeforeCreate(tx *gorm.DB) error {
        if g.ID == "" {
                g.ID = uuid.NewString()
        }
        return nil
}

// === ReportCard (Bulletin) ===
type ReportCard struct {
        ID          string    `gorm:"primaryKey;type:text" json:"id"`
        StudentID   string    `gorm:"type:text;index" json:"student_id"`
        SessionID   string    `gorm:"type:text;index" json:"session_id"`
        Average     float64   `json:"average"`
        Rank        int       `json:"rank"`
        Mention     string    `gorm:"type:text" json:"mention"`
        FilePath    string    `gorm:"type:text" json:"file_path"`
        GeneratedAt time.Time `json:"generated_at"`
}

func (r *ReportCard) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// === Setting (key-value) — configuration globale du système ===
// Permet de stocker les seuils de mentions, coefficients par défaut, etc.
// sans modifier le schéma. Les settings sont partagés (pas de scope).
type Setting struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        Key       string    `gorm:"uniqueIndex;type:text" json:"key"` // ex: "mention.threshold.tres_bien"
        Value     string    `gorm:"type:text" json:"value"`           // stocké en string, converti selon le type
        Category  string    `gorm:"type:text;index" json:"category"`  // ex: "mention", "system", "coefficient"
        Label     string    `gorm:"type:text" json:"label"`           // description lisible
        UpdatedAt time.Time `json:"updated_at"`
}

func (s *Setting) BeforeCreate(tx *gorm.DB) error {
        if s.ID == "" {
                s.ID = uuid.NewString()
        }
        return nil
}

// DefaultSettings retourne les settings par défaut (utilisés au premier seed).
// Les seuils sont stockés en nombres décimaux (ex: "16" pour 16/20).
func DefaultSettings() []Setting {
        return []Setting{
                // Seuils de mentions (cahier des charges §3 Module 3)
                {Key: "mention.threshold.tres_bien", Value: "16", Category: "mention", Label: "Seuil Très Bien (≥)"},
                {Key: "mention.threshold.bien", Value: "14", Category: "mention", Label: "Seuil Bien (≥)"},
                {Key: "mention.threshold.assez_bien", Value: "12", Category: "mention", Label: "Seuil Assez Bien (≥)"},
                {Key: "mention.threshold.passable", Value: "10", Category: "mention", Label: "Seuil Passable (≥)"},
                {Key: "mention.threshold.faible", Value: "8", Category: "mention", Label: "Seuil Faible (≥)"},
                {Key: "mention.threshold.insuffisant", Value: "5", Category: "mention", Label: "Seuil Insuffisant (≥)"},
                // Config système
                {Key: "system.school_year", Value: "2027", Category: "system", Label: "Année scolaire en cours"},
                {Key: "system.pass_rate_threshold", Value: "10", Category: "system", Label: "Seuil de réussite (≥)"},
                {Key: "system.distinction_threshold", Value: "14", Category: "system", Label: "Seuil de distinction (≥)"},
                // Coefficient par défaut pour les nouvelles matières
                {Key: "coefficient.default", Value: "1", Category: "coefficient", Label: "Coefficient par défaut"},
                // Bande « Infos SYGREN » de l'en-tête (demandes utilisateur) :
                // téléphone de l'administrateur (haut à gauche) + annonces
                // défilantes (haut à droite). Catégorie « infos » : valeurs
                // TEXTUELLES libres — la validation numérique 0-20 de
                // UpdateSetting ne s'applique qu'aux catégories mention /
                // system / coefficient (cf. handlers/settings.go).
                {Key: "infos.admin_phone", Value: "0101263515", Category: "infos", Label: "Téléphone de l'administrateur (haut à gauche de l'en-tête)"},
                {Key: "infos.sygren", Value: "Année scolaire 2026-2027 | Les Directeurs et Adjoints au Directeur s'inscrivent sur la plateforme SYGREN à partir de la création de leurs accès. Pour toutes informations complémentaires appeler le 0101263515", Category: "infos", Label: "Bande défilante « Infos SYGREN » (annonces séparées par |)"},
        }
}

// === GradeScale (Barème de notation) ===
// Définit le barème d'une matière pour un niveau donné : note minimale
// (MinScore — plancher) et maximale (MaxScore — plafond).
// Si SubjectID est NULL → barème par défaut du niveau (toutes matières).
// Si SubjectID est défini → exception spécifique (ex: Dictée CE à 1–10
// alors que défaut CE est 1–30 ; Dictée CM 2–20).
type GradeScale struct {
        ID          string    `gorm:"primaryKey;type:text" json:"id"`
        Level       string    `gorm:"type:text;index" json:"level"`                // "CP" | "CE" | "CM"
        SubjectID   *string   `gorm:"type:text;index" json:"subject_id,omitempty"` // NULL = défaut du niveau
        SubjectName string    `gorm:"-" json:"subject_name,omitempty"`             // rempli par le handler ( JOIN manuelle)
        MinScore    int       `gorm:"default:0" json:"min_score"`                  // plancher (0 = pas de minimum)
        MaxScore    int       `gorm:"default:20" json:"max_score"`                 // 10, 20, 30, 50...
        CreatedAt   time.Time `json:"created_at"`
        UpdatedAt   time.Time `json:"updated_at"`
}

func (gs *GradeScale) BeforeCreate(tx *gorm.DB) error {
        if gs.ID == "" {
                gs.ID = uuid.NewString()
        }
        return nil
}

// DefaultGradeScales retourne les barèmes par défaut (réinitialisation
// demandée : « au CP toutes les matières : les notes sont comprises entre
// 1 et 10 ; au CE : Etude du Milieu, Exploitation de Texte, Mathématiques
// entre 1 et 30 ; au CM : entre 2 et 50 »).
// Utilisé au premier seed.
//   - CP  : toutes matières 1–10
//   - CE  : toutes matières 1–30, sauf Dictée 1–10 (exception seedée via SubjectID)
//   - CM  : toutes matières 2–50, sauf Dictée 2–20 et EPS 5–20 (exceptions
//     seedées / maintenues en base via SubjectID)
func DefaultGradeScales() []GradeScale {
        return []GradeScale{
                // CP : défaut 1–10 (toutes matières)
                {Level: "CP", SubjectID: nil, MinScore: 1, MaxScore: 10},
                // CE : défaut 1–30 (Etude du Milieu, Exploitation de Texte, Mathématiques…)
                {Level: "CE", SubjectID: nil, MinScore: 1, MaxScore: 30},
                // CM : défaut 2–50 (Etude du Milieu, Exploitation de Texte, Mathématiques…)
                {Level: "CM", SubjectID: nil, MinScore: 2, MaxScore: 50},
        }
}

// === SessionExemption — Dispense de classe/niveau pour une session ===
// Permet d'exempter certaines classes ou niveaux d'une évaluation.
// Si ClassID est défini → exemption d'une classe précise (ex: CP1)
// Si Level est défini → exemption de tout le niveau (ex: "CP" = CP1 + CP2)
// Les deux peuvent être cumulés.
type SessionExemption struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        SessionID string    `gorm:"type:text;index" json:"session_id"`
        ClassID   *string   `gorm:"type:text;index" json:"class_id,omitempty"` // NULL = pas une classe précise
        Level     *string   `gorm:"type:text" json:"level,omitempty"`          // "CP"|"CE"|"CM" = tout le niveau
        Reason    string    `gorm:"type:text" json:"reason"`
        CreatedAt time.Time `json:"created_at"`
}

func (e *SessionExemption) BeforeCreate(tx *gorm.DB) error {
        if e.ID == "" {
                e.ID = uuid.NewString()
        }
        return nil
}

// === StudentSessionResult (Fix E) ===
// Table de moyennes PRÉCALCULÉES par élève × session. Alimentée par
// recomputeStudentSessionResult (appelée à chaque saisie/suppression de note)
// + backfill au démarrage. Permet au dashboard d'agréger en SQL (AVG, COUNT
// FILTER) au lieu de tout recalculer en Go (Fix E : ~9s → ~0.3s sur cache-miss).
type StudentSessionResult struct {
        ID           string    `gorm:"primaryKey;type:text" json:"id"`
        StudentID    string    `gorm:"type:text;index" json:"student_id"`
        SessionID    string    `gorm:"type:text;index" json:"session_id"`
        ClassID      string    `gorm:"type:text" json:"class_id"`
        ClassLevel   string    `gorm:"type:text" json:"class_level"`  // CP|CE|CM
        Average      float64   `gorm:"type:numeric" json:"average"`   // moyenne pondérée (sur average_scale)
        AverageScale int       `gorm:"type:int" json:"average_scale"` // 10 (CP) ou 20 (CE/CM)
        HasAverage   bool      `gorm:"type:boolean" json:"has_average"`
        CreatedAt    time.Time `json:"created_at"`
}

func (r *StudentSessionResult) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// === PasswordResetRequest — demandes de réinitialisation de mot de passe ===
// Workflow : user soumet une demande (identifier) → admin valide (option 1:
// temp password, option 2: reset link) → user change son mot de passe.
type PasswordResetRequest struct {
        ID           string     `gorm:"primaryKey;type:text" json:"id"`
        Identifier   string     `gorm:"type:text" json:"identifier"`                  // email, phone, ou code école
        RoleHint     string     `gorm:"type:text" json:"role_hint"`                   // rôle sélectionné par l'utilisateur
        UserID       *string    `gorm:"type:text" json:"user_id,omitempty"`           // user résolu (si trouvé)
        UserName     string     `gorm:"type:text" json:"user_name,omitempty"`         // nom du user résolu (pour l'admin)
        Status       string     `gorm:"type:text;default:pending" json:"status"`      // pending | approved | rejected
        TempPassword *string    `gorm:"type:text" json:"-"`                           // option 1: mdp temporaire en clair (jamais sérialisé)
        ResetToken   *string    `gorm:"type:text;index" json:"reset_token,omitempty"` // option 2: token pour reset link
        Message      string     `gorm:"type:text" json:"message,omitempty"`           // message optionnel du user
        AdminNote    string     `gorm:"type:text" json:"admin_note,omitempty"`        // note de l'admin
        CreatedAt    time.Time  `json:"created_at"`
        ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
        ResolvedBy   *string    `gorm:"type:text" json:"resolved_by,omitempty"` // admin user ID
}

func (r *PasswordResetRequest) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// === Role (Architecture D — Dynamic RBAC) ===
// Représente un rôle éditable dans la matrice de permissions. Les 4 rôles
// système (admin, inspector, director, teacher) sont seedés au démarrage et
// ne peuvent pas être supprimés (IsSystem = true).
type Role struct {
        ID          string    `gorm:"primaryKey;type:text" json:"id"`
        Name        string    `gorm:"uniqueIndex;type:text" json:"name"` // "admin", "inspector", "director", "teacher"
        Label       string    `gorm:"type:text" json:"label"`            // "Super Admin", "Admin IEP", etc.
        Description string    `gorm:"type:text" json:"description"`
        IsSystem    bool      `gorm:"default:false" json:"is_system"`
        SortOrder   int       `gorm:"default:0" json:"sort_order"`
        CreatedAt   time.Time `json:"created_at"`
        UpdatedAt   time.Time `json:"updated_at"`
}

func (r *Role) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// === RoleModule — cellule de la matrice rôle × module ===
// Représente les permissions d'accès (read/write) d'un rôle sur un module.
// CanRead  = visible dans la nav + peut appeler les GET du module
// CanWrite = peut appeler les POST/PUT/DELETE du module
type RoleModule struct {
        ID        string    `gorm:"primaryKey;type:text" json:"id"`
        RoleID    string    `gorm:"type:text;index" json:"role_id"`
        ModuleKey string    `gorm:"type:text;index" json:"module_key"` // ex: "dashboard", "users", "settings"
        CanRead   bool      `gorm:"default:false" json:"can_read"`
        CanWrite  bool      `gorm:"default:false" json:"can_write"`
        CreatedAt time.Time `json:"created_at"`
        UpdatedAt time.Time `json:"updated_at"`
}

func (rm *RoleModule) BeforeCreate(tx *gorm.DB) error {
        if rm.ID == "" {
                rm.ID = uuid.NewString()
        }
        return nil
}

// === AuditLog — Journal d'audit (Architecture D) ===
// Trace toute action sensible (suspension, changement de permission, création
// de user, validation de session, etc.). Append-only : aucune mise à jour
// ni suppression depuis l'app.
type AuditLog struct {
        ID         string    `gorm:"primaryKey;type:text" json:"id"`
        ActorID    *string   `gorm:"type:text;index" json:"actor_id,omitempty"` // user qui effectue l'action
        ActorRole  string    `gorm:"type:text" json:"actor_role"`               // snapshot du rôle au moment de l'action
        Action     string    `gorm:"type:text;index" json:"action"`             // ex: "user.suspend", "permission.update"
        EntityType string    `gorm:"type:text;index" json:"entity_type"`        // "user", "permission", "session", "setting"
        EntityID   *string   `gorm:"type:text;index" json:"entity_id,omitempty"`
        Details    string    `gorm:"type:text" json:"details,omitempty"` // blob JSON (before/after, reason)
        IP         string    `gorm:"type:text" json:"ip,omitempty"`
        UserAgent  string    `gorm:"type:text" json:"user_agent,omitempty"`
        CreatedAt  time.Time `gorm:"index" json:"created_at"`
}

func (a *AuditLog) BeforeCreate(tx *gorm.DB) error {
        if a.ID == "" {
                a.ID = uuid.NewString()
        }
        return nil
}

// === PDA IEPP — Plan d'Action Pluriannuel (compositions + examens blancs CE/CM) ===
// Reproduction du document officiel « SUIVI DU PLAN D'ACTION PLURIANNUEL
// DE L'IEPP » (niveaux CE et CM) pour TOUTES les évaluations de l'année :
//   - les COMPOSITIONS MENSUELLES (kind="composition") : notes dérivées du
//     module Notes (EvaluationSession + Grade) — aucune double saisie ;
//   - les EXAMENS BLANCS (kind="blanc") : saisie manuelle des 3 notes.
// Objectif : mesurer le niveau de maîtrise de CHAQUE élève dans les 3
// matières désignées (Exploitation de texte, Mathématiques, Dictée) puis
// produire automatiquement les tableaux agrégés du document :
//   Tableau 1 : Présents / Admis / % Admis (Total | Filles | Garçons)
//   Tableau 2 : maîtrise par matière (Présents, Admis, %, Non Admis, %)
//   Tableau 3 : difficultés d'apprentissage + remédiation
// Un élève est « Admis » dans une matière si Present=true ET
// note >= barème × Threshold/100. Barème selon la source :
//   - examen blanc  : barème PDA fixe (CE=/10, CM=/20) ;
//   - composition   : barème réel de la matière pour le niveau (GradeScale,
//     ex: CE=/30, CM=/50, Dictée /20) — les notes de composition sont
//     enregistrées sur ce barème dans le module Notes.

// PDAExam — une évaluation suivie par le plan d'action (composition
// mensuelle ou examen blanc), numérotée par école + année.
const (
        PDAKindBlanc       = "blanc"       // examen blanc — saisie manuelle des 3 notes
        PDAKindComposition = "composition" // composition mensuelle — notes dérivées du module Notes
)

type PDAExam struct {
        ID       string `gorm:"primaryKey;type:text" json:"id"`
        SchoolID string `gorm:"type:text;index" json:"school_id"`
        // Kind — type d'évaluation suivie :
        //   - "blanc"       : examen blanc (saisie manuelle des 3 notes dans le PDA)
        //   - "composition" : composition mensuelle (notes DÉRIVÉES du module Notes
        //     via la session liée — grille PDA en lecture seule)
        Kind string `gorm:"type:text;default:blanc;index" json:"kind"`
        // SessionID — session de composition mensuelle (EvaluationSession) dont
        // les notes alimentent le plan (kind="composition" uniquement).
        SessionID *string    `gorm:"type:text;index" json:"session_id,omitempty"`
        Number    int        `json:"number"`                                    // Composition/Examen Blanc N° 1, 2, 3…
        Year      int        `gorm:"index" json:"year"`                         // année scolaire (ex: 2026)
        ExamDate  *time.Time `gorm:"type:timestamp" json:"exam_date,omitempty"` // date de passage (optionnel, blancs)
        Threshold int        `gorm:"default:50" json:"threshold"`               // seuil de maîtrise en % du barème (ex: 50)
        CreatedAt time.Time  `json:"created_at"`
        UpdatedAt time.Time  `json:"updated_at"`
}

func (p *PDAExam) BeforeCreate(tx *gorm.DB) error {
        if p.ID == "" {
                p.ID = uuid.NewString()
        }
        return nil
}

// PDAResult — résultat individuel d'un élève à un examen blanc du plan.
// Notes = pointeurs : nil = non saisie (affiché « — » et neutre dans les
// agrégats : un élève présent sans note ne compte ni Admis ni Non Admis).
// Les 4 matières du plan d'action : exploitation, math, dictée, eveil
// (Eveil au milieu = Etude du Milieu, rapprochement par nom normalisé).
type PDAResult struct {
        ID               string    `gorm:"primaryKey;type:text" json:"id"`
        ExamID           string    `gorm:"type:text;uniqueIndex:idx_pda_results_exam_student" json:"exam_id"`
        StudentID        string    `gorm:"type:text;uniqueIndex:idx_pda_results_exam_student" json:"student_id"`
        Present          bool      `gorm:"default:false" json:"present"`
        NoteExploitation *float64  `gorm:"type:numeric" json:"note_exploitation,omitempty"`
        NoteMath         *float64  `gorm:"type:numeric" json:"note_math,omitempty"`
        NoteDictee       *float64  `gorm:"type:numeric" json:"note_dictee,omitempty"`
        NoteEveil        *float64  `gorm:"type:numeric" json:"note_eveil,omitempty"`
        CreatedAt        time.Time `json:"created_at"`
        UpdatedAt        time.Time `json:"updated_at"`
}

func (p *PDAResult) BeforeCreate(tx *gorm.DB) error {
        if p.ID == "" {
                p.ID = uuid.NewString()
        }
        return nil
}

// PDARemediation — compteurs de remédiation (lignes 2-3 du tableau 3 du
// document : élèves ayant bénéficié des cours de mise à niveau + élèves
// ayant bénéficié des mécanismes de remédiation). Ces effectifs ne sont
// pas dérivables des notes : saisie manuelle par classe et par examen.
type PDARemediation struct {
        ID                 string    `gorm:"primaryKey;type:text" json:"id"`
        ExamID             string    `gorm:"type:text;uniqueIndex:idx_pda_remediation_exam_class" json:"exam_id"`
        ClassID            string    `gorm:"type:text;uniqueIndex:idx_pda_remediation_exam_class" json:"class_id"`
        MiseANiveauTotal   int       `gorm:"default:0" json:"mise_a_niveau_total"`
        MiseANiveauGarcons int       `gorm:"default:0" json:"mise_a_niveau_garcons"`
        MiseANiveauFilles  int       `gorm:"default:0" json:"mise_a_niveau_filles"`
        RemediationTotal   int       `gorm:"default:0" json:"remediation_total"`
        RemediationGarcons int       `gorm:"default:0" json:"remediation_garcons"`
        RemediationFilles  int       `gorm:"default:0" json:"remediation_filles"`
        UpdatedAt          time.Time `json:"updated_at"`
}

func (p *PDARemediation) BeforeCreate(tx *gorm.DB) error {
        if p.ID == "" {
                p.ID = uuid.NewString()
        }
        return nil
}

// StaffLevelReport — v12 : effectifs et redoublants d'un NIVEAU SANS
// ENSEIGNANT TITULAIRE (demande utilisateur) : « il y a des écoles qui
// n'ont pas d'enseignants pour tous les niveaux — permettre de faire
// spécialement pour ces écoles, en ne remplissant que les effectifs et
// les redoublants ».
//
// Une ligne = un cours (CP1, CE2…) de l'école sans agent titulaire ; les
// effectifs/redoublants du document « ÉTAT NOMINATIF DU PERSONNEL »
// vivent normalement sur le DOSSIER de l'enseignant (users.effectif_*,
// users.redoublant_*) : sans compte enseignant, aucune ligne n'existerait
// pour ce niveau. Ces lignes « sans titulaire » sont injectées dans la
// feuille (handlers/personnel.go) à la place de leur cours, avec les
// totaux — nom, matricule et dossier restent vides.
//
// Une ligne par (école, cours) ; si un agent reprend ce cours, la ligne
// est simplement ignorée par la feuille (le dossier de l'agent reprend
// la main) et peut être supprimée depuis l'interface.
type StaffLevelReport struct {
        ID       string `gorm:"primaryKey;type:text" json:"id"`
        SchoolID string `gorm:"type:text;index" json:"school_id"`
        // Cours — bande déroulante du dossier personnel (PS MS GS · CP1..CM2 ·
        // RPL · MAC), validée côté handler (handlers/personnel.go validCours).
        Cours string `gorm:"type:text" json:"cours"`
        // Unicité logique (école + cours) : jamais deux lignes pour le même
        // niveau d'une même école.
        EffectifF   *int           `json:"effectif_f,omitempty"` // effectif du niveau — Filles
        EffectifG   *int           `json:"effectif_g,omitempty"` // effectif du niveau — Garçons
        EffectifT   *int           `json:"effectif_t,omitempty"` // effectif du niveau — Total
        RedoublantF *int           `json:"redoublant_f,omitempty"`
        RedoublantG *int           `json:"redoublant_g,omitempty"`
        RedoublantT *int           `json:"redoublant_t,omitempty"`
        CreatedAt   time.Time      `json:"created_at"`
        UpdatedAt   time.Time      `json:"updated_at"`
        DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

func (r *StaffLevelReport) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// StaffRecord — une ligne du « Fichier du personnel » (Task 55).
//
// Fichier administratif à compléter à tout moment, avec les 15 colonnes
// demandées : N° (ordre d'affichage, calculé — jamais stocké), SECTEUR,
// ÉCOLES, NOM ET PRÉNOM, SEXE, DATE DE NAISSANCE, LIEU DE NAISSANCE,
// CATÉGORIE, MATRICULE, DATE D'ENTREE FP, ANCIENNETÉ, COURS, FONCTION,
// CONTACT, EFFECTIF.
//
// Indépendant des comptes users : le fichier peut lister des agents sans
// compte SYGREN. Pré-rempli une seule fois (seed one-shot) depuis les
// dossiers personnels des directeurs et adjoints au directeur actifs —
// voir database.seedStaffRecords. L'ancienneté est calculée côté client
// à partir de la date d'entrée FP ; le champ ANCIENNETÉ libre n'est là
// que pour les cas particuliers (reprise, stage, etc.).
type StaffRecord struct {
        ID       string  `gorm:"primaryKey;type:text" json:"id"`
        SectorID *string `gorm:"type:text;index" json:"sector_id,omitempty"` // secteur d'affectation (table sectors)
        // ÉCOLES — école d'affectation de l'agent (table schools), reprise
        // du dossier personnel au seed, modifiable dans le module.
        SchoolID *string `gorm:"type:text;index" json:"school_id,omitempty"`
        FullName string  `gorm:"type:text" json:"full_name"`      // NOM ET PRÉNOM
        Sexe     *string `gorm:"type:text" json:"sexe,omitempty"` // F | G
        // Date et lieu de naissance.
        DateNaissance *time.Time `json:"date_naissance,omitempty"`
        LieuNaissance *string    `gorm:"type:text" json:"lieu_naissance,omitempty"`
        // Catégorie IO | IA | IS | IAS ; matricule ministériel.
        Categorie *string `gorm:"type:text" json:"categorie,omitempty"`
        Matricule *string `gorm:"type:text" json:"matricule,omitempty"`
        // Date d'entrée à la Fonction Publique (F.P).
        DateEntreeFP *time.Time `json:"date_entree_fp,omitempty"`
        // ANCIENNETÉ — saisie libre (ex. « 12 ans ») ; si vide, le client
        // affiche celle calculée depuis DateEntreeFP.
        Anciennete *string `gorm:"type:text" json:"anciennete,omitempty"`
        // Cours tenu (PS · MS · GS · CP1..CM2 · RPL · MAC) et fonction
        // (DIRECTEUR | ADJOINT(E)) — mêmes codes que le dossier personnel.
        Cours    *string `gorm:"type:text" json:"cours,omitempty"`
        Fonction *string `gorm:"type:text" json:"fonction,omitempty"`
        // CONTACT (téléphone), EMAIL et EFFECTIF (effectif de la
        // classe/du cours). EMAIL = Task 75 — colonne insérée APRÈS
        // Contact (demande : « ajouter une colonne après contact
        // dénommée EMAIL ») ; adresse normalisée minuscules.
        Contact   *string        `gorm:"type:text" json:"contact,omitempty"`
        Email     *string        `gorm:"type:text" json:"email,omitempty"`
        Effectif  *int           `json:"effectif,omitempty"`
        CreatedAt time.Time      `json:"created_at"`
        UpdatedAt time.Time      `json:"updated_at"`
        DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (r *StaffRecord) BeforeCreate(tx *gorm.DB) error {
        if r.ID == "" {
                r.ID = uuid.NewString()
        }
        return nil
}

// AllModels returns all models for auto-migration.
func AllModels() []interface{} {
        return []interface{}{
                &User{}, &IEP{}, &School{}, &Class{}, &Student{},
                &Subject{}, &EvaluationSession{}, &Grade{}, &ReportCard{},
                &Setting{}, &GradeScale{}, &SessionExemption{},
                &StudentSessionResult{},
                &PasswordResetRequest{},
                // Architecture D — Dynamic RBAC + Audit
                &Role{}, &RoleModule{}, &AuditLog{},
                // PDA IEPP — Plan d'Action Pluriannuel (examens blancs CE/CM)
                &PDAExam{}, &PDAResult{}, &PDARemediation{},
                // Centres d'examen — regroupement des écoles dans les
                // documents officiels du plan (colonne CENTRES D'EXAMENS)
                &ExamCenter{},
                // Examens blancs GLOBAUX — ouverture d'un centre d'examen dans
                // la session unique (participation session ↔ centre + chef commun)
                &SessionExamCenter{},
                // Examens blancs par centre — codes d'accès des présidents
                // (validité bornée à l'ouverture de la session d'examen blanc)
                &ExamCenterCode{},
                // v5 (session 26) — Secteurs d'écoles (conseillers pédagogiques)
                &Sector{},
                // v12 — Niveaux sans enseignant (effectifs & redoublants saisis
                // par l'école, sans compte enseignant)
                &StaffLevelReport{},
                // Task 55 — Fichier du personnel (fichier Excel à compléter)
                &StaffRecord{},
        }
}

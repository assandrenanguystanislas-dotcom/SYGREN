// Types TypeScript correspondant aux modèles GORM du backend Go (models/models.go)
// Ces types garantissent le typage statique entre le frontend et l'API.

export type Role =
  | "teacher"
  | "director"
  | "inspector"
  | "admin"
  | "parent"
  | "conseiller"
  | "exam_admin" // Examens blancs — code maître 0011 (entre Admin et Directeur)
  | "center_president"; // Examens blancs — président de centre (code généré)

export const ROLE_LABELS: Record<Role, string> = {
  teacher: "Adjoint(e) au directeur",
  director: "Directeur d'École",
  inspector: "Admin IEP",
  admin: "Super-Administrateur",
  parent: "Parent",
  conseiller: "Conseiller",
  exam_admin: "Examens blancs",
  center_president: "Président de centre",
};

export const ROLE_DESCRIPTIONS: Record<Role, string> = {
  teacher: "Module Élèves + saisie des notes (documents non imprimables)",
  director:
    "Élèves + saisie des notes + consultation des documents (impression verrouillée)",
  inspector: "Administration multi-écoles — impression des documents autorisée",
  admin: "Administration globale du système SYGREN",
  parent: "Consultation + impression du bulletin individuel de l'enfant (par matricule)",
  conseiller:
    "Suivi des écoles de son secteur — voit uniquement leurs directeurs et adjoints au directeur",
  exam_admin:
    "Gestion « Centres d'examens » des examens blancs — génération des codes des présidents",
  center_president:
    "Saisie des notes d'examen blanc des écoles de SON centre — tant que la session est ouverte",
};

// === Examens blancs PAR CENTRE — codes d'accès des présidents ===

/** Groupe de sessions d'examen blanc (année + numéro) proposé au choix. */
export interface ExamBlancGroup {
  session_year: number;
  eval_number: number;
  month: number;
  session_count: number;
  open_count: number;
  school_names: string;
}

/** Option de la bande déroulante « Nom et prénoms » (présidents désignés parmi les directeurs). */
export interface ExamBlancPresidentOption {
  id: string;
  full_name: string;
  school_name: string;
}

/** Code d'accès d'un président de centre (table exam_center_codes). */
export interface ExamCenterCode {
  id: string;
  code: string;
  center_id: string;
  iep_id: string;
  president_name: string;
  session_month: number;
  session_year: number;
  eval_number: number;
  status: "active" | "revoked";
  created_by?: string | null;
  created_at: string;
  updated_at: string;
}

/** Code enrichi pour l'écran « Centres d'examens ». */
export interface ExamBlancCodeWithDetails extends ExamCenterCode {
  center_name: string;
  open_sessions: number;
  /** true = plus aucune session ouverte du groupe → code plus valable. */
  expired: boolean;
}

/** Réponse du login par code (POST /api/auth/exam-blanc). */
export interface ExamBlancLoginResponse {
  token: string;
  user: {
    id: string;
    full_name: string;
    role: "exam_admin" | "center_president";
    iep_id?: string | null;
    active: boolean;
    created_at: string;
    updated_at: string;
  };
  center_id?: string;
  center_name?: string;
  session_month?: number;
  session_year?: number;
  eval_number?: number;
  open_sessions: number;
}

// === Dossier personnel (module Utilisateurs — ÉTAT NOMINATIF DU PERSONNEL) ===

export type SexeCode = "F" | "G";
export type CategorieCode = "IO" | "IA" | "IS" | "IAS";
export type FonctionCode = "DIRECTEUR" | "ADJOINT(E)";
/** Cours tenus de l'agent (bande déroulante du dossier personnel) :
 *  les 3 sections de la maternelle PS · MS · GS (demande utilisateur —
 *  directeurs et adjoints au directeur des écoles maternelles), les
 *  6 classes CP1 → CM2 puis les deux affectations particulières RPL et
 *  MAC (plage COURS complète, ordre pédagogique). */
export type CoursCode =
  | "PS"
  | "MS"
  | "GS"
  | "CP1"
  | "CP2"
  | "CE1"
  | "CE2"
  | "CM1"
  | "CM2"
  | "RPL"
  | "MAC";

/** Dossier administratif d'un agent (directeur ou enseignant).
 *  Les dates sérialisées par l'API sont RFC3339 ("1980-05-12T00:00:00Z") ;
 *  dans les payloads create/update elles partent en "YYYY-MM-DD" ou null. */
export interface PersonnelDossier {
  matricule?: string | null;
  sexe?: SexeCode | null;
  date_naissance?: string | null;
  lieu_naissance?: string | null;
  categorie?: CategorieCode | null;
  classe_grade?: number | null; // classe administrative : 1, 2, 3 = Exceptionnelle notée (E), 4 = Principale notée (E)
  echelon?: number | null; // échelon 1..4
  date_entree_fp?: string | null; // entrée à la Fonction Publique
  fonction?: FonctionCode | null;
  // Cours tenu — bande déroulante PS | MS | GS | CP1 | CP2 | CE1 | CE2 |
  // CM1 | CM2 | RPL | MAC du dossier personnel (plage « COURS » à 11
  // items). Prime sur la classe affectée dans la colonne COURS de
  // l'état nominatif.
  cours?: CoursCode | null;
  date_entree_dren?: string | null;
  date_entree_iep?: string | null;
  // Arrivée au poste — jour d'arrivée sur le poste actuel (école),
  // DISTINCT des entrées F.P / DREN / IEP ; colonne « Arrivée au poste »
  // de l'État nominatif (demande utilisateur).
  date_arrivee_poste?: string | null;
  effectif_f?: number | null; // effectif du cours tenu — Filles
  effectif_g?: number | null; // — Garçons
  effectif_t?: number | null; // — Total
  redoublant_f?: number | null; // redoublants — Filles
  redoublant_g?: number | null; // — Garçons
  redoublant_t?: number | null; // — Total
}

/** Payload du dossier (création / mise à jour complète — voir personnel.go). */
export type PersonnelDossierInput = PersonnelDossier;

/** Dossier par défaut (formulaire vierge). */
export const EMPTY_PERSONNEL: PersonnelDossier = {};

/** « jj/mm/aaaa » depuis une date API (RFC3339) — sans objet Date, donc
 *  aucun décalage de fuseau possible. */
export function formatDossierDate(iso?: string | null): string {
  if (!iso || iso.length < 10) return "";
  const [y, m, d] = iso.slice(0, 10).split("-");
  if (!y || !m || !d) return "";
  return `${d}/${m}/${y}`;
}

/** Task 55 — ANCIENNETÉ calculée : années révolues depuis une date API
 *  (entrée FP), au jour d'aujourd'hui. « 12 ans » ; vide si non calculable
 *  (date absente ou postérieure à aujourd'hui). */
export function computeAnciennete(iso?: string | null): string {
  if (!iso || iso.length < 10) return "";
  const parts = iso.slice(0, 10).split("-");
  const y = Number(parts[0]);
  const m = Number(parts[1]);
  const d = Number(parts[2]);
  if (!y || !m || !d) return "";
  const now = new Date();
  let years = now.getFullYear() - y;
  const diffM = now.getMonth() + 1 - m;
  if (diffM < 0 || (diffM === 0 && now.getDate() < d)) years--;
  if (years <= 0) return "";
  return years === 1 ? "1 an" : `${years} ans`;
}

/** Task 55 — Une ligne du « Fichier du personnel » : les 15 colonnes du
 *  fichier Excel à compléter dans son module (N° = ordre d'affichage,
 *  calculé). Dates RFC3339 côté API. */
export interface StaffRecord {
  id: string;
  sector_id?: string | null;
  /** ÉCOLES — école d'affectation (table schools), reprise du dossier
   *  personnel au seed, modifiable dans le module. */
  school_id?: string | null;
  full_name: string;
  sexe?: SexeCode | null;
  date_naissance?: string | null;
  lieu_naissance?: string | null;
  categorie?: CategorieCode | null;
  matricule?: string | null;
  date_entree_fp?: string | null;
  /** Ancienneté saisie librement — si vide, le client affiche celle
   *  calculée depuis date_entree_fp (computeAnciennete). */
  anciennete?: string | null;
  cours?: CoursCode | null;
  fonction?: FonctionCode | null;
  contact?: string | null;
  /** EMAIL — Task 75 : colonne insérée APRÈS contact (demande
   *  utilisateur), alimentée depuis l'annuaire des emails. */
  email?: string | null;
  effectif?: number | null;
  created_at?: string;
  updated_at?: string;
}

/** Payload complet d'une ligne du fichier (create/update) — le client
 *  envoie toujours l'objet entier ; vide = valeur effacée. */
export interface StaffRecordInput {
  sector_id?: string | null;
  school_id?: string | null;
  full_name: string;
  sexe?: string | null;
  date_naissance?: string | null;
  lieu_naissance?: string | null;
  categorie?: string | null;
  matricule?: string | null;
  date_entree_fp?: string | null;
  anciennete?: string | null;
  cours?: string | null;
  fonction?: string | null;
  contact?: string | null;
  /** EMAIL — Task 75 : chaîne vide = valeur effacée. */
  email?: string | null;
  effectif?: number | null;
}


export interface User extends PersonnelDossier {
  id: string;
  phone?: string | null;
  email?: string | null;
  full_name: string;
  role: Role;
  iep_id?: string | null;
  school_id?: string | null;
  // Task 30 — établissement rattaché (résolu par le backend sur
  // /api/auth/login et /api/me) : le CODE ÉCOLE est affiché en haut et à
  // droite des pages Directeur / Enseignant (menu déroulant « Modifier
  // votre mot de passe / Déconnexion »). Absent pour les autres rôles.
  school_code?: string | null;
  school_name?: string | null;
  active: boolean;
  must_change_password?: boolean;
  service?: string;
  // === Chef de centre (examens blancs) ===
  // Désignation administrative : centre d'examen dont l'utilisateur est CHEF
  // DE CENTRE — il ne voit dans les FICHIERS CM2 que les écoles de son
  // centre. NULL = périmètre standard du rôle.
  exam_center_id?: string | null;
  // v2 — Portail Parent : matricule de l'enfant (pré-remplit la recherche)
  child_matricule?: string | null;
  // v5 (session 26) — SECTEUR D'ECOLES du conseiller (users.sector_id) :
  // renseigné pour role=conseiller, NULL pour les autres rôles.
  sector_id?: string | null;
  // Architecture D — Suspension
  suspended_at?: string | null;
  suspended_by_id?: string | null;
  suspended_reason?: string;
  created_at: string;
  updated_at: string;
}

export interface IEP {
  id: string;
  name: string;
  region: string;
  // === Informations de l'inspecteur titulaire de l'IEP ===
  // Ces champs alimentent automatiquement le document de synthèse des
  // résultats (signatures + en-tête "BP / Tel / Courriel"). Évite de les
  // ressaisir à chaque impression.
  inspector_name: string;
  inspector_email: string;
  inspector_phone: string;
  bp: string; // Boîte postale de l'IEP
  created_at: string;
}

export interface School {
  id: string;
  iep_id: string;
  code: string; // code unique identifiant l'école dans le système IEP
  name: string;
  address: string;
  status: SchoolStatus; // public | private | community
  logo_path?: string; // clé stockage (R2 prod / FS dev) — URL calculée par l'API
  exam_center_id?: string | null; // centre d'examen de rattachement (plan IEPP)
  sector_id?: string | null; // v5 — SECTEUR D'ECOLES de rattachement (conseillers)
  created_at: string;
}

export type SchoolStatus = "public" | "private" | "community";

export const SCHOOL_STATUS_LABELS: Record<SchoolStatus, string> = {
  public: "Public",
  private: "Privé",
  community: "Communautaire",
};

export type ClassLevel = "CP" | "CE" | "CM";
// Demande utilisateur : « rendre disponibles les différentes classes dans
// le formulaire partie classe (CP1-CP2-CE1-CE2-CM1-PS-GS-MS) » — les 3
// sections de la maternelle (PS/MS/GS) rejoignent la primaire (CP1→CM2),
// cohérent avec les COURS du dossier personnel (même liste).
export type ClassName =
  | "PS"
  | "MS"
  | "GS"
  | "CP1"
  | "CP2"
  | "CE1"
  | "CE2"
  | "CM1"
  | "CM2";

export interface SchoolClass {
  id: string;
  school_id: string;
  name: ClassName | string;
  level: ClassLevel | string;
  teacher_id?: string | null;
  active: boolean;
  created_at: string;
  // === Résultats de fin d'année — compteurs MANUELS du tableau
  // récapitulatif (Exclus / Abandons, colonnes Garçons/Filles ; listes
  // 1..15, Total = G+F calculé). null = case vide du document.
  exclus_garcons?: number | null;
  exclus_filles?: number | null;
  abandons_garcons?: number | null;
  abandons_filles?: number | null;
}

export interface Student {
  id: string;
  matricule: string | null;
  class_id: string;
  first_name: string;
  last_name: string;
  gender: "M" | "F" | string;
  birth_date?: string | null;
  birth_year?: number | null; // année de naissance seule (ex: 2006) — null si non renseignée
  // === Identité civile étendue (demande utilisateur) ===
  birth_day?: number | null; // jour de naissance (1..31) — null si non renseigné
  birth_month?: number | null; // mois de naissance (1..12) — null si non renseigné
  birth_place?: string | null; // lieu de naissance
  nationality?: string | null; // nationalité
  father_name?: string | null; // nom et prénoms du père
  mother_name?: string | null; // nom et prénoms de la mère
  acte_number?: string | null; // n° de l'acte de naissance
  acte_date?: string | null; // date de l'acte de naissance
  acte_place?: string | null; // lieu d'établissement de l'acte
  // === Résultats de fin d'année (document officiel) ===
  scolarite_cours?: number | null; // scolarité dans le cours (années, 1..10)
  scolarite_totale?: number | null; // scolarité totale (années, 1..10)
  decision_conseil?: "A" | "R" | "ABD" | null; // décision du conseil des maîtres
  created_at: string;
}

export interface Subject {
  id: string;
  name: string;
  coefficient: number;
  // Coefficients PAR NIVEAU (null = utiliser le coefficient global) —
  // ex. Mathématiques CP 1 · CE 3 · CM 5, Dictée CP 1 · CE 1 · CM 2,
  // EPS CM 2 (demandes utilisateur coefficients CE/CM + Dictée CE 1).
  coef_cp?: number | null;
  coef_ce?: number | null;
  coef_cm?: number | null;
  levels: string; // "CP1,CP2,CE1,CE2,CM1,CM2" | "CM2" | "CP1,CM2" etc.
  created_at: string;
}

export type SubjectClass = "CP1" | "CP2" | "CE1" | "CE2" | "CM1" | "CM2";

export const ALL_CLASSES: SubjectClass[] = ["CP1", "CP2", "CE1", "CE2", "CM1", "CM2"];

// Map niveau → classes composantes (pour rétrocompat ancien format "CP,CE,CM")
const LEVEL_TO_CLASSES: Record<string, SubjectClass[]> = {
  CP: ["CP1", "CP2"],
  CE: ["CE1", "CE2"],
  CM: ["CM1", "CM2"],
};

// Parse la string levels ("CP1,CP2,CM2" ou ancien "CP,CE,CM") en array de classes.
// Gère la rétrocompat : "CP" est étendu en ["CP1","CP2"].
export function parseLevels(levels: string | undefined | null): SubjectClass[] {
  if (!levels) return ALL_CLASSES;
  const result: SubjectClass[] = [];
  const seen = new Set<string>();
  for (const raw of levels.split(",")) {
    const token = raw.trim().toUpperCase();
    // Si c'est un ancien niveau (CP/CE/CM), l'étendre en classes
    if (LEVEL_TO_CLASSES[token]) {
      for (const c of LEVEL_TO_CLASSES[token]) {
        if (!seen.has(c)) {
          seen.add(c);
          result.push(c);
        }
      }
    } else if (
      (token === "CP1" || token === "CP2" || token === "CE1" ||
       token === "CE2" || token === "CM1" || token === "CM2") &&
      !seen.has(token)
    ) {
      seen.add(token);
      result.push(token);
    }
  }
  return result.length === 0 ? ALL_CLASSES : result;
}

// Formate un array de classes en string "CP1,CP2,CM2"
export function formatLevels(levels: SubjectClass[]): string {
  return levels.length === 0 ? "CP1,CP2,CE1,CE2,CM1,CM2" : levels.join(",");
}

// Coefficient EFFECTIF d'une matière pour le niveau d'une classe
// (level = cls.level "CP"/"CE"/"CM" ; maternelle → repli global) —
// miroir exact de Subject.CoefficientFor côté backend :
// coef par niveau (> 0) > coefficient global (> 0) > 1.
export function subjectCoefficient(
  s: Subject,
  level: string | undefined | null,
): number {
  const per =
    level === "CP" ? s.coef_cp :
    level === "CE" ? s.coef_ce :
    level === "CM" ? s.coef_cm : null;
  if (per != null && per > 0) return per;
  return s.coefficient > 0 ? s.coefficient : 1;
}

// Statuts d'une session de saisie.
//
// Cycle de vie :
//   draft ──open──► open ──close──► closed ──validate──► validated ──archive──► archived
//     │                  │
//     └──cancel──► cancelled
//
// Statuts "actifs" (cycle en cours) : draft, open, closed, validated
// Statuts "terminaux" (lecture seule, plus de modification) :
//   - cancelled : session annulée (raison obligatoire). Les notes sont
//     supprimées à l'annulation. Conservée pour l'audit.
//   - archived  : session validée puis archivée (manuel ou cron fin d'année).
//     Les notes sont CONSERVÉES et nourrissent le bilan annuel + la
//     comparaison inter-annuelle. Masquée de l'UI active par défaut.
export type SessionStatus =
  | "draft"
  | "open"
  | "closed"
  | "validated"
  | "cancelled"
  | "archived";
export type EvalType = "composition" | "exam_blanc" | "composition_passage";

export const EVAL_TYPE_LABELS: Record<EvalType, string> = {
  composition: "Composition",
  exam_blanc: "Examen Blanc",
  composition_passage: "Composition de passage",
};

export interface EvaluationSession {
  id: string;
  // Approche A — 1 session par ÉCOLE (pas par classe).
  // SchoolID remplace ClassID : toutes les classes actives de l'école
  // participent à la session, sauf celles exemptées via SessionExemption.
  school_id: string;
  month: number;
  year: number;
  status: SessionStatus;
  eval_type: EvalType;
  eval_number: number;
  open_at: string | null;
  close_at: string | null;
  auto_open: boolean;
  // === Examens blancs — chef de centre ===
  // Identité recueillie par le formulaire affiché AVANT la saisie des notes :
  // le nom s'inscrit automatiquement dans la case « Le Directeur » des
  // synthèses et relevés de notes de cette session (module Résultats).
  chef_centre_name?: string;
  exam_center_id?: string | null;
  // Métadonnées d'annulation (renseignées si status === "cancelled")
  cancel_reason?: string;
  cancelled_by?: string | null;
  cancelled_at?: string | null;
  // Métadonnées d'archivage (renseignées si status === "archived").
  // archived_by = "system-cron" pour l'auto-archivage de fin d'année, sinon
  // l'ID de l'utilisateur (admin/director) qui a archivé manuellement.
  archived_at?: string | null;
  archived_by?: string | null;
  created_at: string;
  updated_at: string;
}

// SessionExemption — permet d'exempter une classe précise (class_id) ou un
// niveau entier (level = CP|CE|CM) d'une session. Au moins un des deux champs
// doit être renseigné. Les deux peuvent être cumulés pour documenter à la fois
// la classe et le niveau concerné.
export interface SessionExemption {
  id: string;
  session_id: string;
  class_id?: string | null; // NULL = pas une classe précise
  level?: string | null; // "CP"|"CE"|"CM" = tout le niveau
  reason: string;
  created_at: string;
}

// SessionExemptionWithDetails — exemption enrichie du nom de la classe
// (rempli par le backend quand class_id est défini).
export interface SessionExemptionWithDetails extends SessionExemption {
  class_name?: string;
}

export interface Grade {
  id: string;
  student_id: string;
  subject_id: string;
  session_id: string;
  value: number; // note brute (sur max_score, pas forcément 20)
  is_draft: boolean;
  updated_at: string;
}

// === Barème de notation (GradeScale) ===
export interface GradeScale {
  id: string;
  level: string; // "CP" | "CE" | "CM"
  subject_id?: string | null; // NULL = défaut du niveau
  min_score: number; // plancher (0 = pas de minimum)
  max_score: number; // 10, 20, 30, 50...
  created_at: string;
  updated_at: string;
}

export interface GradeScaleWithSubject extends GradeScale {
  subject_name?: string;
}

export interface ReportCard {
  id: string;
  student_id: string;
  session_id: string;
  average: number;
  rank: number;
  mention: string;
  file_path: string;
  generated_at: string;
}

// Types enrichis (avec relations jointes par le backend)

export interface IEPWithStats extends IEP {
  school_count: number;
}

export interface SchoolWithStats extends School {
  iep_name?: string;
  class_count: number;
  student_count: number;
  logo_url?: string; // URL présignée (TTL court) — à recharger après expiration
  exam_center_name?: string; // résolu côté serveur (liste des écoles)
  sector_name?: string; // v5 — nom du secteur d'écoles, résolu côté serveur
}

// === Centres d'examen (documents officiels du plan IEPP) ===

export interface ExamCenter {
  id: string;
  iep_id: string;
  name: string;
  position: number; // ordre d'affichage dans les documents
  // Chef de centre désigné pour les EXAMENS BLANCS (nom & prénoms) —
  // « son nom est inscrit sur tous les relevés de ce centre » : propagé
  // automatiquement aux relevés et synthèses des écoles rattachées.
  chef_centre_name?: string;
  created_at: string;
}

export interface ExamCenterWithStats extends ExamCenter {
  school_count: number;
}

// Écoles d'un centre d'examen — GET /api/exam-centers/{id}/schools :
// affichées sous le sélecteur du formulaire « Chef de centre » des
// examens blancs (le chef vérifie quelles écoles composent sous sa
// responsabilité).
export interface ExamCenterSchool {
  id: string;
  name: string;
  code: string;
}

export interface ExamCenterSchoolsResponse {
  exam_center: {
    id: string;
    name: string;
    chef_centre_name?: string;
  };
  schools: ExamCenterSchool[];
  count: number;
}

// === Secteurs d'écoles (v5 session 26 — conseillers pédagogiques) ===

export interface Sector {
  id: string;
  iep_id: string;
  name: string;
  position: number; // ordre d'affichage
  created_at: string;
}

export interface SectorWithStats extends Sector {
  school_count: number;
  conseillers: string[]; // noms des conseillers affectés
}

/** École du secteur (vue conseiller — champs affichables uniquement).
 *  v14 — les statistiques viennent de l'ÉTAT NOMINATIF DU PERSONNEL
 *  (demande utilisateur : « l'administrateur et le conseiller doivent
 *  connaître le nombre total d'enseignants, de niveaux et d'élèves à
 *  travers l'état nominatif ») — plus de calcul par classes/niveaux
 *  auto-créés ni par inscrits. */
export interface SectorSchool {
  id: string;
  code: string;
  name: string;
  status: string;
  /** v14 — totaux d'après l'ÉTAT NOMINATIF DU PERSONNEL */
  nom_teachers?: number; // agents (directeur/enseignant) tenant un cours
  nom_benevoles?: number; // agents BÉNÉVOLES (matricule « Bénévole »)
  nom_levels?: number; // niveaux réels : tenus + déclarés sans enseignant
  nom_students?: number; // somme des effectifs T des dossiers + lignes déclarées
  nom_filles?: number;
  nom_garcons?: number;
  /** v14 — détail dépliable : les niveaux RÉELS de l'école */
  niveaux?: SectorNiveau[];
}

/** Personnel du secteur : directeurs + adjoints au directeur ACTIFS. */
export interface ConseillerStaffMember {
  id: string;
  full_name: string;
  role: Role;
  phone?: string | null;
  email?: string | null;
  fonction?: string | null; // DIRECTEUR | ADJOINT(E) (dossier personnel)
  school_id?: string | null;
  school_name?: string;
  school_code?: string;
}

/** Réponse GET /api/conseiller/staff (vue « Mon Secteur »).
 *  v14 — counts : totaux du SECTEUR d'après l'ÉTAT NOMINATIF DU
 *  PERSONNEL (enseignants / niveaux / élèves — plus classes/inscrits). */
export interface ConseillerStaffResponse {
  sector: { id: string; name: string; iep_id: string } | null;
  schools: SectorSchool[];
  staff: ConseillerStaffMember[];
  counts?: {
    schools: number;
    staff: number;
    teachers?: number;
    /** Agents BÉNÉVOLES du secteur (matricule « Bénévole ») — badge bleu. */
    benevoles?: number;
    levels?: number;
    students?: number;
    filles?: number;
    garcons?: number;
  };
}

export interface ConseillerWithSector extends User {
  sector_name?: string;
}

export interface ClassWithDetails extends SchoolClass {
  school_name?: string;
  teacher_name?: string | null;
  student_count: number;
}

export interface StudentWithClass extends Student {
  class_name?: string;
  school_name?: string;
}

// Payload du document officiel « LISTE DES CANDIDATS ... A L'EXAMEN DU
// CEPE » (module Élèves — GET /api/classes/{id}/candidates) : en-tête
// institutionnel (école + IEP), directeur (signature), année scolaire et
// liste ordonnée des élèves de la classe.
export interface ClassCandidatesPayload {
  class: { id: string; name: string; level: string };
  school: { id: string; name: string; code?: string };
  iep?: {
    name?: string;
    region?: string;
    bp?: string;
    inspector_phone?: string;
    inspector_email?: string;
  } | null;
  directeur?: string | null;
  exam_center?: string | null; // nom du centre d'examen de rattachement de l'école
  annee_scolaire: string;
  students: StudentWithClass[];
  count: number;
}

export interface TeacherWithDetails extends User {
  school_name?: string;
  class_name?: string | null;
}

// Directeur d'école (User avec role=director + school_id)
export interface DirectorWithDetails extends User {
  school_name?: string;
  iep_name?: string;
}

// === ÉTAT NOMINATIF DU PERSONNEL (module Utilisateurs) ===

/** Agent enrichi pour le document (cours tenu résolu côté serveur). */
export interface PersonnelStaffRow extends PersonnelDossier {
  id: string;
  full_name: string;
  role: Role;
  phone?: string | null;
  email?: string | null;
  active: boolean;
  class_name?: string; // cours tenu (CP1..CM2)
  /** v12 — ligne « SANS TITULAIRE » (niveau sans enseignant, saisi via
   *  « Niveaux sans enseignant ») : nom/matricule/dossier vides, seules
   *  les colonnes COURS + Effectif + Redoublants sont renseignées. */
  vacant?: boolean;
}

// === NIVEAUX SANS ENSEIGNANT (v12 — module Utilisateurs) ===

/** Effectifs & redoublants d'un niveau SANS enseignant titulaire —
 *  saisie spéciale pour les écoles qui n'ont pas d'enseignants pour
 *  tous les niveaux (l'utilisateur ne remplit que les effectifs et les
 *  redoublants) ; injectée dans l'état nominatif (ligne vacant). */
export interface StaffLevelReport {
  id: string;
  school_id: string;
  cours: CoursCode | string;
  effectif_f?: number | null;
  effectif_g?: number | null;
  effectif_t?: number | null;
  redoublant_f?: number | null;
  redoublant_g?: number | null;
  redoublant_t?: number | null;
}

/** Payload du POST (création / mise à jour — une ligne par école+cours). */
export interface LevelReportInput {
  cours: string;
  effectif_f?: number | null;
  effectif_g?: number | null;
  effectif_t?: number | null;
  redoublant_f?: number | null;
  redoublant_g?: number | null;
  redoublant_t?: number | null;
}

/** v14 — un NIVEAU RÉEL d'une école (vue « Mon Secteur » / supervision,
 *  calcul d'après l'ÉTAT NOMINATIF DU PERSONNEL) : cours tenu par un
 *  agent (titulaire + effectifs du dossier) ou déclaré SANS enseignant
 *  (vacant — effectifs saisis via « Niveaux sans enseignant »). */
export interface SectorNiveau {
  cours: string;
  titulaire?: string; // vide si vacant
  /** Titulaire BÉNÉVOLE (matricule « Bénévole ») — nom affiché EN BLEU. */
  titulaire_benevole?: boolean;
  filles: number;
  garcons: number;
  total: number;
  vacant?: boolean;
}

/** Données complètes du document « ÉTAT NOMINATIF DU PERSONNEL ».
 *  annee_scolaire = "2025 2026" (rentrée en cours). */
export interface PersonnelSheet {
  school: { id: string; name: string; code: string };
  iep: {
    name: string;
    region: string;
    bp: string;
    inspector_phone: string;
    inspector_email: string;
  };
  annee_scolaire: string;
  staff: PersonnelStaffRow[];
  count: number;
}

// === LISTES NOMINATIVES DU PERSONNEL (module Fichier du personnel —
// Task 74) ===

/** kind des documents « LISTE NOMINATIVE … » (entête de l'état
 *  nominatif) : les directeurs d'école ou les maîtres de CM2. */
export type PersonnelListKind = "directeurs" | "cm2";

/** Une ligne de liste nominative — colonnes : N° (ordre du
 *  document), NOM ET PRENOMS, MATRICULE, DATE DE 1ERE PRISE DE SERVICE
 *  (entrée à la Fonction Publique du dossier), ECOLE, CODE ECOLE,
 *  EFFECTIF (école d'après l'état nominatif pour les directeurs ;
 *  effectif du cours tenu pour les maîtres de CM2), NIVEAU (nombre
 *  de classes de l'école — DIRECTEURS uniquement, Task 76 ; colonne
 *  ANNULÉE pour les maîtres de CM2) et EMARGEMENT (case vide du
 *  document, non sérialisée). Agents des EPP uniquement, ordre
 *  alphabétique. */
export interface PersonnelListRow {
  id: string;
  full_name: string;
  sexe?: string | null; // F | G — noms des femmes EN ROUGE (N.B)
  matricule?: string | null;
  date_entree_fp?: string | null; // ISO — DATE DE 1ERE PRISE DE SERVICE
  school_name: string;
  school_code: string;
  effectif?: number | null; // nil côté backend = case vide
  niveau?: string | null; // nombre de classes (directeurs) — Task 76
  fonction?: string | null;
  cours?: string | null; // CM2 (résolu côté serveur)
  school_id?: string;
}

/** Données complètes des documents « LISTE NOMINATIVE … ».
 *  annee_scolaire = "2025 2026" (rentrée en cours) ; total_effectif =
 *  somme des EFFECTIF renseignés (ligne TOTAL du document). */
export interface PersonnelListSheet {
  kind: PersonnelListKind;
  iep: {
    id?: string;
    name?: string;
    region?: string;
    bp?: string;
    inspector_name?: string;
    inspector_phone?: string;
    inspector_email?: string;
  };
  annee_scolaire: string;
  rows: PersonnelListRow[];
  count: number;
  total_effectif: number;
}

// Inspecteur IEP (User avec role=inspector + iep_id)
export interface InspectorWithDetails extends User {
  iep_name?: string;
}

export interface SessionWithDetails extends EvaluationSession {
  // Approche A — la session couvre toute l'école. class_name est vide côté
  // backend (multi-classes). Conservé en option pour compatibilité affichage.
  class_name?: string;
  school_name?: string;
  class_count: number; // nombre de classes actives de l'école
  exemption_count: number; // nombre d'exemptions déclarées sur la session
  student_count: number;
  subject_count: number;
  graded_count: number;
  draft_count: number;
  completion_rate: number;
}

// === Examens blancs GLOBAUX — ouverture d'un centre d'examen ===
// « chaque école ne doit pas avoir sa session en ce qui concerne les examens
// blancs. Une seule session concerne tous les centres donc toutes les écoles.
// L'ouverture d'un centre enclenche toutes les écoles d'un centre avec un
// chef de centre commun à toutes les écoles de ce centre. » Une session
// Examen Blanc est GLOBALE (school_id = '') ; le chef de centre OUVRE son
// centre dans la saisie des notes (participation session ↔ centre) — les
// écoles rattachées au centre deviennent saisissables (CM2) et le nom du
// chef signe « Le Directeur » de leurs relevés et synthèses.
export interface SessionExamCenter {
  id: string;
  session_id: string;
  exam_center_id: string;
  chef_centre_name: string;
  opened_at: string;
  opened_by: string;
}

export interface SessionExamCenterWithDetails extends SessionExamCenter {
  exam_center_name?: string;
  school_count: number;
  schools: ExamCenterSchool[];
}

// === Task 84 — Fichiers CM2 (module Résultats) — groupés PAR CENTRE DE
// COMPOSITION (rattachement exam_center_id des écoles, module Écoles) ===
// Notes GÉNÉRÉES depuis le module Évaluations : aucune saisie ici. Les
// « sessions » du fichier sont les ROUNDS de composition (année, N°)
// détectés automatiquement dans les EvaluationSession du module
// Évaluations — le fichier se met à jour au fil des saisies des écoles.

export interface Cm2Round {
  year: number;
  number: number; // N° de composition (eval_number du module Évaluations)
  notated: number; // élèves CM2 déjà notés (au moins 1 matière)
  // Type du round : les COMPOSITIONS et les EXAMENS BLANCS forment des
  // rounds distincts (« toutes les notes saisies se retrouvent aussi dans
  // les fichiers CM2 » — jamais de mélange). Absent (rounds historiques) =
  // composition.
  eval_type?: "composition" | "exam_blanc";
}

export interface Cm2SubjectInfo {
  key: "exploitation" | "eveil" | "orthographe" | "math";
  label: string;
  matched: boolean;
  subject_id?: string;
  subject_name?: string;
  min_score: number;
  max_score: number;
}

export interface Cm2StudentRow {
  student_id: string;
  matricule: string | null;
  nom: string;
  prenoms: string;
  class_name: string;
  school_id: string;
  school_name: string; // libecole
  school_code: string; // codeecole
  note_exploitation: number | null;
  note_eveil: number | null;
  note_orthographe: number | null;
  note_math: number | null;
  total: number | null;
  c1: number | null;
}

export interface Cm2SchoolGroup {
  school_id: string;
  school_name: string;
  school_code: string;
  students: Cm2StudentRow[];
}

export interface Cm2CenterGroup {
  centre_id: string | null; // NULL = écoles sans centre de composition (« HORS CENTRE »)
  centre_name: string;
  schools: Cm2SchoolGroup[];
}

export interface Cm2Permissions {
  can_export: boolean; // Super Admin : production de fichiers (anti-fuite)
}

export interface Cm2FileData {
  round: Cm2Round;
  subjects: Cm2SubjectInfo[];
  c1_divisor: number;
  groups: Cm2CenterGroup[];
  count: number;
  permissions: Cm2Permissions;
}

// === Module 3 — Résultats de calcul (moyennes, classement, mentions) ===

export interface SubjectGrade {
  subject_id: string;
  subject_name: string;
  coefficient: number;
  grade: number; // -1 si aucune note (valeur brute)
  max_score: number; // barème (10, 20, 30, 50...)
  normalized_value: number; // note normalisée sur /20
  has_grade: boolean;
  is_draft: boolean;
}

export interface StudentResult {
  student_id: string;
  matricule: string;
  first_name: string;
  last_name: string;
  // Approche A — chaque élève porte SA propre classe (la session couvre
  // toute l'école, donc les résultats mélangent CP1, CP2, ..., CM2).
  class_name?: string;
  class_id?: string;
  class_level?: string; // CP | CE | CM
  average_scale?: number; // 10 (CP) ou 20 (CE/CM) — par élève
  /** Sessions GLOBALES (examen blanc) : école de la classe — distingue
   *  les classes homonymes d'écoles différentes dans les sélecteurs. */
  school_name?: string;
  subject_grades: SubjectGrade[];
  average: number;
  has_average: boolean;
  rank: number;
  rank_label: string;
  mention: string;
  mention_color: string;
  graded_count: number;
  total_subjects: number;
  has_drafts: boolean;
}

export interface ClassStatistics {
  student_count: number;
  class_average: number;
  max_average: number;
  min_average: number;
  median_average: number;
  pass_rate: number;
  distinction_rate: number;
  completion_rate: number;
  mention_distribution: Record<string, number>;
}

export interface SessionResults {
  session_id: string;
  // Approche A — la session couvre toute l'école. class_name et class_level
  // sont vides côté backend (multi-classes/multi-niveaux). average_scale vaut
  // 20 par défaut (compat statistiques agrégées). Le détail par élève (classe,
  // niveau, barème) est dans chaque StudentResult.
  class_name: string;
  class_level: string; // "" (multi-niveaux)
  average_scale: number; // 20 (échelle agrégée école CE/CM — CP /10 par élève)
  school_name: string;
  month: number;
  year: number;
  status: SessionStatus;
  results: StudentResult[];
  statistics: ClassStatistics;
}

// === Palmarès — TOP 10 par niveau et par sexe (Task 70) ===
// Colonnes demandées : MATRICULE ; ECOLE ; SECTEUR ; NOM ET PRENOMS ;
// MOYENNE ; RANG — rangs partagés en cas d'égalité (1, 2, 2, 4...),
// top 10 (les ex-æquo de la 10e place sont retenus).
export interface PalmaresEntry {
  rank: number;
  matricule: string;
  school: string;
  sector: string;
  full_name: string; // NOM + prénoms
  average: number;
  average_scale: number; // 10 (CP1/CP2) ou 20 (CE1..CM2)
}

export interface PalmaresLevel {
  level: string; // CP1 | CP2 | CE1 | CE2 | CM1 | CM2 (ordre scolaire)
  filles: PalmaresEntry[];
  garcons: PalmaresEntry[];
}

export interface PalmaresEvent {
  eval_type: EvalType;
  eval_number: number;
  year: number;
  schools: number; // écoles participantes
}

export interface PalmaresData {
  event: PalmaresEvent & { students: number } | null;
  levels: PalmaresLevel[];
  message?: string; // renseigné si aucune session terminée pour l'événement
}

export interface SessionSummary {
  session_id: string;
  month: number;
  year: number;
  average: number;
  has_average: boolean;
  rank: number;
  mention: string;
}

export interface SessionSummary {
  session_id: string;
  month: number;
  year: number;
  average: number;
  has_average: boolean;
  rank: number;
  mention: string;
}

export interface AnnualResult {
  student_id: string;
  matricule: string;
  first_name: string;
  last_name: string;
  class_name: string;
  year: number;
  session_count: number;
  annual_average: number;
  has_annual: boolean;
  mention: string;
  mention_color: string;
  sessions: SessionSummary[];
}

// === Module 4 — Bulletins PDF ===

export interface ReportCardWithStudent extends ReportCard {
  student_name: string;
  student_matricule: string;
  class_name: string;
  school_name: string;
  month: number;
  year: number;
}

// === Paramètres système (Settings) ===

export interface Setting {
  id: string;
  key: string;
  value: string;
  category: string;
  label: string;
  updated_at: string;
}

export type SettingsByCategory = Record<string, Setting[]>;

// === Module 5 — Tableaux de bord analytiques ===

export interface SessionStats {
  total: number;
  draft: number;
  open: number;
  closed: number;
  validated: number;
  // Statuts terminaux (annulation + archivage) — exclus du taux de complétion
  cancelled: number;
  archived: number;
}

export interface MentionDistribution {
  labels: string[];
  values: number[];
}

export interface EntityPerformance {
  id: string;
  name: string;
  student_count: number;
  class_count?: number;
  completion_rate: number;
  avg_performance: number;
  session_count: number;
}

export interface MonthlyTrend {
  month: number;
  year: number;
  label: string;
  completion_rate: number;
  avg_performance: number;
  student_count: number;
}

export interface YearComparison {
  current_year: number;
  previous_year: number;
  current_perf: number;
  previous_perf: number;
  perf_delta: number;
  current_pass_rate: number;
  previous_pass_rate: number;
  pass_delta: number;
}

export interface DashboardData {
  scope: "global" | "iep" | "school" | "class";
  scope_name: string;
  year_filter?: number;
  gender_filter?: string;
  level_filter?: string;
  school_count?: number;
  class_count: number;
  student_count: number;
  teacher_count: number;
  session_stats: SessionStats;
  completion_rate: number;
  avg_performance: number;
  pass_rate: number;
  schools?: EntityPerformance[];
  classes?: EntityPerformance[];
  mentions: MentionDistribution;
  monthly_trend: MonthlyTrend[];
  year_comparison?: YearComparison;
}

// Map couleur mention → classes Tailwind
export const MENTION_COLOR_CLASSES: Record<string, string> = {
  emerald: "bg-emerald-100 text-emerald-700 border-emerald-200",
  green: "bg-green-100 text-green-700 border-green-200",
  lime: "bg-lime-100 text-lime-700 border-lime-200",
  amber: "bg-amber-100 text-amber-700 border-amber-200",
  orange: "bg-orange-100 text-orange-700 border-orange-200",
  red: "bg-red-100 text-red-700 border-red-200",
  rose: "bg-rose-100 text-rose-700 border-rose-200",
  slate: "bg-slate-100 text-slate-600 border-slate-200",
};

// Réponses API
export interface LoginResponse {
  token: string;
  user: User;
  must_change_password: boolean;
}

export interface PasswordResetRequest {
  id: string;
  identifier: string;
  role_hint: string;
  user_id?: string;
  user_name?: string;
  status: "pending" | "approved" | "rejected";
  reset_token?: string;
  message?: string;
  admin_note?: string;
  created_at: string;
  resolved_at?: string;
}

export interface ApiError {
  error: string;
}

// Listes valides (ordre pédagogique : maternelle PS · MS · GS puis
// primaire CP1 → CM2 — demande utilisateur, voir ClassName).
export const CLASS_NAMES = [
  "PS", "MS", "GS", "CP1", "CP2", "CE1", "CE2", "CM1", "CM2",
] as const;
export const CLASS_LEVELS = ["CP", "CE", "CM"] as const;
// Les 9 niveaux standard du formulaire d'inscription (partie Classe) :
// chaque niveau y est TOUJOURS disponible — présent dans l'école →
// sélection immédiate, absent → création à la volée puis sélection.
export const STANDARD_CLASS_LEVELS = CLASS_NAMES;

// === Architecture D — Dynamic RBAC + Audit ===

// Module metadata (mirrors backend models.AllModuleMetas())
export interface ModuleMeta {
  key: string;
  label: string;
  description: string;
  icon_hint: string;
}

// Cellule de la matrice (role × module)
export interface PermissionCell {
  key: string;
  label: string;
  description: string;
  icon_hint: string;
  can_read: boolean;
  can_write: boolean;
  irreducible: boolean; // true = ne peut pas être décoché (sécurité anti auto-blocage)
}

// Un rôle avec sa liste de cellules
export interface PermissionRole {
  id: string;
  name: string;
  label: string;
  description: string;
  is_system: boolean;
  sort_order: number;
  modules: PermissionCell[];
}

// Réponse de GET /api/permissions
export interface PermissionsMatrixResponse {
  roles: PermissionRole[];
  modules: ModuleMeta[];
}

// Réponse de PUT /api/permissions
export interface UpdatePermissionResponse {
  ok: boolean;
  role_id: string;
  module_key: string;
  can_read: boolean;
  can_write: boolean;
}

// Réponse de GET /api/me/modules
export interface UserModulesResponse {
  modules: string[];
  role: string;
}

// Une entrée du journal d'audit (GET /api/audit-logs)
export interface AuditLog {
  id: string;
  actor_id?: string;
  actor_role: string;
  actor_name?: string;
  actor_email?: string;
  action: string;
  entity_type: string;
  entity_id?: string;
  details?: string;
  ip?: string;
  user_agent?: string;
  created_at: string;
}

export interface AuditLogsResponse {
  logs: AuditLog[];
  total: number;
  page: number;
  pageSize: number;
  pages: number;
}

// User vu par l'admin (GET /api/users) — même structure que User, plus rien de sensible
export type UserAdminRow = User;

/** CONTRÔLE ADMIN DES MOTS DE PASSE (GET /api/users/passwords — super admin
 *  seul) : personnel des écoles (directeurs + adjoints au directeur) avec le
 *  mot de passe EN CLAIR courant (copie users.password_visible maintenue par
 *  le backend à CHAQUE définition du mot de passe — création standard
 *  téléphone, changement volontaire, réinitialisation).
 *  password_visible = null → mot de passe personnalisé inconnu de
 *  l'administration (défini avant la fonctionnalité, non conforme au
 *  standard) : redeviendra visible à la prochaine définition, ou ramené au
 *  standard téléphone via la réinitialisation. */
export interface UserPasswordRow {
  id: string;
  full_name: string;
  role: Role;
  fonction?: string | null;
  phone?: string | null;
  school_id?: string | null;
  school_name?: string | null;
  school_code?: string | null;
  cours?: string | null;
  password_visible?: string | null;
  password_changed_at?: string | null;
  must_change_password: boolean;
  active: boolean;
}

// === PDA IEPP — Plan d'Action Pluriannuel (compositions + examens blancs) ===
// Reproduction du document officiel « SUIVI DU PLAN D'ACTION PLURIANNUEL DE
// L'IEPP ». Le plan suit les compositions mensuelles (notes dérivées du
// module Notes) ET les examens blancs (saisie manuelle) pour les élèves de
// CE et CM, dans les 4 matières désignées : Exploitation de texte,
// Mathématiques, Dictée, Eveil au milieu (Etude du Milieu).
// Maîtrise : Admis = présent ET note >= barème × seuil % — barème selon la
// source : blanc = PDA fixe (CE=/10, CM=/20) ; composition = GradeScale réel.

export type PdaExamKind = "blanc" | "composition";

export interface PdaExam {
  id: string;
  school_id: string;
  school_name?: string;
  kind: PdaExamKind;
  session_id?: string | null;
  // Enrichissement liste (compositions uniquement)
  session_month?: number | null;
  session_status?: string;
  number: number;
  year: number;
  exam_date?: string | null;
  threshold: number;
  created_at: string;
  updated_at: string;
}

// État d'une matière désignée pour l'évaluation (barème + seuil absolus).
// Pour une composition, max_score/seuil viennent du GradeScale réel du
// niveau et de la matière ; matched=false = matière non notée dans les
// compositions (aucune dérivation possible — avertissement affiché).
export interface PdaSubjectInfo {
  key: "exploitation" | "math" | "dictee" | "eveil";
  label: string;
  matched: boolean;
  subject_id?: string;
  subject_name?: string;
  max_score: number;
  seuil: number;
}

export interface PdaClassInfo {
  id: string;
  name: string;
  level: string;
  // Barème PDA uniforme (blancs uniquement — 0 pour une composition,
  // les barèmes par matière étant dans subjects[]).
  max_score: number;
  seuil: number;
}

// Ligne élève de la grille (GET .../results)
export interface PdaStudentRow {
  student_id: string;
  matricule: string;
  last_name: string;
  first_name: string;
  gender: string; // M / F
  present: boolean;
  note_exploitation?: number | null;
  note_math?: number | null;
  note_dictee?: number | null;
  note_eveil?: number | null;
  admis_exploitation: boolean;
  admis_math: boolean;
  admis_dictee: boolean;
  admis_eveil: boolean;
  admis_global: boolean;
}

export interface PdaResultsResponse {
  exam: PdaExam;
  // true = composition mensuelle (notes dérivées du module Notes)
  read_only: boolean;
  // Barème + seuil par matière (ordre : exploitation, math, dictée, eveil)
  subjects: PdaSubjectInfo[];
  class: PdaClassInfo;
  students: PdaStudentRow[];
  count: number;
}

// Effectifs Total | Filles | Garçons d'une ligne du document
export interface PdaCountRow {
  total: number;
  filles: number;
  garcons: number;
}

// Stats de maîtrise d'une matière (Tableau 2)
export interface PdaSubjectStats {
  presents: PdaCountRow;
  admis: PdaCountRow;
  non_admis: PdaCountRow;
  pct_admis: number;
  pct_non_admis: number;
}

// IEP pour l'en-tête officiel du document
export interface PdaIepInfo {
  id: string;
  name: string;
  region: string;
  inspector_name: string;
  inspector_email: string;
  inspector_phone: string;
  bp: string;
}

// Synthèse agrégée (GET .../summary) — les 3 tableaux du document
export interface PdaSummary {
  exam: PdaExam;
  read_only: boolean;
  // Nom du directeur de l'école (signature « Le Directeur » du document
  // officiel, au même niveau que l'inspecteur — Task 37).
  directeur?: string | null;
  // Barème + seuil par matière (ordre : exploitation, math, dictée, eveil)
  subjects: PdaSubjectInfo[];
  school: { id: string; name: string; code: string };
  iep: PdaIepInfo | null;
  class: PdaClassInfo;
  table1: { presents: PdaCountRow; admis: PdaCountRow; pct_admis: number };
  table2: {
    exploitation: PdaSubjectStats;
    math: PdaSubjectStats;
    dictee: PdaSubjectStats;
    eveil: PdaSubjectStats;
  };
  table3: {
    difficultes: PdaCountRow;
    mise_a_niveau: PdaCountRow;
    remediation: PdaCountRow;
  };
}

// Compteurs de remédiation (lignes 2-3 du tableau 3 — saisie manuelle)
export interface PdaRemediation {
  class_id: string;
  mise_a_niveau_total: number;
  mise_a_niveau_garcons: number;
  mise_a_niveau_filles: number;
  remediation_total: number;
  remediation_garcons: number;
  remediation_filles: number;
}

// === Document réseau « PLAN D'ACTION PLURIANNUEL DE L'IEPP » ===
// (GET /api/pda/plan-action) — toutes les écoles du périmètre pour UNE
// évaluation (année + numéro + type), groupées par CENTRE D'EXAMEN.

// Effectifs Total | Filles | Garçons (colonne Garçons ajoutée après Filles
// à la demande — même convention dans les sections A et B du document)
export interface PdaPlanCountTF {
  total: number;
  filles: number;
  garcons: number;
}

// Stats de maîtrise d'une discipline (section A) — colonnes du modèle
// officiel : Total | Filles | Garçons | Présents (admis) | % Admis |
// Admis (Filles) | % Admis (Filles) | Admis (Garçons) | % Admis (Garçons).
// « admis » = élèves présents ayant atteint le seuil :
// c'est cette valeur que porte la colonne « Présents (admis) » du modèle.
export interface PdaPlanDisciplineStats {
  presents: PdaCountRow;
  admis: PdaCountRow;
  pct_admis: number; // Admis / Inscrits (formule du modèle reçu)
  pct_admis_filles: number; // Admises / Filles inscrites (modèle reçu)
  pct_admis_garcons: number; // Admis garçons / Garçons inscrits (même formule)
}

// Une ligne école des sections A et B (et l'agrégat TOTAL d'un groupe)
export interface PdaPlanSchoolRow {
  school_id: string;
  school_name: string;
  class_id?: string;
  has_data: boolean; // évaluation suivie + classe CM2 + notes
  inscrits: PdaCountRow;
  disciplines: {
    exploitation: PdaPlanDisciplineStats;
    math: PdaPlanDisciplineStats;
    dictee: PdaPlanDisciplineStats;
    eveil: PdaPlanDisciplineStats;
  };
  difficultes: PdaPlanCountTF;
  mise_a_niveau: PdaPlanCountTF;
  remediation: PdaPlanCountTF;
  has_remediation?: boolean; // au moins une saisie remédiation (« 00 » saisi ≠ case vide)
}

// Un groupe CENTRE D'EXAMEN — seules les écoles rattachées à un centre
// figurent dans le document (les écoles sans centre sont exclues et
// signalées côté API via warnings).
export interface PdaPlanCenterGroup {
  id: string;
  name: string;
  position: number;
  schools: PdaPlanSchoolRow[];
  totals: PdaPlanSchoolRow;
}

export interface PdaPlanActionResponse {
  year: number;
  number: number;
  kind: PdaExamKind;
  exam_date?: string; // date la plus fréquente chez les écoles concernées
  session_month?: number; // mois des compositions (le plus fréquent)
  iep: PdaIepInfo | null; // null = périmètre multi-IEP
  centers: PdaPlanCenterGroup[];
  grand_total: PdaPlanSchoolRow;
  warnings: string[];
  count: number; // écoles réellement dans le document (avec centre d'examen)
}

// === Suivi pluriannuel (GET /api/pda/timeline) — matrice élève × évaluations ===
// Toutes les évaluations du plan d'une année pour une classe CE/CM :
// compositions mensuelles (dérivées) + examens blancs (saisie manuelle).

export interface PdaTimelineEvaluation {
  id: string;
  kind: PdaExamKind;
  label: string; // « Composition N°2 — Octobre 2026 » / « Examen blanc N°1 »
  short_label: string; // « C2 » / « EB1 » (en-tête compact de la matrice)
  number: number;
  year: number;
  month?: number | null;
  // Statut de la session de composition liée (open/closed/validated/
  // archived). Absent si session orpheline ou examen blanc.
  session_status?: string;
  threshold: number;
  read_only: boolean;
  subject_maxes: [number, number, number, number];
  subject_seuils: [number, number, number, number];
  // Totaux de COLONNE (directive IEPP : admis et non admis calculés pour
  // chaque évaluation) — présents avec au moins une note, admis = les 4
  // matières réunies au-dessus du seuil, non_admis = présents − admis,
  // pct_admis = admis / présents. Presents == 0 → évaluation sans notes
  // (cases vides à l'impression).
  presents: number;
  admis: number;
  non_admis: number;
  pct_admis: number;
}

export interface PdaTimelineCell {
  present: boolean;
  notes: [number | null, number | null, number | null, number | null];
  admis: [boolean, boolean, boolean, boolean];
  admis_global: boolean;
}

export interface PdaTimelineStudent {
  student_id: string;
  matricule: string;
  last_name: string;
  first_name: string;
  gender: string; // M / F
  cells: Record<string, PdaTimelineCell>;
  presents: number;
  admis_global_count: number;
  pct_admis: number;
}

export interface PdaTimelineSubject {
  key: "exploitation" | "math" | "dictee" | "eveil";
  label: string;
  matched: boolean;
  subject_id?: string;
  subject_name?: string;
  max_composition: number; // barème compositions (0 = non notée)
  max_blanc: number; // barème PDA des examens blancs
}

export interface PdaTimelineResponse {
  class: { id: string; name: string; level: string };
  year: number;
  evaluations: PdaTimelineEvaluation[];
  students: PdaTimelineStudent[];
  subjects: PdaTimelineSubject[];
  warnings: string[];
  // École + IEP pour l'en-tête officiel du document imprimable.
  school?: { id: string; name: string; code: string };
  iep?: PdaIepInfo | null;
  // Nom du directeur de l'école (signature « Le Directeur » du document,
  // au même niveau que l'inspecteur — même convention que GetPDASummary).
  directeur?: string | null;
  count: number;
}

// Rattrapage (POST /api/pda/exams/backfill) — abonne les compositions
// actives non suivies d'une école (idempotent).
export interface PdaBackfillResponse {
  status: string;
  school_id: string;
  eligible: number;
  created: number;
  skipped: number;
}

// === RÉSULTATS DE FIN D'ANNÉE (module Résultats → onglet « Fin d'année »,
// document officiel du même nom — modèle IEPP) ===

/** Décision du conseil des maîtres : A = Admis, R = Redoublant,
 *  ABD = Abandon (listes déroulantes du dossier élève). */
export type DecisionConseil = "A" | "R" | "ABD";

export const DECISION_CONSEIL_LABELS: Record<DecisionConseil, string> = {
  A: "A",
  R: "R",
  ABD: "ABD",
};

/** Une ligne élève du document (API /api/reports/end-of-year). */
export interface EndOfYearRow {
  student_id: string;
  matricule: string;
  full_name: string; // NOM + prénoms
  // Parties séparées du nom (formatage du document officiel :
  // NOM en caractère d'imprimerie + prénoms en minuscule).
  last_name?: string;
  first_name?: string;
  gender: "M" | "F" | string;
  age?: number | null; // année de référence − année de naissance
  scolarite_cours?: number | null;
  scolarite_totale?: number | null;
  // Moyenne des compositions mensuelles = Σ moyennes ÷ nombre de
  // compositions effectuées (has_*=false → case vide du document).
  moyenne_compositions: number;
  has_moyenne_compositions: boolean;
  // Moyenne de la composition de passage (session type
  // « composition_passage » — Module Évaluations → Sessions).
  moyenne_passage: number;
  has_moyenne_passage: boolean;
  // Moyenne annuelle = (moyenne des compositions + 2 × moyenne de passage)/3
  // (passage compte double ; cas limites → valeur disponible).
  moyenne_annuelle: number;
  has_moyenne_annuelle: boolean;
  // Barème des moyennes du niveau de la classe (10 pour CP/CE, 20 pour CM)
  // — affiché « … / 10 » ou « … / 20 » sur le bulletin individuel.
  average_scale?: number;
  decision_conseil?: DecisionConseil | null;
}

/** Une ligne du petit tableau du bas (G/F/T) — null = case vide. */
export interface EndOfYearSummaryRow {
  garcons?: number | null;
  filles?: number | null;
  total?: number | null;
}

export interface EndOfYearSummary {
  effectif: EndOfYearSummaryRow; // calculé (liste des élèves)
  admis: EndOfYearSummaryRow; // calculé (décision A)
  redoublants: EndOfYearSummaryRow; // calculé (décision R)
  exclus: EndOfYearSummaryRow; // manuel (compteurs de la classe, 1..15)
  abandons: EndOfYearSummaryRow; // manuel (compteurs de la classe, 1..15)
}

/** Réponse complète de GET /api/reports/end-of-year. */
export interface EndOfYearSheet {
  school: { id: string; name: string; code?: string };
  iep?: {
    name?: string;
    region?: string;
    bp?: string;
    inspector_phone?: string;
    inspector_email?: string;
  } | null;
  class: { id: string; name: string; level: string; teacher_name?: string };
  inspecteur?: string | null; // Visa de l'Inspecteur du modèle reçu
  directeur?: string | null; // nom du directeur de l'école (bulletin individuel)
  // Session de référence du bulletin (composition de passage de l'année
  // si elle existe, sinon la dernière session de l'année) : ligne
  // « Session de … » + année scolaire déduite.
  session_passage?: { month: number; year: number } | null;
  year: number; // année de référence (âge + moyennes)
  annee_scolaire: string; // « 2025 2026 »
  rows: EndOfYearRow[];
  summary: EndOfYearSummary;
  count: number;
  // v2 — Portail Parent : ID de l'élève recherché (isole son bulletin)
  student_id?: string | null;
}

// ═════════════════════════════════════════════════════════════════════════
// Synthèse GLOBALE des compositions — toutes les écoles, chaque mois
// (module Résultats → onglet « Synthèse globale » — GET /api/reports/global-synthese)
// ═════════════════════════════════════════════════════════════════════════

/** Une ligne du document = une ÉCOLE (composition du mois dans le
 *  périmètre de l'utilisateur : DREN / IEP / secteur / école).
 *  Échelles : la moyenne est NORMALISÉE sur /20 (CP /10 × 2) pour
 *  comparer des valeurs homogènes entre niveaux. */
export interface GlobalSyntheseSchoolRow {
  school_id: string;
  school_name: string;
  school_code: string;
  iep_id: string;
  iep_name: string;
  iep_region: string;
  sector_name: string;
  session_id: string;
  /** Numéro de la composition retenue (la plus récente du mois). */
  eval_number: number;
  /** Statut de la session : open (provisoire) / closed / validated / archived. */
  status: string;
  inscrits_g: number;
  inscrits_f: number;
  inscrits_t: number;
  presents_g: number;
  presents_f: number;
  presents_t: number;
  admis_g: number;
  admis_f: number;
  admis_t: number;
  /** Taux de réussite % (0 si aucun présent). */
  taux_g: number;
  taux_f: number;
  taux_t: number;
  /** Moyenne de l'école /20 (moyenne des moyennes normalisées). */
  moyenne: number;
  /** Σ des moyennes normalisées (sous-totaux IEP : moyenne pondérée
   *  = Σ moyenne_sum / Σ présents). */
  moyenne_sum: number;
}

/** Ligne TOTAL du document (toutes les écoles du périmètre). */
export interface GlobalSyntheseTotals {
  schools: number;
  inscrits_g: number;
  inscrits_f: number;
  inscrits_t: number;
  presents_g: number;
  presents_f: number;
  presents_t: number;
  admis_g: number;
  admis_f: number;
  admis_t: number;
  taux_g: number;
  taux_f: number;
  taux_t: number;
  /** Moyenne pondérée /20 (Σ moyenne_sum / Σ présents). */
  moyenne: number;
  moyenne_sum: number;
}

/** En-tête institutionnel du document : single_iep=true → toutes les
 *  écoles relèvent d'UNE inspection (cas inspecteur/conseiller/directeur),
 *  l'en-tête porte son nom ; sinon en-tête générique DREN (les noms
 *  d'IEP apparaissent dans les sections du tableau). */
export interface GlobalSyntheseHeader {
  iep_name: string;
  iep_region: string;
  single_iep: boolean;
  inspector_name: string;
  inspector_phone: string;
  iep_bp: string;
  /** Nom du SECTEUR du conseiller connecté (vide pour les autres rôles) :
   *  le document porte « SECTEUR PÉDAGOGIQUE DE … » — chaque conseiller a
   *  les synthèses globales de SON secteur. */
  sector_name: string;
}

/** Réponse complète de GET /api/reports/global-synthese?month=&year=&group= */
export interface GlobalSyntheseData {
  month: number;
  year: number;
  /** Type de synthèse demandé : « cp1-cm1 » / « cm2 » (chaîne vide =
   *  mode historique toutes classes — plus utilisé par l'UI). */
  group: string;
  /** Libellé document du type (« CP1 AU CM1 » / « CM2 » — vide en
   *  historique) : suffixe du titre et du nom de fichier. */
  group_label: string;
  eval_label: string;
  /** Écoles du périmètre ayant une composition ce mois-là. */
  schools_count: number;
  /** Sessions « open » (données provisoires — avertissement UI + pied). */
  provisional_count: number;
  header: GlobalSyntheseHeader;
  schools: GlobalSyntheseSchoolRow[];
  totals: GlobalSyntheseTotals;
}

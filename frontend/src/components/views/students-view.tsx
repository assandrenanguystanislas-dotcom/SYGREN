"use client";

import { useState, useEffect, useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  Users,
  Plus,
  Pencil,
  Trash2,
  Loader2,
  Hash,
  Search,
  School as SchoolIcon,
  GraduationCap,
  Upload,
  FileText,
  FileSpreadsheet,
  ArrowLeftRight,
  CheckCircle2,
  AlertTriangle,
} from "lucide-react";

import {
  studentsApi,
  classesApi,
  schoolsApi,
  teachersApi,
} from "@/lib/api";
import { useAuthStore } from "@/lib/auth-store";
import { useCrudMutation } from "@/lib/use-crud-mutation";
import type {
  DecisionConseil,
  StudentWithClass,
  ClassWithDetails,
  SchoolWithStats,
} from "@/lib/types";
// Demande utilisateur : « rendre disponibles les différentes classes dans
// le formulaire partie classe (CP1-CP2-CE1-CE2-CM1-PS-GS-MS) » — les 9
// niveaux standard (maternelle + primaire) toujours accessibles.
import { STANDARD_CLASS_LEVELS } from "@/lib/types";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EntityDialog } from "@/components/entity-dialog";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { SchoolCombobox } from "@/components/school-combobox";
import { ClassCombobox } from "@/components/class-combobox";
// Task 53 — plage « Changement d'école » (transfert inter-établissements)
import { SchoolTransferSection } from "@/components/school-transfer-section";
import {
  SchoolTransferDialog,
  type TransferPerson,
} from "@/components/school-transfer-dialog";
import {
  ImportStudentsDialog,
  type ParsedStudent,
  convertGender,
} from "@/components/import-students-dialog";
import { cn } from "@/lib/utils";
// Task 73 — SÉLECTION DE LIGNES (cases à cocher) : hook partagé + barre
// d'actions orange (suppression en masse de la sélection ; mêmes
// boutons que le Fichier du personnel — Task 72).
import { SelectionActionsBar } from "@/components/selection-actions-bar";
import {
  deleteRowsInBatches,
  useRowSelection,
} from "@/lib/use-row-selection";

interface FormData {
  class_id: string;
  // Demande utilisateur : « liste déroulante où les noms des enseignants des
  // écoles concernés sont inscrits, de sorte à sélectionner l'enseignant et
  // la classe » — le maître choisi est affecté à la CLASSE à l'enregistrement
  // (PUT /api/classes, propriété de la classe — pas du payload élève) ; les
  // élèves inscrits apparaissent alors directement dans son module (RBAC).
  teacher_id: string; // "" = aucun / ne pas changer
  first_name: string;
  last_name: string;
  gender: "M" | "F";
  matricule: string; // fourni par le Ministère de l'Éducation (optionnel)
  birth_year: string; // année de naissance seule, ex: "2006" — state string (input), parse à la soumission ; "" = non renseignée
  // === Identité civile étendue (demande utilisateur) ===
  birth_day: string; // "1".."31" — "" = non renseigné
  birth_month: string; // "1".."12" — "" = non renseigné
  birth_place: string; // lieu de naissance
  nationality: string; // nationalité
  father_name: string; // nom et prénoms du père
  mother_name: string; // nom et prénoms de la mère
  acte_number: string; // n° de l'acte de naissance
  acte_date: string; // date de l'acte de naissance (input date → ISO, affiché jj/mm/aaaa)
  acte_place: string; // lieu d'établissement de l'acte
  // === Résultats de fin d'année (listes déroulantes) ===
  scolarite_cours: string; // "1".."10" — "" = non renseignée
  scolarite_totale: string; // "1".."10" — "" = non renseignée
  decision_conseil: string; // "A" | "R" | "ABD" — "" = pas encore statuée
}

const EMPTY: FormData = {
  class_id: "",
  teacher_id: "",
  first_name: "",
  last_name: "",
  gender: "M",
  matricule: "",
  birth_year: "",
  birth_day: "",
  birth_month: "",
  birth_place: "",
  nationality: "",
  father_name: "",
  mother_name: "",
  acte_number: "",
  acte_date: "",
  acte_place: "",
  scolarite_cours: "",
  scolarite_totale: "",
  decision_conseil: "",
};

// Mois de naissance (liste déroulante) — valeur = index + 1 (janvier = 1).
const MONTHS_FR = [
  "Janvier",
  "Février",
  "Mars",
  "Avril",
  "Mai",
  "Juin",
  "Juillet",
  "Août",
  "Septembre",
  "Octobre",
  "Novembre",
  "Décembre",
];

// === Saisie assistée depuis le fichier importé ===
// Demande utilisateur : « l'importation du fichier Excel doit aider à remplir
// directement les champs existants dans le formulaire Inscrire un élève ».

// « jj/mm/aaaa » (format produit par l'import Excel, cf. cellToDateStr) →
// « aaaa-mm-jj » (format de l'input <input type="date"> du formulaire).
// Déjà ISO → tel quel ; tout le reste (texte libre) → "" (à saisir).
function frToIsoDate(s: string): string {
  const t = (s || "").trim();
  const m = t.match(/^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})$/);
  if (m) {
    return `${m[3]}-${m[2].padStart(2, "0")}-${m[1].padStart(2, "0")}`;
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(t)) return t;
  return "";
}

// Ligne Excel parsée → FormData du formulaire « Inscrire un élève » :
// CHAQUE colonne reconnue du fichier pré-remplit le champ correspondant du
// formulaire. La classe du fichier est résolue par nom (insensible à la
// casse/espaces) parmi les classes de l'école ; introuvable → "" (l'utilisateur
// la choisit — le bouton « Inscrire l'élève » reste désactivé tant que la
// classe n'est pas définie). Scolarités/décision : non pré-remplies (absentes
// du fichier d'import).
function formFromParsed(p: ParsedStudent, classes: ClassWithDetails[]): FormData {
  const key = p.class_name.trim().toUpperCase().replace(/\s+/g, "");
  const cls = classes.find(
    (c) => c.name.trim().toUpperCase().replace(/\s+/g, "") === key,
  );
  return {
    class_id: cls?.id ?? "",
    teacher_id: "", // le maître n'est pas dans le fichier importé — choisi dans la liste déroulante
    first_name: p.first_name,
    last_name: p.last_name,
    gender: convertGender(p.gender_raw) || "M",
    matricule: p.matricule,
    birth_year: p.birth_year ? String(p.birth_year) : "",
    birth_day: p.birth_day ? String(p.birth_day) : "",
    birth_month: p.birth_month ? String(p.birth_month) : "",
    birth_place: p.birth_place,
    nationality: p.nationality,
    father_name: p.father_name,
    mother_name: p.mother_name,
    acte_number: p.acte_number,
    acte_date: frToIsoDate(p.acte_date),
    acte_place: p.acte_place,
    scolarite_cours: "",
    scolarite_totale: "",
    decision_conseil: "",
  };
}

// Payload API : birth_year / scolarités sont des numbers (0 = non
// renseignée / effacer) ; decision_conseil "" = pas encore statuée / effacer.
type StudentPayload = Omit<
  FormData,
  | "birth_year"
  | "birth_day"
  | "birth_month"
  | "teacher_id" // affectation du maître → PUT /api/classes/{id}, pas le payload élève
  | "scolarite_cours"
  | "scolarite_totale"
  | "decision_conseil"
> & {
  birth_year: number;
  birth_day: number;
  birth_month: number;
  scolarite_cours: number;
  scolarite_totale: number;
  decision_conseil: DecisionConseil | "";
};

export function StudentsView() {
  // Année courante (colonne Âge indicative — le document officiel utilise
  // l'année de référence de la feuille « Résultats de fin d'année »).
  const currentYear = new Date().getFullYear();
  const user = useAuthStore((s) => s.user);
  // isAdmin : voit toutes les écoles (filtre École actif)
  // isDirector : son école est pré-sélectionnée (filtre École désactivé)
  // isTeacher : pas de filtre du tout, sa classe s'affiche directement
  // isConseiller : filtre École actif (backend scoppé à SON secteur)
  const isAdmin = user?.role === "admin";
  const isDirector = user?.role === "director";
  const isTeacher = user?.role === "teacher";
  const isConseiller = user?.role === "conseiller";
  // Gestion (inscrire / importer Excel / supprimer) : admin + director.
  // v8 (session 40) : le CONSEILLER n'y a pas droit — il corrige les
  // inscriptions existantes de son secteur, il ne crée ni ne supprime.
  const canManage = isAdmin || isDirector;
  // MODIFICATION (correction d'une erreur de saisie) : admin + director +
  // teacher — le tenant du cours peut corriger les élèves de SA classe
  // (nom, prénoms, année de naissance…) ; le scope est vérifié par le
  // backend (élève de sa classe uniquement, classe et matricule figés).
  // v8 (session 40) — demande : « je n'arrive pas à faire des corrections
  // sur des erreurs faites par les directeurs et leurs adjoints. exemple
  // sur des inscriptions » : le CONSEILLER corrige les élèves des écoles
  // de SON secteur (scope backend : élève ET classe cible du secteur).
  const canEdit = canManage || isTeacher || isConseiller;
  // INSCRIPTION (bouton « Inscrire un élève ») : admin + director + TEACHER
  // (demande utilisateur : « dans le module élèves, inscrire un élève, la
  // case des matricules n'apparaît pas — il faut ajouter »). Le tenant du
  // cours inscrit dans SA classe : la case MATRICULE (Ministère) lui est
  // désormais proposée à la CRÉATION (le backend CreateStudent l'accepte
  // déjà pour tous les rôles students:write). Le CONSEILLER n'inscrit pas
  // (403 backend — il corrige seulement les inscriptions existantes).
  const canCreate = canManage || isTeacher;
  // Task 53 — CHANGEMENT D'ÉCOLE : l'élève a changé d'établissement.
  // admin : toutes les écoles ; conseiller : les écoles de SON secteur
  // (la liste des écoles est déjà scopée par le backend). Le tenant du
  // cours et le directeur n'ont pas accès à la liste des autres écoles :
  // la plage ne leur est pas proposée (règle de gestion).
  const canTransfer = isAdmin || isConseiller;

  // === Filtres en cascade stricte ===
  // - admin : schoolFilter démarre à "" (vide) → doit choisir une école
  //   * tant qu'aucune école n'est choisie, le filtre classe est désactivé
  //     et la liste des élèves est vide (avec un message invitant à choisir)
  //   * une fois l'école choisie, "Toutes les classes" reste disponible pour
  //     voir l'effectif complet de l'école (Option A validée par l'utilisateur)
  // - director : schoolFilter = son école (figé, non modifiable)
  // - teacher : pas de filtre école ni classe (sa classe est chargée auto)
  const [search, setSearch] = useState("");
  const [schoolFilter, setSchoolFilter] = useState<string>(
    isDirector ? (user?.school_id ?? "") : "",
  );
  const [classFilter, setClassFilter] = useState("all");
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<StudentWithClass | null>(null);
  const [form, setForm] = useState<FormData>(EMPTY);
  const [deleteTarget, setDeleteTarget] = useState<StudentWithClass | null>(
    null,
  );
  // Task 73 — confirmation de la SUPPRESSION EN MASSE des élèves cochés.
  const [confirmBulkDelete, setConfirmBulkDelete] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  // Saisie assistée : lignes parsées du fichier + index courant. Non null =
  // le formulaire « Inscrire un élève » est pré-rempli depuis le fichier ;
  // après chaque inscription réussie, il avance automatiquement à la ligne
  // suivante (le fichier guide la saisie jusqu'à épuisement).
  const [importQueue, setImportQueue] = useState<ParsedStudent[] | null>(null);
  const [queueIdx, setQueueIdx] = useState(0);
  // Accès rapide aux niveaux (partie Classe) : niveau en cours de création
  // à la volée (spinner sur la chip correspondante, autres désactivées).
  const [creatingLevel, setCreatingLevel] = useState<string | null>(null);
  // Task 53 — dialog « Changement d'école » (élève à transférer).
  const [transferTarget, setTransferTarget] = useState<TransferPerson | null>(
    null,
  );

  // Task 53 — conversion d'un élève en cible de transfert.
  function toTransferPerson(s: StudentWithClass): TransferPerson {
    return {
      kind: "student",
      id: s.id,
      name: `${s.last_name} ${s.first_name}`,
      currentSchoolId: null, // StudentWithClass n'expose pas school_id
      currentSchoolName: s.school_name ?? null,
      currentClassName: s.class_name ?? null,
    };
  }

  // === Écoles (admin : toutes ; conseiller : SON secteur — scope backend,
  // handler ListSchools v6) ===
  const { data: schoolsData } = useQuery({
    queryKey: ["schools"],
    queryFn: () => schoolsApi.list(),
    enabled: isAdmin || isConseiller,
  });

  // === Classes : filtrées par école sélectionnée ===
  // Cascade stricte : on ne charge les classes QUE si une école est choisie
  // (admin ou conseiller) ou si l'utilisateur est director/teacher (école
  // implicite). Tant que schoolFilter est vide, on ne charge rien → le
  // select classe reste désactivé et vide.
  const hasSchoolSelected = schoolFilter !== "" && schoolFilter !== "all";
  const { data: classesData } = useQuery({
    queryKey: ["classes", "students-view", schoolFilter],
    queryFn: () =>
      classesApi.list({
        schoolId: hasSchoolSelected ? schoolFilter : undefined,
      }),
    // enabled si : admin ou conseiller a choisi une école, OU director (son
    // école est figée), OU teacher (le backend renvoie SES classes —
    // teacher_id ou repli cours tenu du dossier — pas besoin d'école). Le
    // conseiller ne reçoit que les classes de son secteur (ListClasses v6).
    enabled: isTeacher || (isDirector && !!user?.school_id) || ((isAdmin || isConseiller) && hasSchoolSelected),
  });

  // === Liste déroulante des enseignants (demande utilisateur) ===
  // « créer une liste déroulante dans le module Élève où les noms des
  // enseignants des écoles concernés sont inscrits, de sorte à sélectionner
  // l'enseignant et la classe ; dès lors les élèves inscrits iront
  // directement chez le maître concerné ». Le tenant du cours (teacher)
  // n'en a pas besoin : sa classe est fixée par le backend (teacher_id).
  // admin : personnel de l'école sélectionnée (nouveau filtre school_id du
  // backend ListTeachers) ; directeur : son école (scope automatique).
  // include_directors=true : le directeur peut aussi tenir une classe
  // (cahier des charges §3 Module 1) — même source que l'affectation du
  // module Classes.
  const canPickTeacher = canCreate && !isTeacher;
  const teacherScopeId = isDirector ? (user?.school_id ?? "") : schoolFilter;
  const { data: teachersData } = useQuery({
    queryKey: ["teachers", "students-view", teacherScopeId],
    queryFn: () =>
      teachersApi.list({
        includeDirectors: true,
        schoolId: isDirector ? undefined : teacherScopeId,
      }),
    enabled: canPickTeacher && (isDirector ? !!user?.school_id : hasSchoolSelected),
  });

  // === Élèves : le backend filtre déjà par rôle (RBAC) ===
  // - admin : doit avoir choisi une école (sinon pas de liste — cascade stricte)
  // - director : élèves de son école (école figée)
  // - teacher : élèves de SES classes (teacher_id OU repli cours tenu du
  //   dossier users.cours — cf. teacherClassCondition, helpers.go)
  // - conseiller (v8) : élèves des écoles de SON secteur — cascade stricte
  //   comme l'admin : il choisit d'abord une école de son secteur.
  // On passe classFilter au backend pour filtrer côté serveur (plus performant
  // que de filtrer côté client sur de grosses listes).
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["students", schoolFilter, classFilter],
    queryFn: () =>
      studentsApi.list({
        classId: classFilter !== "all" ? classFilter : undefined,
        schoolId: schoolFilter || undefined,
      }),
    // Cascade stricte : admin et conseiller doivent avoir choisi une école
    // pour charger les élèves. Director et teacher ont toujours leur scope
    // (RBAC backend).
    enabled: isTeacher || isDirector || ((isAdmin || isConseiller) && hasSchoolSelected),
  });

  const queryClient = useQueryClient();

  const createMut = useCrudMutation(studentsApi.create, {
    invalidateKeys: [["students"], ["classes"], ["schools"]],
    successMessage: "Élève inscrit avec succès",
    actionLabel: "Inscription",
  });
  const updateMut = useCrudMutation(
    (id: string, data: StudentPayload) => studentsApi.update(id, data),
    {
      invalidateKeys: [["students"]],
      successMessage: "Élève modifié avec succès",
      actionLabel: "Modification",
    },
  );
  const deleteMut = useCrudMutation(studentsApi.delete, {
    invalidateKeys: [["students"], ["classes"], ["schools"]],
    successMessage: "Élève supprimé",
    actionLabel: "Suppression",
  });

  // === Task 73 — SÉLECTION DE LIGNES (cases à cocher) ===
  // Ids des élèves AFFICHÉS (recherche locale courante) ; la sélection
  // suit la vue : les élèves disparus du dernier chargement réussi
  // sont décochés automatiquement (suppression, filtre). Câblé AVANT
  // les retours anticipés Loading/Error (règles des hooks).
  const allStudents = data?.students ?? [];
  const filtered = allStudents.filter((s) => {
    const mat = s.matricule ?? "";
    const matchSearch =
      !search ||
      s.first_name.toLowerCase().includes(search.toLowerCase()) ||
      s.last_name.toLowerCase().includes(search.toLowerCase()) ||
      mat.toLowerCase().includes(search.toLowerCase());
    return matchSearch;
  });
  const visibleIds = useMemo(() => filtered.map((s) => s.id), [filtered]);
  const selection = useRowSelection(visibleIds, !!data);

  // Task 73 — SUPPRESSION EN MASSE des élèves cochés : DELETE élève
  // par élève (endpoint existant) PAR LOTS de 25 requêtes ; bilan
  // succès / échecs toasté. Invalidation élèves + classes + écoles
  // (comptages), comme la suppression simple.
  const bulkDeleteMut = useMutation({
    mutationFn: (ids: string[]) =>
      deleteRowsInBatches(ids, (id) => studentsApi.delete(id)),
    onSuccess: ({ ok, failed }) => {
      queryClient.invalidateQueries({ queryKey: ["students"] });
      queryClient.invalidateQueries({ queryKey: ["classes"] });
      queryClient.invalidateQueries({ queryKey: ["schools"] });
      selection.clearSelection();
      setConfirmBulkDelete(false);
      if (failed === 0) {
        toast.success(
          ok === 1 ? "1 élève supprimé" : `${ok} élèves supprimés`,
        );
      } else {
        toast.warning(`${ok} élève(s) supprimé(s) — ${failed} échec(s)`, {
          description:
            "Certains élèves ont peut-être déjà été retirés — actualisez la page.",
        });
      }
    },
    onError: (error) => {
      setConfirmBulkDelete(false);
      toast.error("Suppression en masse échouée", {
        description:
          error instanceof Error ? error.message : "Erreur inattendue",
      });
    },
  });

  // Le tenant du cours (teacher) : son sélecteur de classe est masqué (il
  // n'a qu'une classe — chargée par le backend via teacher_id). On pré-remplit
  // donc class_id automatiquement à l'ouverture du formulaire d'inscription,
  // sinon le backend refuse la création (« class_id requis »).
  // NB : hook AVANT les retours anticipés Loading/Error (règles des hooks) —
  // on lit classesData directement (classes n'existe qu'après ces retours).
  const teacherClasses = classesData?.classes;
  useEffect(() => {
    if (
      isTeacher &&
      dialogOpen &&
      !editing &&
      !importQueue &&
      !form.class_id &&
      teacherClasses &&
      teacherClasses.length === 1
    ) {
      setForm((f) => (f.class_id ? f : { ...f, class_id: teacherClasses[0].id }));
    }
  }, [isTeacher, dialogOpen, editing, importQueue, form.class_id, teacherClasses]);

  function openCreate() {
    setForm(EMPTY);
    setEditing(null);
    setDialogOpen(true);
  }

  function openEdit(s: StudentWithClass) {
    setForm({
      class_id: s.class_id,
      teacher_id: "", // la liste maître est masquée en modification (création uniquement)
      first_name: s.first_name,
      last_name: s.last_name,
      gender: s.gender as "M" | "F",
      matricule: s.matricule ?? "",
      birth_year: s.birth_year != null ? String(s.birth_year) : "",
      birth_day: s.birth_day != null ? String(s.birth_day) : "",
      birth_month: s.birth_month != null ? String(s.birth_month) : "",
      birth_place: s.birth_place ?? "",
      nationality: s.nationality ?? "",
      father_name: s.father_name ?? "",
      mother_name: s.mother_name ?? "",
      acte_number: s.acte_number ?? "",
      acte_date: s.acte_date ?? "",
      acte_place: s.acte_place ?? "",
      scolarite_cours: s.scolarite_cours != null ? String(s.scolarite_cours) : "",
      scolarite_totale: s.scolarite_totale != null ? String(s.scolarite_totale) : "",
      decision_conseil: s.decision_conseil ?? "",
    });
    setEditing(s);
    setDialogOpen(true);
  }
  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    // birth_year / jour / mois / scolarités : "" (champ vide) → 0 → backend =
    // NULL (non renseignée / effacée). decision_conseil : "" → backend = NULL.
    const birth_year = form.birth_year ? parseInt(form.birth_year, 10) : 0;
    const birth_day = form.birth_day ? parseInt(form.birth_day, 10) : 0;
    const birth_month = form.birth_month ? parseInt(form.birth_month, 10) : 0;
    const scolarite_cours = form.scolarite_cours
      ? parseInt(form.scolarite_cours, 10)
      : 0;
    const scolarite_totale = form.scolarite_totale
      ? parseInt(form.scolarite_totale, 10)
      : 0;
    // Demande utilisateur : « les élèves inscrits iront directement chez le
    // maître concerné » — AVANT l'inscription, le maître choisi dans la liste
    // déroulante est affecté à la classe (PUT /api/classes — garde-fou même
    // école côté backend). Échec → arrêt (pas d'élève sans son maître),
    // erreur toastée.
    if (teacherAssignNeeded && form.class_id) {
      try {
        await classesApi.update(form.class_id, { teacher_id: form.teacher_id });
        queryClient.invalidateQueries({ queryKey: ["classes"] });
      } catch (err) {
        toast.error("Affectation du maître échouée", {
          description: err instanceof Error ? err.message : "Erreur inattendue",
        });
        return;
      }
    }
    // teacher_id ne fait PAS partie du payload élève (affectation du maître
    // = propriété de la CLASSE, via PUT /api/classes/{id}).
    const { teacher_id: _maitreChoisi, ...formSansMaitre } = form;
    const payload: StudentPayload = {
      ...formSansMaitre,
      birth_year,
      birth_day,
      birth_month,
      scolarite_cours,
      scolarite_totale,
      decision_conseil: form.decision_conseil as DecisionConseil | "",
    };
    try {
      if (editing) {
        await updateMut.mutateAsync([editing.id, payload]);
        setDialogOpen(false);
      } else {
        await createMut.mutateAsync([payload]);
        // Saisie assistée : inscription réussie → le formulaire se pré-remplit
        // automatiquement avec la ligne SUIVANTE du fichier importé (demande
        // « le fichier importé doit aider à compléter le formulaire »).
        // Dernière ligne (ou mode manuel) → on referme le dialogue.
        if (importQueue && queueIdx + 1 < importQueue.length) {
          const next = queueIdx + 1;
          setQueueIdx(next);
          // Saisie assistée : le maître choisi reste sélectionné pour la
          // ligne suivante (même école = généralement le même titulaire).
          setForm({
            ...formFromParsed(importQueue[next], classes),
            teacher_id: form.teacher_id,
          });
        } else {
          setImportQueue(null);
          setQueueIdx(0);
          setDialogOpen(false);
        }
      }
    } catch {
      /* toastée */
    }
  }
  async function onDelete() {
    if (!deleteTarget) return;
    try {
      await deleteMut.mutateAsync([deleteTarget.id]);
      setDeleteTarget(null);
    } catch {
      /* toastée */
    }
  }
  // === Accès rapide aux NIVEAUX (partie Classe du formulaire) ===
  // Demande : « rendre disponibles les différentes classes dans le
  // formulaire partie classe (CP1-CP2-CE1-CE2-CM1-PS-GS-MS) ». Les 9
  // niveaux standard sont TOUJOURS proposés : déjà créés dans l'école →
  // un clic sélectionne la classe ; absent → un clic CRÉE la classe
  // (POST /api/classes — droit classes:write = admin + direction, les
  // chips ne sont rendues qu'à canManage) puis la sélectionne. L'école
  // cible = filtre courant (directeur : son école figée ; admin : école
  // choisie). L'enseignant reste dans SA classe (pas de chips).
  async function quickLevel(lv: string) {
    const existing = classes.find((c) => c.name.toUpperCase() === lv);
    if (existing) {
      setForm((f) => ({ ...f, class_id: existing.id }));
      return;
    }
    if (!chipSchoolId || creatingLevel) return;
    setCreatingLevel(lv);
    try {
      const created = await classesApi.create({
        school_id: chipSchoolId,
        name: lv,
      });
      queryClient.invalidateQueries({ queryKey: ["classes"] });
      setForm((f) => ({ ...f, class_id: created.id }));
      toast.success(`Classe ${lv} créée`, {
        description: "Le nouvel élève sera inscrit dans cette classe.",
      });
    } catch (err) {
      toast.error(`Création de la classe ${lv} échouée`, {
        description: err instanceof Error ? err.message : "Erreur inattendue",
      });
    } finally {
      setCreatingLevel(null);
    }
  }

  // État de chargement (uniquement si une requête est réellement en cours)
  if (isLoading) return <LoadingState />;
  if (error) return <ErrorState message={(error as Error).message} />;

  const classes = classesData?.classes ?? [];
  const schools = (schoolsData?.schools ?? []) as SchoolWithStats[];

  // === Maître (demande utilisateur) : enseignant + classe sélectionnés ===
  const teachers = teachersData?.teachers ?? [];
  const selectedClass = classes.find((c) => c.id === form.class_id) ?? null;
  const selectedTeacher =
    teachers.find((t) => t.id === form.teacher_id) ?? null;
  // Vrai si l'enregistrement doit (ré)affecter le maître choisi à la classe
  // (création uniquement — la modification ne touche pas à l'affectation).
  const teacherAssignNeeded =
    !editing &&
    !!selectedTeacher &&
    !!selectedClass &&
    (selectedClass.teacher_id ?? "") !== form.teacher_id;
  // Cascade stricte : admin et conseiller doivent choisir une école avant de
  // voir quoi que ce soit (le conseiller ne voit que les écoles de son
  // secteur — le dropdown est alimenté par le backend scoped v6). Director
  // et teacher ont toujours leur scope (RBAC backend).
  const waitingForSchool = (isAdmin || isConseiller) && !hasSchoolSelected;

  // === Liste des candidats (document officiel « LISTE DES CANDIDATS ...
  // A L'EXAMEN DU CEPE », A4 paysage — image reçue de l'utilisateur) ===
  // Classe ciblée : la classe sélectionnée du filtre ; pour l'enseignant
  // (pas de filtre), son unique classe chargée par le backend (RBAC).
  const candidatsClassId =
    classFilter !== "all"
      ? classFilter
      : isTeacher && classes.length === 1
        ? classes[0].id
        : "";

  // École cible des chips de niveaux : le directeur a son école figée dans
  // schoolFilter ; l'admin doit avoir choisi une école (cascade stricte).
  const chipSchoolId = hasSchoolSelected ? schoolFilter : "";

  // Ouvre la route dédiée /liste-candidats-doc dans un nouvel onglet avec
  // le token — même pattern que les autres documents officiels. Accessible
  // à tout rôle qui accède au module Élèves.
  function openListeCandidats() {
    let token = "";
    try {
      const raw = localStorage.getItem("sygren-auth");
      if (raw) token = JSON.parse(raw)?.state?.token ?? "";
    } catch {
      /* token absent — l'API refusera, la page l'affichera */
    }
    const url = `${window.location.origin}/liste-candidats-doc?class=${encodeURIComponent(candidatsClassId)}&t=${encodeURIComponent(token)}`;
    window.open(url, "_blank");
  }

  // Saisie assistée : bouton « Inscrire » d'une ligne du preview d'import →
  // ouvre le formulaire « Inscrire un élève » PRÉ-REMPLI avec les valeurs de
  // cette ligne, puis avance automatique après chaque inscription (queue).
  function openCreateFromImport(rows: ParsedStudent[], idx: number) {
    setImportQueue(rows);
    setQueueIdx(idx);
    setForm(formFromParsed(rows[idx], classes));
    setEditing(null);
    setImportOpen(false); // referme le dialogue d'import
    setDialogOpen(true);
  }

  // Quitte le mode saisie assistée (bouton du bandeau) — le formulaire reste
  // ouvert avec ses valeurs courantes, mais l'avance automatique s'arrête.
  function stopImportQueue() {
    setImportQueue(null);
    setQueueIdx(0);
  }

  // Pour le directeur, on récupère le nom de son école (pour l'afficher
  // dans le filtre désactivé).
  const directorSchoolName = isDirector
    ? schools.find((s) => s.id === user?.school_id)?.name ?? "Mon école"
    : "";

  // Task 73 — aperçu des élèves cochés (confirmation de suppression en
  // masse) : les 3 premiers noms par ordre d'affichage.
  const selectedNamesSample = filtered
    .filter((s) => selection.selected.has(s.id))
    .slice(0, 3)
    .map((s) => `${s.first_name} ${s.last_name}`)
    .join(", ");

  return (
    <div className="space-y-4">
      {/* En-tête + filtres en cascade par rôle */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
                <Users className="w-4 h-4" />
              </div>
              <div>
                <h2 className="font-semibold text-base">Élèves</h2>
                <p className="text-xs text-muted-foreground">
                  {waitingForSchool
                    ? "Sélectionnez une école pour afficher les élèves"
                    : `${allStudents.length} élève(s) affiché(s)`
                      + (isTeacher ? " · votre classe" : "")
                      + (isDirector ? ` · ${directorSchoolName}` : "")
                      + (isConseiller ? " · écoles de votre secteur" : "")
                      + (isAdmin ? " · matricule fourni par le Ministère" : "")}
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              {/* Liste des candidats CEPE — document officiel A4 paysage
                  (image reçue de l'utilisateur) : nécessite une classe
                  précise (filtre classe, ou l'unique classe de
                  l'enseignant). Accessible à tout rôle du module. */}
              <Button
                onClick={openListeCandidats}
                size="sm"
                variant="outline"
                disabled={!candidatsClassId}
                className="shadow-sm"
                title={
                  !candidatsClassId
                    ? "Sélectionnez d'abord une classe précise"
                    : "Liste des candidats de la classe à l'examen du CEPE (document officiel A4 paysage)"
                }
              >
                <FileText className="w-4 h-4 mr-1.5" />
                Liste des candidats
              </Button>
              {/* Demande utilisateur : le tenant du cours doit aussi pouvoir
                  inscrire (le bouton était réservé admin + directeur) —
                  l'import Excel reste un flux direction/admin. */}
              {canCreate && (
                <Button onClick={openCreate} size="sm" className="shadow-sm">
                  <Plus className="w-4 h-4 mr-1.5" />
                  Inscrire un élève
                </Button>
              )}
              {canManage && (
                <Button
                  onClick={() => setImportOpen(true)}
                  size="sm"
                  variant="outline"
                  disabled={!schoolFilter}
                  className="shadow-sm"
                  title={!schoolFilter ? "Sélectionnez d'abord une école" : "Importer un fichier Excel d'élèves"}
                >
                  <Upload className="w-4 h-4 mr-1.5" />
                  Importer Excel
                </Button>
              )}
            </div>
          </div>
          {/* === Filtres en cascade (admin + conseiller + director) ===
              - admin : École (toutes) → Classe (cascade selon école)
              - conseiller (v8) : École (SON secteur — backend scoped) → Classe
              - director : École (figée = son école, désactivé) → Classe
              - teacher : aucun filtre (sa classe est chargée automatiquement
                par le backend via RBAC teacher_id) */}
          {(isAdmin || isConseiller || isDirector) && (
            <div className="flex flex-wrap items-end gap-3">
              {/* Filtre École (admin: toutes ; conseiller: son secteur —
                  backend scoped ; director: désactivé/figé) */}
              {(isAdmin || isConseiller) && (
                <div className="space-y-1.5 min-w-[200px] flex-1 max-w-[300px] min-w-0">
                  <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                    <SchoolIcon className="w-3 h-3" /> École
                  </label>
                  {/* v11 — les DEUX modes : bande déroulante scrollable
                      (~100 écoles) + saisie lettres/code (EntityCombobox).
                      Pas d'option "Toutes" — cascade stricte demandée. */}
                  <SchoolCombobox
                    schools={schools}
                    value={schoolFilter}
                    onChange={(v) => {
                      setSchoolFilter(v);
                      setClassFilter("all"); // reset classe quand école change
                    }}
                    placeholder="Choisir une école…"
                  />
                </div>
              )}
              {isDirector && (
                <div className="space-y-1.5 min-w-[200px] flex-1 max-w-[300px] min-w-0">
                  <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                    <SchoolIcon className="w-3 h-3" /> École
                  </label>
                  <Input
                    value={directorSchoolName}
                    disabled
                    className="bg-muted/50 text-muted-foreground"
                  />
                </div>
              )}

              {/* Filtre Classe (cascade selon école) ===
                  Désactivé tant qu'aucune école n'est sélectionnée (cascade
                  stricte). Une fois l'école choisie, "Toutes les classes"
                  reste disponible pour voir l'effectif complet (Option A). */}
              <div className="space-y-1.5 min-w-[160px] flex-1 max-w-[200px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <GraduationCap className="w-3 h-3" /> Classe
                </label>
                {/* v11 — même traitement hybride : déroulant + saisie */}
                <ClassCombobox
                  classes={classes}
                  value={classFilter}
                  onChange={setClassFilter}
                  disabled={!hasSchoolSelected || classes.length === 0}
                  allowEmpty
                  emptyValue="all"
                  emptyLabel="Toutes les classes"
                  placeholder={
                    hasSchoolSelected
                      ? "Toutes les classes"
                      : "Choisir une école d'abord"
                  }
                  emptyText="Aucune classe dans cette école."
                  groupLabel="Classes de l'école"
                />
              </div>

              {/* Recherche texte (toujours disponible) */}
              <div className="relative flex-1 min-w-[200px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1 mb-1.5">
                  <Search className="w-3 h-3" /> Rechercher
                </label>
                <div className="relative">
                  <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="Par nom ou matricule…"
                    className="pl-9"
                  />
                </div>
              </div>
            </div>
          )}
          {/* Teacher : juste la recherche (pas de filtre école/classe) */}
          {isTeacher && (
            <div className="flex flex-wrap items-end gap-3">
              <div className="relative flex-1 min-w-[200px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1 mb-1.5">
                  <Search className="w-3 h-3" /> Rechercher
                </label>
                <div className="relative">
                  <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="Par nom ou matricule…"
                    className="pl-9"
                  />
                </div>
              </div>
            </div>
          )}

          {/* Task 73 — BARRE D'ACTION DE LA SÉLECTION : visible dès
              qu'au moins un élève est coché — suppression en masse
              (admin + directeur) avec confirmation préalable. */}
          {canManage && selection.count > 0 && (
            <SelectionActionsBar
              label={`${selection.count} élève${selection.count > 1 ? "s" : ""} sélectionné${selection.count > 1 ? "s" : ""} sur ${filtered.length} affiché${filtered.length > 1 ? "s" : ""}`}
              deleting={bulkDeleteMut.isPending}
              onDelete={() => setConfirmBulkDelete(true)}
              onClear={selection.clearSelection}
            />
          )}
        </CardContent>
      </Card>

      {/* Task 53 — PLAGE « Changement d'école » : l'élève a changé
          d'établissement ? On le transfère vers une classe de sa nouvelle
          école (matricule et dossier conservés, transfert tracé au
          journal d'audit). La liste suit le filtre École courant. */}
      {canTransfer && (
        <SchoolTransferSection
          persons={allStudents.map(toTransferPerson)}
          entityLabel="un élève"
          onTransfer={setTransferTarget}
          emptyHint={
            hasSchoolSelected
              ? "Aucun élève dans cette école."
              : "Sélectionnez d'abord une école dans le filtre pour retrouver l'élève à transférer."
          }
        />
      )}

      {/* === État vide selon le contexte ===
          - admin sans école choisie : message "Sélectionnez une école"
          - liste vide (école choisie mais 0 élève) : EmptyState avec bouton créer
          - recherche sans résultat : message "Aucun élève ne correspond" */}
      {waitingForSchool ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <SchoolIcon className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium text-foreground">
              Sélectionnez une école pour afficher les élèves
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              Choisissez une école dans le filtre ci-dessus — la liste des
              classes se mettra à jour automatiquement.
            </p>
          </CardContent>
        </Card>
      ) : filtered.length === 0 ? (
        allStudents.length === 0 ? (
          <EmptyState onCreate={canCreate ? openCreate : undefined} />
        ) : (
          <Card className="border-dashed">
            <CardContent className="py-10 text-center text-muted-foreground">
              <Search className="w-6 h-6 mx-auto mb-2 opacity-50" />
              <p className="text-sm">Aucun élève ne correspond à votre recherche</p>
            </CardContent>
          </Card>
        )
      ) : (
        <Card className="border-border/60">
          <CardContent className="p-0">
            <div className="overflow-x-auto scroll-sygren">
              <Table>
                <TableHeader>
                  <TableRow>
                    {canManage && (
                      <TableHead className="w-[40px] text-center">
                        {/* Task 73 — « tout sélectionner » : coche tous
                            les élèves AFFICHÉS (recherche + filtres) ;
                            état indéterminé si la sélection est
                            partielle, re-clic = tout décocher. */}
                        <Checkbox
                          checked={
                            selection.allSelected
                              ? true
                              : selection.someSelected
                                ? "indeterminate"
                                : false
                          }
                          onCheckedChange={() => selection.toggleAllVisible()}
                          disabled={filtered.length === 0}
                          aria-label={
                            selection.allSelected
                              ? "Tout désélectionner"
                              : "Tout sélectionner"
                          }
                          title={
                            selection.allSelected
                              ? "Tout désélectionner"
                              : "Tout sélectionner"
                          }
                        />
                      </TableHead>
                    )}
                    <TableHead>Matricule</TableHead>
                    <TableHead>Nom</TableHead>
                    <TableHead>Prénom</TableHead>
                    <TableHead>Sexe</TableHead>
                    <TableHead>Naissance</TableHead>
                    <TableHead>Âge</TableHead>
                    <TableHead>Décision</TableHead>
                    <TableHead>Classe</TableHead>
                    <TableHead>École</TableHead>
                    {/* Actions : modification / suppression selon permissions.
                        La LISTE DES CANDIDATS (document officiel) est dans la
                        barre d'actions en tête de module. */}
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filtered.map((s) => (
                    <TableRow key={s.id} className="hover:bg-muted/40">
                      {canManage && (
                        <TableCell className="text-center">
                          {/* Task 73 — case de SÉLECTION de l'élève :
                              cochée → la barre orange d'actions
                              apparaît au-dessus du tableau. */}
                          <Checkbox
                            checked={selection.selected.has(s.id)}
                            onCheckedChange={(v) =>
                              selection.toggleOne(s.id, v === true)
                            }
                            aria-label={`Sélectionner ${s.first_name} ${s.last_name}`}
                          />
                        </TableCell>
                      )}
                      <TableCell>
                        <span
                          className={`font-mono text-xs px-2 py-1 rounded ${
                            s.matricule
                              ? "bg-muted"
                              : "bg-muted/40 text-muted-foreground italic"
                          }`}
                        >
                          {s.matricule || "N/A"}
                        </span>
                      </TableCell>
                      <TableCell
                        className={cn(
                          "font-medium",
                          // Noms des FILLES en rouge (convention des
                          // tableaux de classement — comme le document
                          // « RESULTATS DE FIN D'ANNEE »).
                          s.gender === "F" && "text-red-600 dark:text-red-400",
                        )}
                      >
                        {s.last_name}
                      </TableCell>
                      <TableCell
                        className={cn(
                          s.gender === "F" && "text-red-600 dark:text-red-400",
                        )}
                      >
                        {s.first_name}
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant="outline"
                          className={
                            s.gender === "M"
                              ? "border-blue-200 bg-blue-50 text-blue-700"
                              : "border-pink-200 bg-pink-50 text-pink-700"
                          }
                        >
                          {s.gender}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-muted-foreground tabular-nums">
                        {s.birth_year ?? "—"}
                      </TableCell>
                      <TableCell className="tabular-nums">
                        {s.birth_year ? currentYear - s.birth_year : "—"}
                      </TableCell>
                      <TableCell>
                        {s.decision_conseil ? (
                          <Badge
                            variant="outline"
                            className={
                              s.decision_conseil === "A"
                                ? "border-emerald-200 bg-emerald-50 text-emerald-700"
                                : s.decision_conseil === "R"
                                  ? "border-amber-200 bg-amber-50 text-amber-700"
                                  : "border-rose-200 bg-rose-50 text-rose-700"
                            }
                          >
                            {s.decision_conseil}
                          </Badge>
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </TableCell>
                      <TableCell>{s.class_name ?? "—"}</TableCell>
                      <TableCell className="text-muted-foreground text-xs">
                        {s.school_name ?? "—"}
                      </TableCell>
                      <TableCell className="text-right">
                        <div className="flex items-center justify-end gap-1">
                          {canTransfer && (
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              title="Changer d'école (transfert vers un autre établissement)"
                              onClick={() => setTransferTarget(toTransferPerson(s))}
                            >
                              <ArrowLeftRight className="w-3.5 h-3.5" />
                            </Button>
                          )}
                          {canEdit && (
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              onClick={() => openEdit(s)}
                              title="Modifier l'élève (nom, prénoms, année de naissance…)"
                            >
                              <Pencil className="w-3.5 h-3.5" />
                            </Button>
                          )}
                          {canManage && (
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8 text-destructive hover:text-destructive"
                              onClick={() => setDeleteTarget(s)}
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      )}

      {canEdit && (
        <EntityDialog
          open={dialogOpen}
          onOpenChange={(o) => {
            setDialogOpen(o);
            if (!o) {
              // Fermeture du formulaire → sortie du mode saisie assistée.
              setImportQueue(null);
              setQueueIdx(0);
            }
          }}
          title={
            editing
              ? "Modifier l'élève"
              : importQueue
                ? `Inscrire un élève — fichier importé (${queueIdx + 1}/${importQueue.length})`
                : "Inscrire un élève"
          }
          description={
            editing
              ? isTeacher
                ? "Corrigez les informations de l'élève (le matricule et la classe ne sont pas modifiables par le tenant du cours)."
                : "Modifiez les informations de l'élève."
              : importQueue
                ? "Champs pré-remplis depuis le fichier Excel importé — vérifiez, complétez puis inscrivez : le formulaire passera à la ligne suivante."
                : "Le matricule est fourni par le Ministère de l'Éducation. Laissez vide si non disponible."
          }
          icon={Users}
          loading={createMut.isPending || updateMut.isPending}
        >
          <form onSubmit={onSubmit} className="space-y-4 pt-2">
            {/* === Bandeau saisie assistée (fichier importé) === */}
            {importQueue && !editing && (
              <div className="rounded-md border border-amber-200 bg-amber-50 dark:border-amber-900 dark:bg-amber-950/40 p-3 text-xs space-y-1.5">
                <p className="font-semibold text-amber-800 dark:text-amber-300 flex items-center gap-1.5">
                  <FileSpreadsheet className="w-3.5 h-3.5" />
                  Champs remplis depuis le fichier importé — ligne Excel {importQueue[queueIdx]?.row} ({queueIdx + 1}/{importQueue.length})
                </p>
                <p className="text-amber-700 dark:text-amber-400">
                  Vérifiez et complétez si besoin, puis cliquez « Inscrire l&apos;élève » :
                  le formulaire se pré-remplira automatiquement avec la ligne suivante du fichier.
                  {!form.class_id && (
                    <span className="font-semibold">
                      {' '}Classe « {importQueue[queueIdx]?.class_name} » introuvable dans cette école — sélectionnez-la ci-dessous avant d&apos;inscrire.
                    </span>
                  )}
                </p>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-6 text-[11px]"
                  onClick={stopImportQueue}
                >
                  Quitter le mode fichier
                </Button>
              </div>
            )}
            {/* Demande utilisateur : « la case des matricules n'apparaît
                pas — il faut ajouter ». Visible à la CRÉATION pour TOUS les
                rôles (y compris le tenant du cours — le backend CreateStudent
                accepte le matricule). En MODIFICATION, le matricule reste
                figé pour le tenant du cours (backend l'ignore) → masqué. */}
            {(!isTeacher || !editing) && (
              <div className="space-y-1.5">
                <Label htmlFor="student-matricule">Matricule (Ministère)</Label>
                <Input
                  id="student-matricule"
                  value={form.matricule}
                  onChange={(e) =>
                    setForm({ ...form, matricule: e.target.value })
                  }
                  placeholder="Laisser vide si non disponible — affiché « N/A »"
                />
                <p className="text-xs text-muted-foreground">
                  Numéro administratif fourni par le Ministère de l'Éducation. Optionnel.
                </p>
              </div>
            )}
            {/* === Demande utilisateur : LISTE DÉROULANTE DES ENSEIGNANTS ===
                « créer une liste déroulante dans le module Élève où les noms
                des enseignants des écoles concernés sont inscrits, de sorte à
                sélectionner l'enseignant et la classe ; dès lors les élèves
                inscrits iront directement chez le maître concerné ».
                Création uniquement (admin + directeur) ; le tenant du cours
                reste dans SA classe. À l'enregistrement, le maître choisi est
                affecté à la classe sélectionnée ci-dessous. */}
            {canPickTeacher && !editing && (
              <div className="space-y-1.5">
                <Label htmlFor="student-teacher">
                  Enseignant (maître de la classe)
                </Label>
                <Select
                  value={form.teacher_id || "none"}
                  onValueChange={(v) =>
                    setForm({ ...form, teacher_id: v === "none" ? "" : v })
                  }
                >
                  <SelectTrigger id="student-teacher">
                    <SelectValue
                      placeholder={
                        hasSchoolSelected || isDirector
                          ? "Choisir un enseignant…"
                          : "Choisir d'abord une école"
                      }
                    />
                  </SelectTrigger>
                  <SelectContent className="max-h-56">
                    <SelectItem value="none">— Aucun —</SelectItem>
                    {teachers.map((t) => (
                      <SelectItem key={t.id} value={t.id}>
                        {t.full_name}
                        {t.role === "director" ? " (directeur)" : ""}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p className="text-[11px] text-muted-foreground">
                  Noms des enseignants de l&apos;école concernée (adjoints au
                  directeur + directeur). À l&apos;enregistrement, le maître
                  choisi est affecté à la classe sélectionnée ci-dessous —
                  les élèves inscrits iront directement chez lui.
                </p>
              </div>
            )}
            {/* Classe : la création l'affiche pour TOUS les rôles. Le tenant
                du cours n'a qu'une classe (pré-remplie automatiquement) →
                affichée en lecture seule ; plusieurs classes → combobox.
                La modification reste masquée pour le tenant du cours (classe
                figée côté backend — inchangé). */}
            {(!isTeacher || !editing) && (
              <div className="space-y-1.5">
                <Label htmlFor="student-class">Classe</Label>
                {isTeacher && classes.length === 1 ? (
                  <Input
                    id="student-class"
                    value={
                      classes[0].school_name
                        ? `${classes[0].name} — ${classes[0].school_name}`
                        : classes[0].name
                    }
                    disabled
                    className="bg-muted/50 text-muted-foreground"
                  />
                ) : (
                  <>
                    {/* v11 — bande déroulante + recherche (nom de classe ou
                        d'école) ; l'école reste affichée à droite de la ligne */}
                    <ClassCombobox
                      id="student-class"
                      classes={classes}
                      value={form.class_id}
                      onChange={(v) => setForm({ ...form, class_id: v })}
                      withSchoolName
                      placeholder="Choisir une classe…"
                      emptyText="Aucune classe disponible."
                    />
                    {classes.length === 0 && (
                      <p className="text-xs text-destructive">
                        Aucune classe disponible — créez-en une d'abord.
                      </p>
                    )}
                    {/* Demande : enseignant + classe sélectionnés ensemble —
                        rappel du maître actuel de la classe choisie et de ce
                        qui se passera à l'enregistrement (affectation ou
                        remplacement). */}
                    {!editing && canPickTeacher && selectedClass && (
                      selectedTeacher ? (
                        (selectedClass.teacher_id ?? "") ===
                        selectedTeacher.id ? (
                          <p className="text-[11px] text-emerald-700 flex items-start gap-1">
                            <CheckCircle2 className="w-3 h-3 mt-0.5 shrink-0" />
                            {selectedTeacher.full_name} est déjà le maître de
                            la classe {selectedClass.name}.
                          </p>
                        ) : (
                          <p className="text-[11px] text-amber-700 flex items-start gap-1">
                            <AlertTriangle className="w-3 h-3 mt-0.5 shrink-0" />
                            {selectedClass.teacher_name
                              ? `La classe ${selectedClass.name} est actuellement tenue par ${selectedClass.teacher_name}. À l'enregistrement, ${selectedTeacher.full_name} deviendra le maître de cette classe.`
                              : `${selectedTeacher.full_name} sera affecté(e) comme maître de la classe ${selectedClass.name} à l'enregistrement — les élèves inscrits iront directement chez lui.`}
                          </p>
                        )
                      ) : (
                        <p className="text-[11px] text-muted-foreground">
                          {selectedClass.teacher_name
                            ? `Maître actuel de la classe ${selectedClass.name} : ${selectedClass.teacher_name}.`
                            : `La classe ${selectedClass.name} n'a pas encore de maître — sélectionnez un enseignant ci-dessus pour l'affecter à l'enregistrement.`}
                        </p>
                      )
                    )}
                  </>
                )}
                {/* Demande : « rendre disponibles les différentes classes
                    dans le formulaire partie classe (CP1-CP2-CE1-CE2-CM1-
                    PS-GS-MS) » — les 9 niveaux TOUJOURS accessibles : déjà
                    créés → sélection immédiate ; absents → création à la
                    volée puis sélection (droit classes:write = admin +
                    direction). L'enseignant reste dans sa classe. */}
                {canManage && !editing && chipSchoolId && (
                  <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                    <span className="text-[11px] text-muted-foreground shrink-0">
                      Niveaux :
                    </span>
                    {STANDARD_CLASS_LEVELS.map((lv) => {
                      const existing = classes.find(
                        (c) => c.name.toUpperCase() === lv,
                      );
                      const isSelected =
                        !!existing && form.class_id === existing.id;
                      const busy = creatingLevel === lv;
                      return (
                        <button
                          key={lv}
                          type="button"
                          disabled={!!creatingLevel}
                          onClick={() => quickLevel(lv)}
                          title={
                            existing
                              ? `Sélectionner la classe ${lv}`
                              : `Créer la classe ${lv} puis l'affecter à l'élève`
                          }
                          className={cn(
                            "inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors disabled:opacity-60",
                            isSelected
                              ? "border-primary bg-primary text-primary-foreground"
                              : existing
                                ? "border-border bg-background hover:bg-muted"
                                : "border-dashed border-primary/50 text-primary/80 hover:bg-primary/5",
                          )}
                        >
                          {busy ? (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          ) : (
                            !existing && <Plus className="w-3 h-3" />
                          )}
                          {lv}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-lastname">Nom</Label>
                <Input
                  id="student-lastname"
                  value={form.last_name}
                  onChange={(e) =>
                    setForm({ ...form, last_name: e.target.value })
                  }
                  required
                  autoFocus
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-firstname">Prénom</Label>
                <Input
                  id="student-firstname"
                  value={form.first_name}
                  onChange={(e) =>
                    setForm({ ...form, first_name: e.target.value })
                  }
                  required
                />
              </div>
            </div>
            {/* === Naissance : jour + mois + année (demande utilisateur) === */}
            <div className="grid grid-cols-3 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-birth-day">Jour</Label>
                <Select
                  value={form.birth_day}
                  onValueChange={(v) => setForm({ ...form, birth_day: v })}
                >
                  <SelectTrigger id="student-birth-day">
                    <SelectValue placeholder="—" />
                  </SelectTrigger>
                  <SelectContent className="max-h-56">
                    {Array.from({ length: 31 }, (_, k) => (
                      <SelectItem key={k + 1} value={String(k + 1)}>
                        {k + 1}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-birth-month">Mois</Label>
                <Select
                  value={form.birth_month}
                  onValueChange={(v) => setForm({ ...form, birth_month: v })}
                >
                  <SelectTrigger id="student-birth-month">
                    <SelectValue placeholder="—" />
                  </SelectTrigger>
                  <SelectContent className="max-h-56">
                    {MONTHS_FR.map((m, i) => (
                      <SelectItem key={i + 1} value={String(i + 1)}>
                        {m}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-birth-year">Année de naissance</Label>
                <Input
                  id="student-birth-year"
                  value={form.birth_year}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      birth_year: e.target.value.replace(/[^0-9]/g, "").slice(0, 4),
                    })
                  }
                  placeholder="Ex : 2006"
                  inputMode="numeric"
                  autoComplete="off"
                />
                <p className="text-[11px] text-muted-foreground">
                  Optionnel — définit l&apos;âge dans les Résultats de fin
                  d&apos;année.
                </p>
              </div>
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-gender">Sexe</Label>
                <Select
                  value={form.gender}
                  onValueChange={(v) =>
                    setForm({ ...form, gender: v as "M" | "F" })
                  }
                >
                  <SelectTrigger id="student-gender">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="M">Masculin</SelectItem>
                    <SelectItem value="F">Féminin</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-nationality">Nationalité</Label>
                <Input
                  id="student-nationality"
                  value={form.nationality}
                  onChange={(e) =>
                    setForm({ ...form, nationality: e.target.value })
                  }
                  placeholder="Ex : Ivoirienne"
                  autoComplete="off"
                />
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="student-birth-place">Lieu de naissance</Label>
              <Input
                id="student-birth-place"
                value={form.birth_place}
                onChange={(e) =>
                  setForm({ ...form, birth_place: e.target.value })
                }
                placeholder="Ex : Yamoussoukro"
                autoComplete="off"
              />
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-father">Père</Label>
                <Input
                  id="student-father"
                  value={form.father_name}
                  onChange={(e) =>
                    setForm({ ...form, father_name: e.target.value })
                  }
                  placeholder="Nom et prénoms du père"
                  autoComplete="off"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-mother">Mère</Label>
                <Input
                  id="student-mother"
                  value={form.mother_name}
                  onChange={(e) =>
                    setForm({ ...form, mother_name: e.target.value })
                  }
                  placeholder="Nom et prénoms de la mère"
                  autoComplete="off"
                />
              </div>
            </div>
            <div className="grid grid-cols-3 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-acte-number">N° acte de naissance</Label>
                <Input
                  id="student-acte-number"
                  value={form.acte_number}
                  onChange={(e) =>
                    setForm({ ...form, acte_number: e.target.value })
                  }
                  placeholder="Ex : 1234/2020"
                  autoComplete="off"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-acte-date">Date de l&apos;acte</Label>
                <Input
                  id="student-acte-date"
                  type="date"
                  value={form.acte_date}
                  onChange={(e) =>
                    setForm({ ...form, acte_date: e.target.value })
                  }
                  autoComplete="off"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-acte-place">Lieu de l&apos;acte</Label>
                <Input
                  id="student-acte-place"
                  value={form.acte_place}
                  onChange={(e) =>
                    setForm({ ...form, acte_place: e.target.value })
                  }
                  placeholder="Centre d'état civil où l'acte est établi"
                  autoComplete="off"
                />
              </div>
            </div>
            {/* === Résultats de fin d'année — listes déroulantes === */}
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="student-scolarite-cours">
                  Scolarité dans le cours
                </Label>
                <Select
                  value={form.scolarite_cours}
                  onValueChange={(v) =>
                    setForm({ ...form, scolarite_cours: v })
                  }
                >
                  <SelectTrigger id="student-scolarite-cours">
                    <SelectValue placeholder="—" />
                  </SelectTrigger>
                  <SelectContent className="max-h-56">
                    <SelectGroup>
                      <SelectLabel>Scolarité dans le cours (1 → 10)</SelectLabel>
                      {Array.from({ length: 10 }, (_, k) => (
                        <SelectItem key={k + 1} value={String(k + 1)}>
                          {k + 1}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <p className="text-[11px] text-muted-foreground">
                  Années passées dans l&apos;école.
                </p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="student-scolarite-totale">
                  Scolarité totale
                </Label>
                <Select
                  value={form.scolarite_totale}
                  onValueChange={(v) =>
                    setForm({ ...form, scolarite_totale: v })
                  }
                >
                  <SelectTrigger id="student-scolarite-totale">
                    <SelectValue placeholder="—" />
                  </SelectTrigger>
                  <SelectContent className="max-h-56">
                    <SelectGroup>
                      <SelectLabel>Scolarité totale (1 → 10)</SelectLabel>
                      {Array.from({ length: 10 }, (_, k) => (
                        <SelectItem key={k + 1} value={String(k + 1)}>
                          {k + 1}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <p className="text-[11px] text-muted-foreground">
                  Toutes écoles confondues.
                </p>
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="student-decision-conseil">
                Décision du conseil des maîtres
              </Label>
              <Select
                value={form.decision_conseil}
                onValueChange={(v) => setForm({ ...form, decision_conseil: v })}
              >
                <SelectTrigger
                  id="student-decision-conseil"
                  className="w-full sm:w-64"
                >
                  <SelectValue placeholder="—" />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectLabel>
                      Décision (A = Admis · R = Redoublant · ABD = Abandon)
                    </SelectLabel>
                    <SelectItem value="A">A</SelectItem>
                    <SelectItem value="R">R</SelectItem>
                    <SelectItem value="ABD">ABD</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
              <p className="text-[11px] text-muted-foreground">
                Statuée en fin d&apos;année — les A et R alimentent
                automatiquement le tableau Admis / Redoublants du document.
              </p>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => setDialogOpen(false)}
              >
                Annuler
              </Button>
              <Button type="submit" disabled={!form.class_id}>
                {editing ? "Enregistrer" : "Inscrire l'élève"}
              </Button>
            </div>
          </form>
        </EntityDialog>
      )}

      {/* Task 53 — Changement d'école : transfert guidé (école cible →
          classe cible → confirmation). */}
      <SchoolTransferDialog
        person={transferTarget}
        open={!!transferTarget}
        onOpenChange={(o) => !o && setTransferTarget(null)}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
        title="Supprimer l'élève ?"
        description={
          deleteTarget
            ? `Supprimer "${deleteTarget.first_name} ${deleteTarget.last_name}" (${deleteTarget.matricule}) ? Cette action est irréversible.`
            : ""
        }
        confirmLabel="Supprimer"
        destructive
        icon={Trash2}
        onConfirm={onDelete}
        loading={deleteMut.isPending}
      />

      {/* Task 73 — confirmation de la SUPPRESSION EN MASSE des élèves
          cochés : le compte total + les 3 premiers noms rappelés
          pour éviter toute erreur de sélection. */}
      <ConfirmDialog
        open={confirmBulkDelete}
        onOpenChange={setConfirmBulkDelete}
        title="Supprimer les élèves sélectionnés ?"
        description={
          selection.count > 0
            ? `${selection.count} élève${selection.count > 1 ? "s" : ""} sera${
                selection.count > 1 ? "nt" : ""
              } définitivement supprimé${selection.count > 1 ? "s" : ""}${
                selectedNamesSample ? ` : ${selectedNamesSample}` : ""
              }.`
            : ""
        }
        confirmLabel="Supprimer"
        destructive
        icon={Trash2}
        onConfirm={() => bulkDeleteMut.mutate([...selection.selected])}
        loading={bulkDeleteMut.isPending}
      />

      {/* === Import Excel d'élèves (bulk + saisie assistée) ===
          Le directeur (ou admin avec école sélectionnée) importe un .xls/.xlsx
          (matricule, nom, prenoms, sexe, niveau + état civil) → SheetJS parse →
          preview → POST /api/students/bulk (skip doublons, niveau→class_id),
          OU bouton « Inscrire » d'une ligne → formulaire « Inscrire un élève »
          pré-rempli avec CETTE ligne, avance automatique ligne suivante. */}
      <ImportStudentsDialog
        open={importOpen}
        onOpenChange={setImportOpen}
        schoolId={schoolFilter}
        onRegisterRow={openCreateFromImport}
        onImported={() => {
          // Rafraîchir la liste des élèves + classes (effectifs mis à jour).
          refetch();
          // Invalider aussi les queries classes (student_count change).
          queryClient.invalidateQueries({ queryKey: ["classes"] });
        }}
      />
    </div>
  );
}

function LoadingState() {
  return (
    <Card>
      <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
        <Loader2 className="w-6 h-6 animate-spin text-primary" />
        <p className="text-sm">Chargement des élèves…</p>
      </CardContent>
    </Card>
  );
}

function ErrorState({ message }: { message: string }) {
  return (
    <Card className="border-destructive/40">
      <CardContent className="py-10 text-center">
        <p className="text-sm text-destructive font-medium">
          Impossible de charger les élèves
        </p>
        <p className="text-xs text-muted-foreground mt-1">{message}</p>
      </CardContent>
    </Card>
  );
}

function EmptyState({ onCreate }: { onCreate?: () => void }) {
  return (
    <Card className="border-dashed">
      <CardContent className="py-12 text-center">
        <Hash className="w-8 h-8 mx-auto mb-2 opacity-50" />
        <p className="text-sm font-medium">Aucun élève inscrit</p>
        <p className="text-xs text-muted-foreground mt-1 mb-4">
          {onCreate
            ? "Inscrivez vos premiers élèves. Le matricule est optionnel (fourni par le Ministère)."
            : "Les élèves inscrits apparaîtront ici."}
        </p>
        {onCreate && (
          <Button onClick={onCreate} size="sm">
            <Plus className="w-4 h-4 mr-1.5" />
            Inscrire un élève
          </Button>
        )}
      </CardContent>
    </Card>
  );
}

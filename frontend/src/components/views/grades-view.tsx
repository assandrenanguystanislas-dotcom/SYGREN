"use client";

import { useMemo, useState, useCallback, useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ClipboardList,
  Loader2,
  Save,
  Check,
  AlertCircle,
  Lock,
  CloudUpload,
  Calendar,
  School,
  GraduationCap,
  MapPin,
  ShieldOff,
  Eraser,
  Trash2,
  Sigma,
  UserCog,
} from "lucide-react";
import { toast } from "sonner";

import {
  sessionsApi,
  studentsApi,
  subjectsApi,
  gradesApi,
  gradeScalesApi,
  schoolsApi,
  classesApi,
  examCentersApi,
} from "@/lib/api";
import { useAuthStore } from "@/lib/auth-store";
import { useAutoSave, buildGradesMap, type SaveStatus } from "@/lib/use-autosave";
import { monthLabel, SESSION_STATUS_CONFIG, evalTypeLabel } from "@/lib/session-utils";
import type {
  StudentWithClass,
  Subject,
  SessionWithDetails,
  ClassWithDetails,
  SchoolWithStats,
  Grade,
} from "@/lib/types";
import { parseLevels, subjectCoefficient } from "@/lib/types";
import { orderSubjectsForClass } from "@/lib/subject-order";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { SchoolCombobox } from "@/components/school-combobox";
import { ClassCombobox } from "@/components/class-combobox";
import { EntityCombobox, type ComboItem } from "@/components/entity-combobox";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { cn } from "@/lib/utils";

interface GradesGridProps {
  // Session sélectionnée (passée par la vue parent pour le mode "saisie enseignant")
  initialSessionId?: string;
  // Restreint la liste des sessions au type demandé :
  //   - "composition" : compositions (mensuelles + passage) — SANS les
  //     examens blancs (onglet Compositions → « Saisie des notes des
  //     compositions ») ;
  //   - "exam_blanc" : uniquement les examens blancs.
  restrictEvalType?: "composition" | "exam_blanc";
  // Intitulé affiché dans l'en-tête de la grille (ex : « Saisie des notes
  // des compositions ») — par défaut « Saisie des notes ».
  title?: string;
}

// === Moyenne « au fur et à mesure » — miroir exact de computeSessionResults ===
// FORMULE ÉCOLE : les notes ne se divisent PAS selon le coefficient.
//   CP et CE : Σ notes brutes / Σ coefficients          → /10
//     (« la somme des notes divisée par la somme des coefficients » — le CE
//     est ramené à l'échelle /10, demande utilisateur)
//   CM       : Σ notes brutes / (Σ coefficients / 2)    → /20
//     (« diviser par la MOITIÉ de la somme des coefficients » — ex CM :
//     45+37+25+15 = 122, coefs 5+5+5+2 = 17 → 122 / 8,5 = 14,35/20)
// Seules les matières DÉJÀ NOTÉES entrent dans les sommes — la moyenne se
// recalcule à chaque frappe et converge vers la moyenne finale de la session.
function liveAverage(
  studentId: string,
  level: string,
  subjects: Subject[],
  getVal: (studentId: string, subjectId: string) => number | null,
): {
  avg: number | null;
  graded: number;
  scale: number;
  total: number; // Σ notes brutes — colonne « Total des points » en direct
} {
  let totalNotes = 0;
  let totalCoef = 0;
  let graded = 0;
  for (const subj of subjects) {
    const v = getVal(studentId, subj.id);
    if (v === null) continue;
    totalNotes += v;
    totalCoef += subjectCoefficient(subj, level);
    graded++;
  }
  const isCm = level === "CM";
  const scale = isCm ? 20 : 10;
  if (graded === 0 || totalCoef <= 0)
    return { avg: null, graded, scale, total: totalNotes };
  const avg = isCm ? totalNotes / (totalCoef / 2) : totalNotes / totalCoef;
  return { avg, graded, scale, total: totalNotes };
}

// Formatage du total des points : entier sans décimales, sinon 2 décimales
// maximum sans zéro superflu (122 → « 122 », 122,5 → « 122.5 »).
function fmtPoints(n: number): string {
  if (Number.isInteger(n)) return String(n);
  return n.toFixed(2).replace(/\.?0+$/, "");
}

// Valeur sentinelle du filtre « Centres d'examens » pour « Hors centre »
// (Radix Select interdit les SelectItem avec value="").
const NO_CENTER = "__hors_centre__";

export function GradesGrid({ initialSessionId, restrictEvalType, title }: GradesGridProps) {
  const user = useAuthStore((s) => s.user);
  const queryClient = useQueryClient();

  // Approche A — la session couvre toute l'école. On a donc besoin de
  // filtrer par école (pour admin/inspector qui voient plusieurs écoles) et
  // par classe (l'enseignant ne saisit que pour SA classe, même si la
  // session est school-wide).
  const userSchoolId = user?.school_id ?? undefined;
  const isAdmin = user?.role === "admin";
  const isInspector = user?.role === "inspector";
  const isTeacher = user?.role === "teacher";
  // Examens blancs par CENTRE — le président (identité par CODE) choisit
  // son école dans la bande déroulante (écoles de SON centre, scope
  // serveur), puis une classe, puis la session de l'école.
  const isPresident = user?.role === "center_president";
  // Cascade stricte (même logique que students/results/bulletins)
  // - admin/inspector/président de centre : doivent choisir une école → puis une classe → puis une session
  // - director/teacher : école figée (RBAC backend) → choisissent une classe → session
  const needsSchoolSelect = isAdmin || isInspector || isPresident;

  // === Cascade : École → Classe → Session ===
  // schoolFilter démarre à "" (vide) pour admin/inspector → doit choisir
  const [schoolFilter, setSchoolFilter] = useState<string>(
    needsSchoolSelect ? "" : (userSchoolId ?? ""),
  );
  const [explicitClassFilter, setExplicitClassFilter] = useState<string | undefined>(
    undefined,
  );
  const [explicitSessionId, setExplicitSessionId] = useState<string | undefined>(
    initialSessionId,
  );

  // hasSchoolSelected : true si une école est choisie
  const hasSchoolSelected = schoolFilter !== "" && schoolFilter !== "all";

  // Écoles (admin/inspector : pour le filtre ; director/teacher : la leur)
  const { data: schoolsData } = useQuery({
    queryKey: ["schools", "grades-view"],
    queryFn: () => schoolsApi.list(),
    enabled: needsSchoolSelect,
  });
  const schools: SchoolWithStats[] = schoolsData?.schools ?? [];

  // Détermine l'école active pour le filtre des sessions/classes :
  // - director/teacher : leur école (user.school_id)
  // - admin/inspector : l'école choisie dans le filtre
  const activeSchoolId = hasSchoolSelected ? schoolFilter : undefined;

  // Charger les classes : seulement si une école est sélectionnée (cascade)
  const { data: classesData } = useQuery({
    queryKey: ["classes", "grades-view", activeSchoolId],
    queryFn: () => classesApi.list(activeSchoolId ? { schoolId: activeSchoolId } : undefined),
    enabled: !!activeSchoolId,
  });
  const classes: ClassWithDetails[] = classesData?.classes ?? [];

  // Auto-sélection de la classe de l'enseignant (adjoint(e) au directeur).
  // v26 — le backend renvoie SES classes uniquement : affectation explicite
  // (teacher_id) OU repli sur le cours tenu du dossier (users.cours — ex :
  // cours=CP1 → classe CP1 de son école). Priorité à la classe explicitement
  // affectée, sinon la première de ses classes ; il peut basculer entre SES
  // classes dans la liste déroulante ci-dessous (jamais les autres).
  const teacherClassId = useMemo(
    () =>
      isTeacher
        ? (classes.find((c) => c.teacher_id === user?.id) ?? classes[0])?.id
        : undefined,
    [classes, isTeacher, user?.id],
  );
  const classFilter: string = explicitClassFilter ?? teacherClassId ?? "all";
  const hasClassSelected = classFilter !== "all" && classFilter !== undefined;

  // Charger les sessions : seulement si une école est sélectionnée (cascade)
  const { data: sessionsData, isLoading: sessionsLoading } = useQuery({
    queryKey: ["sessions", "grades-view", activeSchoolId],
    queryFn: () => sessionsApi.list(activeSchoolId ? { school_id: activeSchoolId } : undefined),
    enabled: hasSchoolSelected,
  });

  // === Sessions EXAMEN BLANC GLOBALES (« chaque école ne doit pas avoir sa
  // session en ce qui concerne les examens blancs. Une seule session concerne
  // tous les centres donc toutes les écoles ») : chargées SANS école et
  // fusionnées dans la liste — la session globale est sélectionnable même
  // avant le choix d'une école (le filtre Centres d'examens prend le relais).
  const { data: globalSessionsData } = useQuery({
    queryKey: ["sessions", "grades-view", "global"],
    queryFn: () => sessionsApi.list({ global: true }),
    enabled: !isTeacher, // la saisie de l'examen blanc est faite par le chef de centre / directeur
  });

  // Cascade stricte : PAS d'auto-sélection de session.
  // L'utilisateur doit explicitement choisir une session dans le select.
  const sessions = useMemo(() => {
    const schoolSessions = sessionsData?.sessions ?? [];
    const globals = (globalSessionsData?.sessions ?? []).filter(
      (g) => !schoolSessions.some((s) => s.id === g.id),
    );
    const all = [...globals, ...schoolSessions].filter((s) =>
      // restrictEvalType (« Saisie des notes des compositions ») : les
      // compositions MENSUELLES + de PASSAGE — l'examen blanc a son écran
      // dédié (Centres d'examens / président de centre).
      restrictEvalType === "composition"
        ? s.eval_type !== "exam_blanc"
        : restrictEvalType === "exam_blanc"
          ? s.eval_type === "exam_blanc"
          : true,
    );
    return all.sort((a, b) =>
      a.year === b.year ? b.month - a.month : b.year - a.year,
    );
  }, [sessionsData, globalSessionsData, restrictEvalType]);
  const selectedSessionId = explicitSessionId;

  // Charger les détails de la session sélectionnée
  const selectedSession = sessions.find((s) => s.id === selectedSessionId);

  // Session GLOBALE : school_id vide — une seule session pour tous les
  // centres, le chef de centre OUVERT son centre dans la saisie des notes.
  const isGlobalSession = !!selectedSession && selectedSession.school_id === "";

  // Charger les exemptions de la session (pour skip les élèves exemptés)
  const { data: exemptionsData } = useQuery({
    queryKey: ["session-exemptions", selectedSessionId],
    queryFn: () => sessionsApi.listExemptions(selectedSessionId!),
    enabled: !!selectedSessionId,
  });
  const exemptions = exemptionsData?.exemptions ?? [];

  // Construire un set des class_id exemptés + un set des levels exemptés
  const exemptedClassIds = useMemo(
    () =>
      new Set(
        exemptions
          .map((e) => e.class_id ?? null)
          .filter((v): v is string => !!v),
      ),
    [exemptions],
  );
  const exemptedLevels = useMemo(
    () =>
      new Set(
        // Uniquement les exemptions PAR NIVEAU (class_id absent — miroir du
        // correctif serveur isExemptedList : CM1 et CM2 partagent le niveau
        // « CM », une exemption de classe CM1 ne doit PAS masquer le CM2).
        exemptions
          .filter((e) => !e.class_id)
          .map((e) => e.level ?? null)
          .filter((v): v is string => !!v),
      ),
    [exemptions],
  );

  // Charger les élèves :
  // - Si classFilter sélectionné : studentsApi.list(classFilter)
  // - Sinon : tous les élèves visibles (RBAC backend), filtrés côté client
  //   par les classes de l'école active
  const { data: studentsData } = useQuery({
    queryKey: ["students", "grades-view", classFilter, activeSchoolId],
    queryFn: () => studentsApi.list({
      classId: classFilter !== "all" ? classFilter : undefined,
      schoolId: activeSchoolId,
    }),
    enabled: !!selectedSessionId,
  });

  const { data: subjectsData } = useQuery({
    queryKey: ["subjects"],
    queryFn: () => subjectsApi.list(),
    enabled: !!selectedSessionId,
  });
  // Barèmes de notation (par niveau + exception par matière) — validation
  // dynamique de la saisie côté client, alignée sur le contrôle serveur.
  const { data: scalesData } = useQuery({
    queryKey: ["grade-scales"],
    queryFn: () => gradeScalesApi.list(),
  });
  const { data: gradesData, isLoading: gradesLoading } = useQuery({
    queryKey: ["grades", selectedSessionId],
    queryFn: () => gradesApi.list(selectedSessionId!),
    enabled: !!selectedSessionId,
  });

  // Hook d'auto-save (brouillon automatique)
  const autoSave = useAutoSave({
    sessionId: selectedSessionId ?? "",
    debounceMs: 800,
  });

  // Map des notes existantes + valeurs en attente
  const gradesMap = useMemo(
    () => buildGradesMap(gradesData?.grades ?? []),
    [gradesData],
  );

  // === Effacement complet des notes (demande utilisateur) ===
  //  - { type: "student" } : toutes les matières d'un élève (icône sur sa ligne)
  //  - { type: "all" } : toute la saisie (classe sélectionnée, ou toute
  //    la session si « Toutes les classes ») — bouton « Tout effacer »
  const [confirmWipe, setConfirmWipe] = useState<
    | null
    | { type: "all" }
    | { type: "student"; student: StudentWithClass }
  >(null);
  const [wiping, setWiping] = useState(false);

  // Valeur EFFECTIVE d'une cellule : modification en attente (frappe en cours,
  // non encore sauvegardée) sinon note en base — la moyenne se met à jour AU
  // FUR ET À MESURE que les notes sont saisies, sans attendre l'auto-save.
  const effectiveValue = useCallback(
    (studentId: string, subjectId: string): number | null => {
      const key = `${studentId}:${subjectId}`;
      const p = autoSave.pending[key];
      if (p) return p.value;
      const g = gradesMap[key];
      return g ? g.value : null;
    },
    [autoSave.pending, gradesMap],
  );

  // Filtrage des élèves :
  // - 1. Si pas de classFilter : ne garder que les élèves dont la classe
  //   appartient à l'école active (parmi les classes chargées).
  // - 2. Skip les élèves dont la classe est exemptée (par class_id ou par
  //   niveau — on lookup le niveau via la liste des classes).
  const allStudents = studentsData?.students ?? [];
  const classById = useMemo(() => {
    const m = new Map<string, ClassWithDetails>();
    for (const c of classes) m.set(c.id, c);
    return m;
  }, [classes]);
  const visibleStudents = useMemo(() => {
    return allStudents.filter((st) => {
      // 1. Filtre par école (via classes de l'école active)
      if (activeSchoolId) {
        const cls = classById.get(st.class_id);
        if (!cls) return false; // classe inconnue / hors école
      }
      // 2. Skip exemptés
      const cls = classById.get(st.class_id);
      const classLevel = cls?.level;
      if (st.class_id && exemptedClassIds.has(st.class_id)) return false;
      if (classLevel && exemptedLevels.has(classLevel)) return false;
      return true;
    });
  }, [allStudents, activeSchoolId, classById, exemptedClassIds, exemptedLevels]);

  // Filtrer les matières par niveau de la classe sélectionnée
  // (ex: CP1 → matières contenant "CP1" dans levels).
  // Approche A : on prend la classe sélectionnée dans le filtre, sinon la
  // 1ère classe de l'école active (pour admin qui veut tout voir).
  const selectedClass = useMemo(() => {
    if (classFilter !== "all") return classById.get(classFilter);
    return classes[0];
  }, [classFilter, classById, classes]);
  const className = selectedClass?.name ?? "";
  const allSubjects = subjectsData?.subjects ?? [];
  // Task 96 — ORDRE DE SAISIE PÉDAGOGIQUE des matières par classe (demande
  // utilisateur : « CM2 = Exploitation de Texte, Éveil au Milieu, Dictée,
  // Mathématiques, EPS ; CE1 et CE2 = Exploitation de Texte, Éveil au
  // Milieu, Dictée, Mathématiques ; CP1 et CP2 = Copie, Écriture, Dictée,
  // Expression écrite, Mathématiques, Dessin, EDHC, Lecture, Poésie/Chant »).
  // La liste venant du backend est alphabétique (name ASC) — on la réordonne
  // selon la liste canonique du niveau (lib/subject-order.ts) ; matières
  // inconnues conservées en fin de liste. En-tête, cellules de notes,
  // compteur de saisie et légende parcourent tous ce même tableau `subjects`.
  const subjects = orderSubjectsForClass(
    className
      ? allSubjects.filter((s) => parseLevels(s.levels).includes(className as never))
      : allSubjects,
    className,
  );

  // === Compteur de saisie EN DIRECT (demande utilisateur : « la moyenne au
  // fur et à mesure que les notes sont saisies ») — notes effectives (en
  // base + frappe en cours) / notes attendues. ===
  const expectedCount = visibleStudents.length * subjects.length;
  const enteredCount = useMemo(() => {
    let n = 0;
    for (const st of visibleStudents) {
      for (const subj of subjects) {
        if (effectiveValue(st.id, subj.id) !== null) n++;
      }
    }
    return n;
  }, [visibleStudents, subjects, effectiveValue]);

  // === Barème du niveau de la classe sélectionnée ===
  // Lookup identique au backend (getGradeScale) : exception (niveau+matière)
  // d'abord, sinon barème par défaut du niveau, sinon 0–20 (sécurité).
  const levelScales = useMemo(() => {
    const level = selectedClass?.level ?? "";
    const all = scalesData?.grade_scales ?? [];
    const def = all.find((s) => s.level === level && !s.subject_id) ?? null;
    const exceptions = new Map<string, { min: number; max: number }>();
    for (const s of all) {
      if (s.level === level && s.subject_id) {
        exceptions.set(s.subject_id, { min: s.min_score ?? 0, max: s.max_score });
      }
    }
    return { def, exceptions };
  }, [scalesData, selectedClass?.level]);

  const scaleFor = useCallback(
    (subjectId: string): { min: number; max: number } => {
      const exc = levelScales.exceptions.get(subjectId);
      if (exc) return exc;
      if (levelScales.def) {
        return { min: levelScales.def.min_score ?? 0, max: levelScales.def.max_score };
      }
      return { min: 0, max: 20 };
    },
    [levelScales],
  );

  const sessionStatus = selectedSession?.status;
  // canEdit : « la saisie des notes soit fermée qu'après validation »
  // (demande utilisateur) — open ET closed restent modifiables ; seul le
  // statut "validated" verrouille définitivement (draft = pas encore ouverte).
  // isLocked : quand la session est "validated", les notes sont verrouillées
  // définitivement — aucun utilisateur (même admin) ne peut les modifier.
  const isLocked = sessionStatus === "validated";
  const canEdit = !isLocked && (sessionStatus === "open" || sessionStatus === "closed");
  const cfg = sessionStatus
    ? SESSION_STATUS_CONFIG[sessionStatus as keyof typeof SESSION_STATUS_CONFIG]
    : null;

  // === EXAMEN BLANC — formulaire « Chef de centre » AVANT la saisie ===
  // Demande : « en ce qui concerne les examens blancs, avant la saisie des
  // notes faire ressortir un formulaire où on a nom et prénoms et les
  // différents centres d'examens — le chef de centre écrit son nom et
  // choisit son centre et de façon automatique son nom est inscrit dans la
  // case des noms dédiée aux directeurs d'école dans le module Résultats,
  // synthèses et relevés ».
  const isExamBlanc = selectedSession?.eval_type === "exam_blanc";
  const chefCentreName = (selectedSession?.chef_centre_name ?? "").trim();
  // Le formulaire est réservé à ceux qui saisissent les notes (RBAC backend
  // de PUT /chef-centre : admin + director/teacher de l'école) — l'inspecteur
  // consulte sans blocage ni formulaire.
  // Session GLOBALE : l'enseignant est hors jeu (saisie de l'examen blanc
  // faite par le chef de centre / le directeur — RBAC backend).
  const canManageChef =
    isAdmin || user?.role === "director" || (isTeacher && !isGlobalSession);

  // Centres d'examen pour le choix « son centre » : le directeur/l'enseignant
  // reçoit TOUS les centres de SON IEP (ListExamCenters), l'admin tous les
  // centres. Pré-sélection : le centre de rattachement de l'école (module
  // Écoles) quand il est connu.
  const { data: chefCentersData } = useQuery({
    queryKey: ["exam-centers", "grades-view", activeSchoolId ?? user?.school_id ?? ""],
    queryFn: () => examCentersApi.list(),
    enabled: isExamBlanc && (hasSchoolSelected || isGlobalSession),
  });

  // Centres d'examen OUVERTS dans la session globale (participation + chef
  // commun + écoles enclenchées — GET /api/sessions/{id}/centers).
  const { data: openedCentersData } = useQuery({
    queryKey: ["sessions", "centers", selectedSessionId],
    queryFn: () => sessionsApi.listCenters(selectedSessionId!),
    enabled: !!selectedSessionId && isExamBlanc && isGlobalSession,
  });
  const openedCenters = openedCentersData?.centers ?? [];
  const isCenterOpened = useCallback(
    (centerId: string) => openedCenters.some((c) => c.exam_center_id === centerId),
    [openedCenters],
  );
  const examCenters = chefCentersData?.exam_centers ?? [];
  const schoolCenterId = useMemo(() => {
    const school = schools.find(
      (s) => s.id === (activeSchoolId ?? user?.school_id),
    );
    return school?.exam_center_id ?? "";
  }, [schools, activeSchoolId, user?.school_id]);

  const [chefDialogOpen, setChefDialogOpen] = useState(false);
  const [chefNameInput, setChefNameInput] = useState("");
  const [chefCentreInput, setChefCentreInput] = useState("");
  const [savingChef, setSavingChef] = useState(false);
  // Une seule ouverture automatique par session (fermer sans enregistrer
  // n'ouvre pas en boucle — la carte de blocage reste le point d'entrée).
  const chefAutoOpenedFor = useRef<string | null>(null);

  // === FILTRE « CENTRES D'EXAMENS » (entre École et Classe) ===
  // « lorsque le chef de centre choisit le centre et écrit son nom, toutes
  // les écoles de ce centre s'affichent pour la saisie des notes » : le
  // filtre porte le centre de travail ; dès qu'un centre est choisi ET que
  // le chef est identifié, le filtre École liste LES ÉCOLES DU CENTRE et le
  // backend étend la saisie des examens blancs à ces écoles (sessions,
  // classes, élèves, notes — même centre d'examen uniquement).
  const [centreFilter, setCentreFilter] = useState("");

  // Écoles du centre choisi — partagées par le filtre « Centres d'examens »
  // (centreFilter) et le formulaire « Chef de centre » (chefCentreInput,
  // prioritaire quand la boîte de dialogue est ouverte).
  const centreContext =
    chefDialogOpen && chefCentreInput ? chefCentreInput : centreFilter;
  const { data: centreSchoolsData } = useQuery({
    queryKey: ["exam-centers", "schools", centreContext],
    queryFn: () => examCentersApi.listSchools(centreContext),
    enabled: centreContext !== "",
  });
  const centreSchools = centreSchoolsData?.schools ?? [];
  // Chef déjà désigné AU NIVEAU DU CENTRE (mémorisé par le formulaire) —
  // les sessions des autres écoles du centre sont d'office « identifiées ».
  const centreChefName = (
    centreSchoolsData?.exam_center?.chef_centre_name ?? ""
  ).trim();
  // Chef EFFECTIF : nom saisi sur la session (prioritaire), sinon chef du
  // centre — « son nom est inscrit sur tous les relevés de ce centre ».
  const effectiveChefName = chefCentreName || centreChefName;
  // Identité du chef manquante :
  //   - session rattachée à une école : nom de session OU chef du centre vide ;
  //   - session GLOBALE : AUCUN centre ouvert dans la session (« l'ouverture
  //     d'un centre enclenche toutes les écoles d'un centre avec un chef de
  //     centre commun ») — dès qu'UN centre est ouvert, la saisie se débloque
  //     (le chef choisit son centre dans le filtre Centres d'examens).
  const chefMissing = isExamBlanc
    ? isGlobalSession
      ? openedCenters.length === 0
      : effectiveChefName === ""
    : false;
  // Session globale : ré-ouvrir le filtre sur le centre du chef quand il est
  // déjà ouvert (l'admin/l'inspection choisit librement).
  useEffect(() => {
    if (!isGlobalSession || !isExamBlanc || openedCenters.length === 0) return;
    if (centreFilter !== "" && isCenterOpened(centreFilter)) return;
    if (centreFilter === "") {
      const own = openedCenters.find(
        (c) => c.exam_center_id === schoolCenterId,
      );
      setCentreFilter((own ?? openedCenters[0]).exam_center_id);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isGlobalSession, isExamBlanc, openedCenters.length, centreFilter, schoolCenterId]);

  useEffect(() => {
    if (
      isExamBlanc &&
      chefMissing &&
      selectedSessionId &&
      canManageChef &&
      chefAutoOpenedFor.current !== selectedSessionId
    ) {
      chefAutoOpenedFor.current = selectedSessionId;
      setChefNameInput("");
      setChefCentreInput(schoolCenterId);
      setChefDialogOpen(true);
    }
  }, [isExamBlanc, chefMissing, selectedSessionId, canManageChef, schoolCenterId]);

  // Session déjà identifiée avec un centre → le filtre « Centres d'examens »
  // suit automatiquement : les écoles du centre s'affichent sans re-choisir
  // (une session sans centre ne modifie pas le choix courant).
  useEffect(() => {
    const cid = selectedSession?.exam_center_id;
    if (cid) setCentreFilter(cid);
  }, [selectedSession?.id, selectedSession?.exam_center_id]);

  function openChefDialog() {
    setChefNameInput(effectiveChefName);
    setChefCentreInput(
      selectedSession?.exam_center_id ?? (centreFilter || schoolCenterId),
    );
    setChefDialogOpen(true);
  }

  // Changement du filtre « Centres d'examens ». Sortie du mode centre
  // (« Hors centre ») : le directeur revient à SON école (le filtre École
  // redevient fixe) — même traitement qu'un changement d'école classique.
  function handleCentreChange(id: string) {
    setCentreFilter(id);
    if (id === "" && !needsSchoolSelect && userSchoolId) {
      void handleSchoolChange(userSchoolId);
    }
  }

  async function saveChefCentre() {
    if (!selectedSessionId) return;
    const name = chefNameInput.trim();
    if (!name) {
      toast.error("Le nom & prénoms du chef de centre sont obligatoires");
      return;
    }
    if (isGlobalSession && !chefCentreInput) {
      toast.error("Choisissez votre centre d'examen", {
        description:
          "L'ouverture d'un centre enclenche toutes les écoles du centre pour la saisie des notes.",
      });
      return;
    }
    setSavingChef(true);
    try {
      if (isGlobalSession) {
        // Session GLOBALE : « l'ouverture d'un centre enclenche toutes les
        // écoles d'un centre avec un chef de centre commun à toutes les
        // écoles de ce centre » (POST /api/sessions/{id}/open-center).
        await sessionsApi.openCenter(selectedSessionId, {
          exam_center_id: chefCentreInput,
          chef_centre_name: name,
        });
        await queryClient.invalidateQueries({
          queryKey: ["sessions", "centers", selectedSessionId],
        });
        toast.success("Centre d'examen ouvert", {
          description:
            "Toutes les écoles du centre s'affichent pour la saisie des notes (CM2) — votre nom s'inscrit dans la case « Le Directeur » de leurs synthèses et relevés.",
        });
      } else {
        // Session rattachée à une école (historique) : formulaire chef simple.
        await sessionsApi.updateChefCentre(selectedSessionId, {
          chef_centre_name: name,
          exam_center_id: chefCentreInput || undefined,
        });
        toast.success("Chef de centre enregistré", {
          description:
            "Son nom apparaîtra automatiquement dans la case « Le Directeur » des synthèses et relevés de notes de cet examen blanc.",
        });
      }
      await queryClient.invalidateQueries({
        queryKey: ["sessions", "grades-view"],
      });
      // Le centre choisi devient le centre de travail du filtre
      // « Centres d'examens » — les écoles du centre s'affichent aussitôt
      // pour la saisie des notes (mode centre).
      setCentreFilter(chefCentreInput);
      setChefDialogOpen(false);
    } catch (e) {
      toast.error(
        isGlobalSession ? "Échec de l'ouverture du centre" : "Échec de l'enregistrement",
        {
          description: e instanceof Error ? e.message : "Réessayez…",
        },
      );
    } finally {
      setSavingChef(false);
    }
  }

  // Libellé du centre d'examen choisi (bannière + formulaire)
  const chefCentreLabel = (() => {
    const id = selectedSession?.exam_center_id || centreFilter;
    if (!id) return "";
    return examCenters.find((c) => c.id === id)?.name ?? "";
  })();

  // MODE CENTRE — « toutes les écoles de ce centre s'affichent pour la
  // saisie des notes » : le filtre École liste les écoles rattachées au
  // centre choisi (RBAC backend étendu aux examens blancs du même centre).
  // L'enseignant (adjoint) garde son école figée ; la grille reste bloquée
  // tant que le chef de centre n'est pas identifié.
  const centreMode =
    centreFilter !== "" && isExamBlanc && effectiveChefName !== "" && !isTeacher;
  const centreSchoolItems: ComboItem[] = useMemo(
    () =>
      centreSchools.map((s) => ({
        value: s.id,
        label: s.name,
        keywords: s.code ?? "",
        right: s.code ? (
          <span className="font-mono text-[10px] text-muted-foreground shrink-0">
            {s.code}
          </span>
        ) : undefined,
      })),
    [centreSchools],
  );

  // Effacement d'une cellule : note en attente → abandon ; note en base →
  // suppression serveur (DeleteGrade, moyennes recalculées) + retrait du
  // cache local (la moyenne live retombe immédiatement).
  const handleCellClear = useCallback(
    async (studentId: string, subjectId: string) => {
      const key = `${studentId}:${subjectId}`;
      const existing = gradesMap[key];
      autoSave.discardCell(studentId, subjectId);
      if (!existing) return; // rien en base — abandon de la pending suffit
      try {
        await gradesApi.delete(existing.id);
        // Retrait du cache local (setQueryData — pas de refetch nécessaire)
        queryClient.setQueryData<{ grades: Grade[]; count: number }>(
          ["grades", selectedSessionId],
          (old) =>
            old
              ? {
                  grades: old.grades.filter((g) => g.id !== existing.id),
                  count: Math.max(0, old.count - 1),
                }
              : old,
        );
        toast.success("Note effacée");
      } catch (e) {
        toast.error("Échec de l'effacement", {
          description: e instanceof Error ? e.message : "Réessayez…",
        });
      }
    },
    [autoSave, gradesMap, queryClient, selectedSessionId],
  );

  // Handler de saisie dans une cellule
  // Validation dynamique selon le barème du niveau + matière (ex : CP 1–10,
  // CE 1–30 avec Dictée 1–10, CM 2–50 avec Dictée 2–20 et EPS 5–20).
  // - à la frappe : on contrôle NaN et le PLAFOND (un préfixe de frappe reste
  //   toujours ≤ à la valeur finale — ex : « 2 » puis « 25 » en CM) ;
  // - au blur (onBlur) : on contrôle aussi le PLANCHER (un préfixe peut être
  //   provisoirement sous le minimum — ex : « 1 » en début de « 12 » en CM) ;
  // - cellule VIDÉE : la note est effacée complètement (suppression serveur).
  const handleCellChange = useCallback(
    (studentId: string, subjectId: string, rawValue: string) => {
      if (!canEdit || !selectedSessionId) return;
      // Valider : nombre ≤ plafond du barème, ou vide
      if (rawValue === "") {
        // Cellule vidée : « effacer complètement la note quand la saisie est
        // erronée » — abandon de la valeur en attente + suppression en base.
        void handleCellClear(studentId, subjectId);
        return;
      }
      const num = parseFloat(rawValue.replace(",", "."));
      const scale = scaleFor(subjectId);
      if (isNaN(num) || num > scale.max) {
        toast.error("Note invalide", {
          description:
            scale.min > 0
              ? `La note doit être comprise entre ${scale.min} et ${scale.max} (barème ${selectedClass?.level ?? ""})`
              : `La note doit être comprise entre 0 et ${scale.max}`,
        });
        return;
      }
      autoSave.updateCell(studentId, subjectId, num);
    },
    [autoSave, canEdit, selectedSessionId, scaleFor, selectedClass?.level, handleCellClear],
  );

  // Exécution de l'effacement en masse confirmé (ligne élève ou saisie entière)
  const executeWipe = async () => {
    if (!confirmWipe || !selectedSessionId) return;
    setWiping(true);
    try {
      const filters =
        confirmWipe.type === "student"
          ? { student_id: confirmWipe.student.id }
          : classFilter !== "all"
            ? { class_id: classFilter }
            : undefined; // toute la session (toutes les classes de l'école)
      const res = await gradesApi.bulkDelete(selectedSessionId, filters);
      // Purge locale : valeurs en attente + cache (refetch — l'utilisateur
      // ne saisit pas à cet instant, le rechargement est sans risque)
      autoSave.clearPending();
      await queryClient.invalidateQueries({ queryKey: ["grades"] });
      toast.success(
        res.deleted > 0
          ? `${res.deleted} note(s) effacée(s)`
          : "Aucune note à effacer",
      );
      setConfirmWipe(null);
    } catch (e) {
      toast.error("Échec de l'effacement", {
        description: e instanceof Error ? e.message : "Réessayez…",
      });
    } finally {
      setWiping(false);
    }
  };

  // Contrôle du PLANCHER au blur (valeur complète — plus de préfixe de frappe)
  const handleCellBlur = useCallback(
    (subjectId: string, rawValue: string) => {
      if (!canEdit) return;
      const raw = rawValue.trim();
      if (raw === "") return;
      const num = parseFloat(raw.replace(",", "."));
      if (isNaN(num)) return;
      const scale = scaleFor(subjectId);
      if (num < scale.min || num > scale.max) {
        toast.error("Note invalide", {
          description:
            scale.min > 0
              ? `La note doit être comprise entre ${scale.min} et ${scale.max} (barème ${selectedClass?.level ?? ""})`
              : `La note doit être comprise entre 0 et ${scale.max}`,
        });
      }
    },
    [canEdit, scaleFor, selectedClass?.level],
  );

  // Handler pour naviguer au clavier (Tab et Entrée)
  const handleKeyDown = (
    e: React.KeyboardEvent<HTMLInputElement>,
    rowIdx: number,
    colIdx: number,
    totalRows: number,
    totalCols: number,
  ) => {
    if (e.key === "Enter") {
      e.preventDefault();
      // Descendre d'une ligne
      const nextRow = Math.min(rowIdx + 1, totalRows - 1);
      const next = document.querySelector<HTMLInputElement>(
        `input[data-cell="${nextRow}-${colIdx}"]`,
      );
      next?.focus();
      next?.select();
    } else if (e.key === "Tab" && e.shiftKey) {
      // Tab arrière géré nativement
    }
  };

  // Flush avant changement de session
  const handleSessionChange = async (id: string) => {
    if (autoSave.pendingCount > 0) {
      await autoSave.flush();
    }
    setExplicitSessionId(id);
    await queryClient.invalidateQueries({ queryKey: ["grades"] });
  };

  // Handler changement école (admin/inspector) → reset session + class
  const handleSchoolChange = async (id: string) => {
    if (autoSave.pendingCount > 0) {
      await autoSave.flush();
    }
    setSchoolFilter(id);
    setExplicitSessionId(undefined);
    setExplicitClassFilter(undefined);
  };

  // Handler changement classe
  const handleClassChange = async (id: string) => {
    if (autoSave.pendingCount > 0) {
      await autoSave.flush();
    }
    setExplicitClassFilter(id);
    await queryClient.invalidateQueries({ queryKey: ["students", "grades-view"] });
  };

  // === États de la cascade stricte ===
  // La session Examen Blanc GLOBALE est sélectionnable SANS école : dès
  // qu'une session est choisie, la grille ne bloque plus sur le choix école.
  const waitingForSchool =
    needsSchoolSelect && !hasSchoolSelected && !selectedSessionId;
  const waitingForSession = hasSchoolSelected && !selectedSessionId;

  if (sessionsLoading && hasSchoolSelected) {
    return (
      <Card>
        <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
          <Loader2 className="w-6 h-6 animate-spin text-primary" />
          <p className="text-sm">Chargement des sessions…</p>
        </CardContent>
      </Card>
    );
  }

  return (
    <div className="space-y-4">
      {/* Sélecteur de session + indicateur de sauvegarde */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
                <ClipboardList className="w-4 h-4" />
              </div>
              <div>
                <h2 className="font-semibold text-base">{title ?? "Saisie des notes"}</h2>
                <p className="text-xs text-muted-foreground">
                  {waitingForSchool
                    ? "Sélectionnez une école pour commencer"
                    : waitingForSession
                      ? "Sélectionnez une session pour saisir les notes"
                      : `${visibleStudents.length} élève(s) × ${subjects.length} matière(s) = ${visibleStudents.length * subjects.length} notes attendues`}
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              {/* Compteur de saisie EN DIRECT — se met à jour à chaque frappe */}
              {selectedSessionId && expectedCount > 0 && (
                <Badge
                  variant="outline"
                  className={cn(
                    "text-xs font-medium",
                    enteredCount >= expectedCount
                      ? "bg-emerald-50 text-emerald-700 border-emerald-200"
                      : "bg-primary/5 text-primary border-primary/20",
                  )}
                >
                  {enteredCount} / {expectedCount} saisies
                </Badge>
              )}
              {/* Effacement complet de la saisie erronée (demande utilisateur) */}
              {canEdit && selectedSessionId && enteredCount > 0 && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setConfirmWipe({ type: "all" })}
                  disabled={wiping}
                  className="text-destructive border-destructive/30 hover:bg-destructive/10 hover:text-destructive"
                >
                  <Eraser className="w-3.5 h-3.5 mr-1" />
                  Tout effacer
                </Button>
              )}
              <SaveIndicator status={autoSave.status} pendingCount={autoSave.pendingCount} />
            </div>
          </div>

          {/* === Cascade stricte : École → CENTRES D'EXAMENS → Classe → Session ===
              (le filtre « Centres d'examens » — demandé « entre École et
              Classe » — devient actif sur les examens blancs) */}
          <div className="flex flex-wrap items-end gap-3">
            {/* Filtre École — MODE CENTRE : les écoles DU CENTRE choisi
                (« toutes les écoles de ce centre s'affichent pour la saisie
                des notes ») ; sinon admin/inspection choisissent librement,
                director/teacher restent sur leur école */}
            {centreMode ? (
              <div className="space-y-1.5 min-w-[180px] flex-1 max-w-[280px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <School className="w-3 h-3" /> École
                </label>
                <EntityCombobox
                  items={centreSchoolItems}
                  value={schoolFilter}
                  onChange={handleSchoolChange}
                  placeholder="École du centre…"
                  emptyText="Aucune école rattachée à ce centre."
                  groupLabel="Écoles du centre"
                />
              </div>
            ) : needsSchoolSelect ? (
              <div className="space-y-1.5 min-w-[180px] flex-1 max-w-[280px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <School className="w-3 h-3" /> École
                </label>
                {/* v11 — bande déroulante scrollable + recherche
                    (lettres du nom ou code ministériel) */}
                <SchoolCombobox
                  schools={schools}
                  value={schoolFilter}
                  onChange={handleSchoolChange}
                  placeholder="Choisir une école…"
                />
              </div>
            ) : (
              <div className="space-y-1.5 min-w-[180px] flex-1 max-w-[280px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <School className="w-3 h-3" /> École
                </label>
                <Input
                  value={schools.find((s) => s.id === user?.school_id)?.name ?? "Mon école"}
                  disabled
                  className="bg-muted/50 text-muted-foreground"
                />
              </div>
            )}

            {/* Filtre CENTRES D'EXAMENS — « entre École et Classe » dans la
                saisie des notes : le chef de centre choisit son centre et
                écrit son nom (formulaire), et toutes les écoles de ce centre
                s'affichent pour la saisie des notes (examens blancs). */}
            <div className="space-y-1.5 min-w-[170px] flex-1 max-w-[240px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <MapPin className="w-3 h-3" /> Centres d&apos;examens
              </label>
              <Select
                value={centreFilter || NO_CENTER}
                onValueChange={(v) => handleCentreChange(v === NO_CENTER ? "" : v)}
                disabled={!isExamBlanc || examCenters.length === 0}
              >
                <SelectTrigger className="w-full overflow-hidden">
                  <SelectValue
                    placeholder={
                      !isExamBlanc
                        ? "Examens blancs uniquement"
                        : examCenters.length === 0
                          ? "Aucun centre (module Écoles)"
                          : "Choisir un centre…"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_CENTER}>
                    — Hors centre d&apos;examen —
                  </SelectItem>
                  {examCenters.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name} ({c.school_count} école{c.school_count > 1 ? "s" : ""})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {isExamBlanc && centreFilter !== "" && (
                <p className="text-[11px] text-muted-foreground leading-tight">
                  {centreMode
                    ? `${centreSchools.length} école(s) du centre — à choisir dans le filtre École`
                    : effectiveChefName
                      ? isTeacher
                        ? "Saisie limitée à votre école et vos classes."
                        : "Choisissez l'école du centre dans le filtre École."
                      : "Identifiez le chef de centre pour saisir sur toutes les écoles."}
                </p>
              )}
            </div>

            {/* Filtre Classe (désactivé tant que pas d'école) */}
            <div className="space-y-1.5 min-w-[160px] flex-1 max-w-[220px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <GraduationCap className="w-3 h-3" /> Classe
              </label>
              {/* v11 — bande déroulante + recherche (même traitement) ;
                  l'enseignant n'a pas l'option « Toutes les classes » */}
              <ClassCombobox
                classes={classes}
                value={classFilter}
                onChange={handleClassChange}
                disabled={!hasSchoolSelected || classes.length === 0}
                allowEmpty={!isTeacher}
                emptyValue="all"
                emptyLabel="Toutes les classes"
                placeholder={
                  !hasSchoolSelected
                    ? "Choisir une école d'abord"
                    : "Choisir une classe…"
                }
                emptyText="Aucune classe dans cette école."
                groupLabel="Classes de l'école"
              />
            </div>

            {/* Filtre Session (désactivé tant que pas d'école) */}
            <div className="space-y-1.5 min-w-[220px] flex-1 max-w-[340px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <Calendar className="w-3 h-3" /> Session
              </label>
              <Select
                value={selectedSessionId ?? ""}
                onValueChange={handleSessionChange}
                disabled={sessions.length === 0}
              >
                <SelectTrigger className="w-full overflow-hidden">
                  <SelectValue
                    placeholder={
                      sessions.length === 0
                        ? !hasSchoolSelected
                          ? "Choisir une école (ou session Examen Blanc globale)"
                          : "Aucune session"
                        : "Choisir une session…"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {sessions.map((s: SessionWithDetails) => {
                    const c = SESSION_STATUS_CONFIG[s.status as keyof typeof SESSION_STATUS_CONFIG];
                    return (
                      <SelectItem key={s.id} value={s.id}>
                        {monthLabel(s.month)} {s.year} — {s.school_name || "École"} — {evalTypeLabel(s.eval_type)} N°{s.eval_number} ({c.label})
                      </SelectItem>
                    );
                  })}
                </SelectContent>
              </Select>
            </div>
            {cfg && (
              <Badge variant="outline" className={cn("text-xs", cfg.color)}>
                {cfg.label}
              </Badge>
            )}
            {exemptions.length > 0 && (
              <Badge
                variant="outline"
                className="text-xs bg-amber-50 text-amber-700 border-amber-200"
              >
                <ShieldOff className="w-3 h-3 mr-1" />
                {exemptions.length} exemption(s)
              </Badge>
            )}
          </div>
        </CardContent>
      </Card>

      {/* === États vides de la cascade stricte === */}
      {waitingForSchool ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <School className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium text-foreground">
              Sélectionnez une école pour afficher les classes et sessions
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              Choisissez une école dans le filtre ci-dessus — les classes et
              sessions associées s&apos;afficheront automatiquement.
            </p>
          </CardContent>
        </Card>
      ) : waitingForSession ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <Calendar className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium text-foreground">
              Sélectionnez une session pour saisir les notes
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              {sessions.length > 0
                ? `${sessions.length} session(s) disponible(s) — choisissez-en une dans le filtre ci-dessus.`
                : "Aucune session n'a été créée pour cette école. Le directeur doit ouvrir une session dans le module Évaluations."}
            </p>
          </CardContent>
        </Card>
      ) : null}

      {/* Bandeau d'avertissement selon le statut de la session ===
          - validated : rouge (verrouillage définitif, même admin ne peut plus modifier)
          - closed : ambre (saisie fermée, admin peut encore forcer)
          - draft : ambre (saisie pas encore ouverte) */}
      {selectedSession && sessionStatus !== "open" && (
        <Card className={isLocked ? "border-rose-300 bg-rose-50" : "border-amber-200 bg-amber-50"}>
          <CardContent className="py-3 flex items-center gap-2.5">
            <Lock className={cn("w-4 h-4 shrink-0", isLocked ? "text-rose-600" : "text-amber-600")} />
            <p className={cn("text-sm", isLocked ? "text-rose-800" : "text-amber-800")}>
              {sessionStatus === "closed" &&
                "Saisie clôturée — les notes restent modifiables jusqu'à la validation de la session."}
              {sessionStatus === "validated" &&
                "Session validée — les notes sont verrouillées définitivement. Aucune modification n'est possible (y compris pour l'administrateur)."}
              {sessionStatus === "draft" &&
                "Session en brouillon — la saisie n'est pas encore ouverte."}
            </p>
          </CardContent>
        </Card>
      )}

      {/* === EXAMEN BLANC — chef de centre ===
          - identité manquante + rôle autorisé : carte de blocage AVANT la
            saisie (le formulaire s'ouvre aussi automatiquement) ;
          - identité enregistrée : bannière verte nominative + bouton modifier. */}
      {selectedSession && isExamBlanc && chefMissing && canManageChef && (
        <Card className="border-dashed border-amber-300 bg-amber-50/60">
          <CardContent className="py-6 text-center">
            <UserCog className="w-8 h-8 mx-auto mb-3 text-amber-600" />
            <p className="text-sm font-medium text-foreground">
              {isGlobalSession
                ? "Examen Blanc (session globale) — ouvrez votre centre d'examen avant la saisie des notes"
                : "Examen Blanc — identifiez le chef de centre avant la saisie des notes"}
            </p>
            <p className="text-xs text-muted-foreground mt-1 max-w-lg mx-auto">
              {isGlobalSession
                ? "La session Examen Blanc est GLOBALE (une seule pour tous les centres donc toutes les écoles) : le chef de centre choisit son centre, écrit son nom et ouvre le centre — toutes les écoles du centre s'affichent alors pour la saisie des notes (CM2), son nom s'inscrit dans la case « Le Directeur » de leurs synthèses et relevés (module Résultats), et les notes saisies alimentent les fichiers CM2."
                : "Le chef de centre écrit son nom & prénoms et choisit son centre d'examen — toutes les écoles du centre s'affichent alors pour la saisie des notes (CM2), son nom s'inscrit dans la case « Le Directeur » des synthèses et relevés de notes (module Résultats), et les notes saisies alimentent les fichiers CM2."}
            </p>
            <Button size="sm" className="mt-4" onClick={openChefDialog}>
              <UserCog className="w-4 h-4 mr-1.5" />
              {isGlobalSession ? "Ouvrir mon centre d'examen" : "Renseigner le chef de centre"}
            </Button>
          </CardContent>
        </Card>
      )}
      {selectedSession && isExamBlanc && !chefMissing && (
        <Card className="border-emerald-200 bg-emerald-50">
          <CardContent className="py-3 flex flex-wrap items-center gap-2.5">
            <UserCog className="w-4 h-4 shrink-0 text-emerald-600" />
            <p className="text-sm text-emerald-800 flex-1 min-w-[240px]">
              {isGlobalSession && !effectiveChefName ? (
                <span className="font-medium">
                  Examen Blanc (session globale) — {openedCenters.length} centre(s) ouvert(s) :{" "}
                  {openedCenters
                    .map((c) => `${c.exam_center_name} (${c.chef_centre_name})`)
                    .join(", ")}
                </span>
              ) : (
                <span className="font-medium">Examen Blanc — Chef de centre : {effectiveChefName}</span>
              )}
              {chefCentreLabel && (
                <span className="text-emerald-700"> · Centre d&apos;examen : {chefCentreLabel}</span>
              )}
              <span className="block text-xs text-emerald-700 mt-0.5">
                {isGlobalSession
                  ? "Une seule session pour tous les centres — les notes saisies par centre alimentent les relevés, synthèses et fichiers CM2 des écoles du centre."
                  : "Nom inscrit automatiquement dans la case « Le Directeur » des synthèses et relevés de cette session."}
              </span>
            </p>
            {canManageChef && sessionStatus !== "validated" && (
              <Button variant="outline" size="sm" onClick={openChefDialog}>
                {isGlobalSession ? "Centres / ouverture" : "Modifier"}
              </Button>
            )}
          </CardContent>
        </Card>
      )}

      {/* Grille de saisie (seulement si session sélectionnée — cascade) ;
          EXAMEN BLANC sans chef de centre identifié : grille bloquée pour
          les rôles de saisie (le formulaire « chef de centre » d'abord) */}
      {selectedSessionId && !(chefMissing && canManageChef) && (
        (gradesLoading || !studentsData || !subjectsData) ? (
        <Card>
          <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
            <Loader2 className="w-6 h-6 animate-spin text-primary" />
            <p className="text-sm">Chargement de la grille…</p>
          </CardContent>
        </Card>
      ) : visibleStudents.length === 0 ? (
        <Card className="border-dashed">
          <CardContent className="py-12 text-center">
            <p className="text-sm">Aucun élève à afficher.</p>
            <p className="text-xs text-muted-foreground mt-1">
              {isTeacher && classes.length === 0
                ? "Aucune classe ne correspond à votre cours tenu — demandez au directeur de vérifier le champ COURS de votre dossier (ex. CP1) ou de vous affecter une classe."
                : "Vérifiez le filtre classe ou les exemptions de la session."}
            </p>
          </CardContent>
        </Card>
      ) : (
        <Card className="border-border/60 overflow-hidden">
          <CardContent className="p-0">
            <div className="overflow-auto scroll-sygren max-h-[70vh]">
              <table className="w-full border-collapse text-sm">
                <thead className="sticky top-0 z-10 bg-card">
                  <tr className="border-b">
                    <th className="text-left p-3 font-medium text-muted-foreground min-w-[180px] sticky left-0 bg-card z-20 border-r">
                      Élève
                    </th>
                    {subjects.map((subj: Subject) => {
                      const scale = scaleFor(subj.id);
                      const scaleLabel =
                        scale.min > 0 ? `${scale.min}–${scale.max}` : `/${scale.max}`;
                      // Coefficient EFFECTIF du niveau de la classe sélectionnée
                      // (Mathématiques CP 1 · CE 3 · CM 5 — miroir du backend)
                      const coef = subjectCoefficient(subj, selectedClass?.level);
                      return (
                        <th
                          key={subj.id}
                          className="text-center p-2 font-medium text-muted-foreground min-w-[90px] border-r last:border-r-0"
                          title={`${subj.name} (coef. ${coef} — barème ${scaleLabel})`}
                        >
                          <div className="space-y-0.5">
                            <p className="text-xs truncate max-w-[80px]">
                              {subj.name}
                            </p>
                            <p className="text-[10px] text-muted-foreground/70">
                              coef. {coef} · {scaleLabel}
                            </p>
                          </div>
                        </th>
                      );
                    })}
                    {/* Total des points EN DIRECT (demande utilisateur) —
                        somme des notes brutes saisies, recalculée à chaque
                        frappe (même source liveAverage que la moyenne). */}
                    <th
                      className="text-center p-2 font-medium min-w-[80px] bg-muted/30"
                      title="Total des points — somme des notes saisies, mise à jour à chaque frappe"
                    >
                      <div className="space-y-0.5">
                        <p className="text-xs">Total</p>
                        <p className="text-[10px] text-muted-foreground/70">
                          points en direct
                        </p>
                      </div>
                    </th>
                    <th className="text-center p-2 font-medium min-w-[100px] bg-muted/30 border-l">
                      <div className="space-y-0.5">
                        <p className="text-xs">Moyenne</p>
                        {/* Échelle de la formule école : CP/CE → /10, CM → /20
                            (Σ notes / Σ coefs — Σ notes / (Σ coefs / 2)) */}
                        <p className="text-[10px] text-muted-foreground/70">
                          {selectedClass?.level === "CM"
                            ? "/20 en direct"
                            : selectedClass?.level === "CP" || selectedClass?.level === "CE"
                              ? "/10 en direct"
                              : "en direct"}
                        </p>
                      </div>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {visibleStudents.map((student: StudentWithClass, rowIdx: number) => {
                    // Niveau de la classe de l'élève (formule école : CP → /10,
                    // CE et CM → /20) — chaque ligne utilise SON niveau.
                    const studentLevel =
                      classById.get(student.class_id)?.level ?? selectedClass?.level ?? "";
                    // Moyenne « au fur et à mesure » : notes en base + frappe
                    // en cours (pending), formule officielle par niveau.
                    const { avg, graded, scale, total } = liveAverage(
                      student.id,
                      studentLevel,
                      subjects,
                      effectiveValue,
                    );
                    // La ligne contient au moins une note → effacement possible
                    const rowHasGrades = graded > 0;

                    return (
                      <tr
                        key={student.id}
                        className="border-b last:border-b-0 hover:bg-muted/30 transition-colors"
                      >
                        <td className="p-3 sticky left-0 bg-card z-10 border-r">
                          <div className="flex flex-col">
                            <span className="font-medium">
                              {student.last_name} {student.first_name}
                            </span>
                            <span className="text-[11px] text-muted-foreground font-mono">
                              {student.matricule}
                            </span>
                          </div>
                        </td>
                        {subjects.map((subj: Subject, colIdx: number) => {
                          const key = `${student.id}:${subj.id}`;
                          const grade = gradesMap[key];
                          // Valeur affichée : priorité à la valeur en attente (plus récente)
                          const displayValue = grade?.value ?? "";
                          return (
                            <td
                              key={subj.id}
                              className="p-1 border-r last:border-r-0 text-center"
                            >
                              <GradeInput
                                dataCell={`${rowIdx}-${colIdx}`}
                                value={displayValue}
                                onChange={(v) =>
                                  handleCellChange(student.id, subj.id, v)
                                }
                                onBlur={(e) =>
                                  handleCellBlur(subj.id, e.target.value)
                                }
                                onKeyDown={(e) =>
                                  handleKeyDown(
                                    e,
                                    rowIdx,
                                    colIdx,
                                    visibleStudents.length,
                                    subjects.length,
                                  )
                                }
                                disabled={!canEdit}
                                isLocked={isLocked}
                                isDraft={grade?.is_draft}
                              />
                            </td>
                          );
                        })}
                        {/* Total des points en direct — Σ notes brutes saisies */}
                        <td
                          className="p-2 text-center bg-muted/30"
                          title={`Σ notes brutes — ${graded} note(s) saisie(s)`}
                        >
                          {graded > 0 ? (
                            <span className="text-sm font-medium tabular-nums whitespace-nowrap">
                              {fmtPoints(total)}
                            </span>
                          ) : (
                            <span className="text-muted-foreground text-xs">—</span>
                          )}
                        </td>
                        <td className="p-2 text-center bg-muted/30 border-l">
                          <div className="flex items-center justify-center gap-1">
                            {avg !== null ? (
                              <span
                                className={cn(
                                  "font-semibold text-sm whitespace-nowrap",
                                  // Seuil de réussite = moitié de l'échelle
                                  // (5/10 au CP/CE, 10/20 au CM)
                                  avg >= scale / 2
                                    ? "text-emerald-600"
                                    : "text-amber-600",
                                )}
                                title={`Moyenne provisoire — ${graded} note(s) saisie(s), formule école ${studentLevel === "CM" ? "Σ notes / (Σ coef / 2)" : "Σ notes / Σ coef"}`}
                              >
                                {avg.toFixed(2)}
                                <span className="text-[10px] text-muted-foreground font-normal">
                                  /{scale}
                                </span>
                              </span>
                            ) : (
                              <span className="text-muted-foreground text-xs">—</span>
                            )}
                            {/* Effacer TOUTES les notes de cet élève (demande
                                utilisateur : saisie erronée) — TOUJOURS
                                VISIBLE (pas seulement au survol) */}
                            {rowHasGrades && canEdit && (
                              <button
                                type="button"
                                title={`Effacer toutes les notes de ${student.last_name} ${student.first_name}`}
                                onClick={() =>
                                  setConfirmWipe({ type: "student", student })
                                }
                                disabled={wiping}
                                className="text-muted-foreground/70 hover:text-destructive transition-colors shrink-0"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      ))}

      {/* Légende */}
      <Card className="border-border/60 bg-muted/30">
        <CardContent className="py-3 flex flex-wrap items-center gap-4 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <CloudUpload className="w-3.5 h-3.5 text-primary" />
            Sauvegarde automatique toutes les 800ms
          </span>
          <span className="flex items-center gap-1.5">
            <kbd className="px-1.5 py-0.5 bg-card border rounded text-[10px]">Tab</kbd>
            <span>navigation horizontale</span>
          </span>
          <span className="flex items-center gap-1.5">
            <kbd className="px-1.5 py-0.5 bg-card border rounded text-[10px]">Entrée</kbd>
            <span>ligne suivante</span>
          </span>
          <span className="flex items-center gap-1.5">
            <Sigma className="w-3.5 h-3.5 text-primary" />
            Colonne Total : somme des points saisis, en direct
          </span>
          <span className="flex items-center gap-1.5">
            <Eraser className="w-3.5 h-3.5 text-primary" />
            Effacer une note : vider la cellule — corbeille en fin de ligne :
            effacer toutes les notes de l&apos;élève
          </span>
        </CardContent>
      </Card>

      {/* Confirmation d'effacement en masse (ligne élève / saisie entière) */}
      <ConfirmDialog
        open={confirmWipe !== null}
        onOpenChange={(o) => {
          if (!o) setConfirmWipe(null);
        }}
        title={
          confirmWipe?.type === "student"
            ? `Effacer les notes de ${confirmWipe.student.last_name} ${confirmWipe.student.first_name} ?`
            : classFilter === "all"
              ? "Effacer TOUTES les notes de la session ?"
              : "Effacer toutes les notes de cette classe ?"
        }
        description={
          confirmWipe?.type === "student"
            ? "Toutes les notes saisies pour cet élève dans cette session seront définitivement supprimées. Cette action est irréversible."
            : classFilter === "all"
              ? "Toutes les notes de toutes les classes de l'école pour cette session seront définitivement supprimées. Cette action est irréversible."
              : "Toutes les notes saisies pour cette classe dans cette session seront définitivement supprimées. Cette action est irréversible."
        }
        confirmLabel="Effacer"
        destructive
        icon={Eraser}
        loading={wiping}
        onConfirm={executeWipe}
      />

      {/* === EXAMEN BLANC — formulaire « Chef de centre » ===
          Affiché AVANT la saisie des notes : le chef de centre écrit son nom
          & prénoms et choisit son centre d'examen. Le nom enregistré s'inscrit
          automatiquement dans la case « Le Directeur » des synthèses et
          relevés de notes (module Résultats). */}
      <Dialog
        open={chefDialogOpen}
        // Fermé sans enregistrer tant que l'identité manque : la carte de
        // blocage reste visible (le formulaire ne se rouvre pas en boucle).
        onOpenChange={setChefDialogOpen}
      >
        <DialogContent className="sm:max-w-[460px]">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <UserCog className="w-5 h-5 text-primary" />
              Chef de centre — Examen Blanc
            </DialogTitle>
            <DialogDescription>
              {selectedSession && (
                <>
                  {evalTypeLabel(selectedSession.eval_type)} N°{selectedSession.eval_number} —{" "}
                  {monthLabel(selectedSession.month)} {selectedSession.year} — CM2 uniquement.
                </>
              )}
              {" "}
              {isGlobalSession
                ? "Session GLOBALE (tous les centres) : choisir votre centre et ouvrir — toutes les écoles du centre s'affichent pour la saisie des notes, votre nom s'inscrit dans la case « Le Directeur » de leurs documents."
                : "Le nom enregistré s'inscrira automatiquement dans la case « Le Directeur » des synthèses et relevés de notes."}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-1">
            <div className="space-y-1.5">
              <Label htmlFor="chef-centre-name">
                Nom &amp; prénoms du chef de centre <span className="text-destructive">*</span>
              </Label>
              <Input
                id="chef-centre-name"
                value={chefNameInput}
                onChange={(e) => setChefNameInput(e.target.value)}
                placeholder="Ex : KOUAMÉ Jean-Marc"
                maxLength={120}
                autoFocus
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !savingChef) {
                    e.preventDefault();
                    void saveChefCentre();
                  }
                }}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="chef-centre-select">Centre d&apos;examen</Label>
              <Select
                value={chefCentreInput}
                onValueChange={setChefCentreInput}
                disabled={savingChef}
              >
                <SelectTrigger id="chef-centre-select" className="w-full">
                  <SelectValue
                    placeholder={
                      examCenters.length === 0
                        ? "Aucun centre créé (module Écoles)"
                        : "Choisir le centre d'examen…"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {examCenters.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name} ({c.school_count} école{c.school_count > 1 ? "s" : ""})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-[11px] text-muted-foreground">
                Les centres d&apos;examens se créent dans le module Écoles. Les
                écoles rattachées au centre choisi se retrouvent groupées dans
                le fichier CM2 correspondant.
              </p>
              {/* « le centre regroupe un ensemble d'écoles qui s'affiche
                  lorsque le chef de centre le choisit » : liste des écoles
                  rattachées au centre choisi, chargée dès la sélection. */}
              {chefCentreInput && (
                <div className="rounded-md border bg-muted/40 p-2.5 space-y-1.5">
                  <p className="text-xs font-medium flex items-center justify-between gap-2">
                    <span>Écoles du centre ({centreSchools.length})</span>
                    {isGlobalSession && isCenterOpened(chefCentreInput) && (
                      <span className="rounded bg-emerald-100 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700">
                        Centre ouvert — {isCenterOpened(chefCentreInput) && openedCenters.find((c) => c.exam_center_id === chefCentreInput)?.chef_centre_name}
                      </span>
                    )}
                  </p>
                  {centreSchools.length === 0 ? (
                    <p className="text-[11px] text-muted-foreground">
                      Aucune école rattachée à ce centre — le rattachement se
                      fait dans le module Écoles.
                    </p>
                  ) : (
                    <div className="flex flex-wrap gap-1">
                      {centreSchools.map((s) => (
                        <span
                          key={s.id}
                          className="rounded border bg-background px-1.5 py-0.5 text-[11px]"
                        >
                          {s.name}
                        </span>
                      ))}
                    </div>
                  )}
                  <p className="text-[11px] text-muted-foreground">
                    Le nom du chef de centre s&apos;inscrira dans la case
                    «&nbsp;Le Directeur&nbsp;» des relevés et synthèses de
                    TOUTES ces écoles, et leurs notes alimenteront les fichiers
                    CM2.
                  </p>
                </div>
              )}
            </div>
          </div>
          <DialogFooter>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setChefDialogOpen(false)}
              disabled={savingChef}
            >
              Annuler
            </Button>
            <Button
              size="sm"
              onClick={() => void saveChefCentre()}
              disabled={
                savingChef ||
                !chefNameInput.trim() ||
                (isGlobalSession && !chefCentreInput)
              }
            >
              {savingChef ? (
                <Loader2 className="w-4 h-4 mr-1.5 animate-spin" />
              ) : (
                <Check className="w-4 h-4 mr-1.5" />
              )}
              {isGlobalSession ? "Ouvrir le centre" : "Enregistrer"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

// === Composant: input de note individuel ===
interface GradeInputProps {
  value: number | "";
  onChange: (value: string) => void;
  onKeyDown: (e: React.KeyboardEvent<HTMLInputElement>) => void;
  onBlur?: (e: React.FocusEvent<HTMLInputElement>) => void;
  disabled?: boolean;
  isDraft?: boolean;
  isLocked?: boolean; // session validée → verrouillage définitif (gris foncé)
  dataCell: string;
}

function GradeInput({
  value,
  onChange,
  onKeyDown,
  onBlur,
  disabled,
  isDraft,
  isLocked,
  dataCell,
}: GradeInputProps) {
  // Valeur locale CONTRÔLÉE : la frappe reste fluide (pas de re-mount), et les
  // mises à jour EXTERNES (fusion du cache après auto-save, suppression d'une
  // note effacée) ne s'appliquent que lorsque la cellule n'est PAS en cours
  // d'édition — l'utilisateur ne perd jamais son curseur ni sa saisie, même
  // s'il efface puis retape pendant l'aller-retour réseau.
  const [localValue, setLocalValue] = useState(value === "" ? "" : String(value));
  const focusedRef = useRef(false);

  useEffect(() => {
    if (!focusedRef.current) {
      setLocalValue(value === "" ? "" : String(value));
    }
  }, [value]);

  return (
    <input
      type="text"
      inputMode="decimal"
      data-cell={dataCell}
      value={localValue}
      disabled={disabled || isLocked}
      onChange={(e) => {
        setLocalValue(e.target.value);
        onChange(e.target.value);
      }}
      onKeyDown={onKeyDown}
      onBlur={(e) => {
        focusedRef.current = false;
        onBlur?.(e);
      }}
      onFocus={(e) => {
        focusedRef.current = true;
        e.target.select();
      }}
      placeholder="—"
      className={cn(
        "w-full h-9 text-center text-sm rounded border outline-none transition-colors",
        "focus:border-primary focus:ring-2 focus:ring-primary/20",
        // Session validée → verrouillage définitif : gris foncé, read-only,
        // pas de hover ni focus visible. Les notes restent lisibles mais
        // clairement "gelées".
        isLocked
          ? "bg-zinc-100 text-zinc-500 border-zinc-200 cursor-not-allowed"
          : disabled
            ? "bg-muted/40 text-muted-foreground cursor-not-allowed"
            : "bg-card hover:border-primary/40",
        isDraft && !disabled && !isLocked && "bg-amber-50/50 border-amber-200",
      )}
    />
  );
}

// === Indicateur de sauvegarde ===
function SaveIndicator({
  status,
  pendingCount,
}: {
  status: SaveStatus;
  pendingCount: number;
}) {
  const config = {
    idle: {
      icon: Check,
      text: "À jour",
      className: "text-emerald-600 bg-emerald-50 border-emerald-200",
    },
    pending: {
      icon: CloudUpload,
      text: pendingCount > 0 ? `${pendingCount} modification(s)…` : "En attente",
      className: "text-amber-600 bg-amber-50 border-amber-200",
    },
    saving: {
      icon: Loader2,
      text: "Sauvegarde…",
      className: "text-primary bg-primary/5 border-primary/20",
    },
    saved: {
      icon: Check,
      text: "Enregistré ✓",
      className: "text-emerald-600 bg-emerald-50 border-emerald-200",
    },
    error: {
      icon: AlertCircle,
      text: "Échec — réessai…",
      className: "text-destructive bg-destructive/5 border-destructive/20",
    },
  };
  const c = config[status];
  const Icon = c.icon;
  return (
    <div
      className={cn(
        "inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-medium",
        c.className,
      )}
    >
      <Icon className={cn("w-3.5 h-3.5", status === "saving" && "animate-spin")} />
      {c.text}
    </div>
  );
}

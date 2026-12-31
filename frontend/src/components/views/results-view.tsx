"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Trophy,
  ClipboardCheck,
  Loader2,
  TrendingUp,
  Users,
  Target,
  Award,
  ChevronDown,
  ChevronUp,
  Calendar,
  Medal,
  AlertCircle,
  FileText,
  School,
  GraduationCap,
  ShieldOff,
  Search,
  FileSpreadsheet,
  FileDown,
  Eye,
  Building2,
  Archive,
} from "lucide-react";
import { toast } from "sonner";

import { sessionsApi, computationApi, reportsApi, schoolsApi } from "@/lib/api";
import { useAuthStore } from "@/lib/auth-store";
import { canExportFiles, ExportLockBadge } from "@/lib/doc-export";
import { canPrintInternal } from "@/lib/print-guard";
import { monthLabel, SESSION_STATUS_CONFIG } from "@/lib/session-utils";
import {
  classementFileBase,
  classementSessionLabel,
  exportClassementExcel,
  exportClassementWord,
  printClassementToPdf,
  type ClassementExportInput,
  type ClassementHeaderInfo,
} from "@/lib/classement-exports";
import { SyntheseDocument } from "./synthese-document";
import { StudentAnnualCard } from "./student-annual-card";
import { StudentDetailDialog } from "./student-detail-dialog";
import { GlobalSyntheseView } from "./global-synthese-view";
import {
  EVAL_TYPE_LABELS,
  MENTION_COLOR_CLASSES,
  type SessionResults,
  type StudentResult,
} from "@/lib/types";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { cn } from "@/lib/utils";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SchoolCombobox } from "@/components/school-combobox";
import { EntityCombobox } from "@/components/entity-combobox";
import { PdaView } from "./pda-view";
import { PdaTimelineView } from "./pda-timeline-view";
import { EndOfYearView } from "./end-of-year-view";
import { PalmaresView } from "./palmares-view";
import { Cm2FilesView } from "./cm2-files-view";

function ResultsRankingView() {
  const user = useAuthStore((s) => s.user);
  // Rôles pour la cascade stricte (même logique que students-view)
  // - admin/inspector : doivent choisir une école → puis une session → résultats
  // - director/teacher : école figée (RBAC backend) → choisissent une session → résultats
  const isAdmin = user?.role === "admin";
  const isInspector = user?.role === "inspector";
  const isDirector = user?.role === "director";
  const isTeacher = user?.role === "teacher";
  // v6 (session 34) — le conseiller consulte les documents de son secteur :
  // sélecteur d'écoles (la liste GET /api/schools est bornée au secteur par
  // le backend).
  const isConseiller = user?.role === "conseiller";
  // Task 71 — production/transfert de FICHIERS (Word / Excel) réservée au
  // Super Admin (anti-fuite WhatsApp) ; le bouton PDF (impression papier
  // via le dialogue navigateur) suit la politique print-guard (admin +
  // admin IEP). Les autres rôles consultent sans exporter.
  const canExport = canExportFiles(user?.role);
  const canPrintClassement = canPrintInternal(user?.role);
  // admin/inspector/conseiller doivent choisir une école (cascade stricte)
  const needsSchoolSelect = isAdmin || isInspector || isConseiller;

  const [selectedSessionId, setSelectedSessionId] = useState<string | undefined>();
  const [expandedStudent, setExpandedStudent] = useState<string | null>(null);
  // Élève dont le Dialog de détail (œil) est ouvert. StudentResult déjà en
  // mémoire via React Query — 0 fetch supplémentaire à l'ouverture.
  const [detailStudent, setDetailStudent] = useState<StudentResult | null>(null);
  const [showSynthese, setShowSynthese] = useState(false);
  // === Deux documents de synthèse (cahier des charges) ===
  const [syntheseLevelGroup, setSyntheseLevelGroup] = useState<"primary" | "cm2">("primary");
  // Task 27 — exports PDF / Word / Excel du classement (spinner par format,
  // convention « doc »/« xlsx » identique à la barre DocExportButtons).
  const [exporting, setExporting] = useState<"pdf" | "doc" | "xlsx" | null>(null);

  // === Cascade stricte : École → Session → Classe ===
  // - admin/inspector : schoolFilter démarre à "" (vide) → doit choisir
  // - director/teacher : schoolFilter = user.school_id (figé, RBAC backend)
  const [schoolFilter, setSchoolFilter] = useState<string>(
    needsSchoolSelect ? "" : (user?.school_id ?? ""),
  );
  const [classFilter, setClassFilter] = useState<string>("all");
  // « Revoir les archives » : quand actif, les sessions ARCHIVÉES de l'école
  // sont fusionnées dans la liste (consultation + réimpression des documents
  // — classement, synthèse, relevés, bulletins). Les écritures restent
  // bloquées côté backend (statut terminal).
  const [showArchived, setShowArchived] = useState(false);

  // hasSchoolSelected : true si une école est choisie (admin/inspector) ou si
  // director/teacher ont toujours leur école (RBAC implicite)
  const hasSchoolSelected = schoolFilter !== "" && schoolFilter !== "all";

  // Charger les écoles pour le filtre (admin/inspector seulement — director/
  // teacher ont leur école figée, pas besoin de la liste)
  const { data: schoolsData } = useQuery({
    queryKey: ["schools", "results-filter"],
    queryFn: () => schoolsApi.list(),
    enabled: needsSchoolSelect,
  });

  // Charger les sessions : filtrées par école (cascade stricte — ne se charge
  // que si une école est sélectionnée). Pour director/teacher, le backend
  // filtre déjà par school_id (RBAC), donc on peut charger directement.
  const { data: sessionsData, isLoading: sessionsLoading } = useQuery({
    queryKey: ["sessions", "results-view", schoolFilter],
    queryFn: () =>
      sessionsApi.list(
        hasSchoolSelected ? { school_id: schoolFilter } : undefined,
      ),
    enabled: hasSchoolSelected,
  });

  // Sessions archivées : requête DÉDIÉE, envoyée seulement quand le bouton
  // « Revoir les archives » est actif (0 requête supplémentaire sinon —
  // comportement historique strictement inchangé quand le bouton est off).
  const { data: archivedData } = useQuery({
    queryKey: ["sessions", "results-view-archived", schoolFilter],
    queryFn: () =>
      sessionsApi.list(
        hasSchoolSelected
          ? { school_id: schoolFilter, view: "archived" }
          : undefined,
      ),
    enabled: hasSchoolSelected && showArchived,
  });
  const archivedCount = showArchived ? (archivedData?.sessions?.length ?? 0) : 0;

  // Fusion actives + archivées (tri antéchronologique : année puis mois).
  // Le flux actif garde son queryKey d'origine — quand showArchived est
  // false, `sessions` est STRICTEMENT identique à l'ancien comportement.
  const sessions = useMemo(() => {
    const base = sessionsData?.sessions ?? [];
    const arch = showArchived ? (archivedData?.sessions ?? []) : [];
    if (arch.length === 0) return base;
    const merged = [...base, ...arch];
    merged.sort((a, b) => b.year - a.year || b.month - a.month);
    return merged;
  }, [sessionsData, archivedData, showArchived]);
  const schools = schoolsData?.schools ?? [];

  // Cascade stricte : PAS d'auto-sélection de session.
  // L'utilisateur doit explicitement choisir une session dans le select.
  const autoSessionId = selectedSessionId;
  const selectedSession = sessions.find((s) => s.id === autoSessionId);

  // Charger les résultats : seulement si une session est explicitement choisie.
  // Sessions EXAMEN BLANC GLOBALES : on transmet school_id → le backend
  // restreint les résultats à CETTE école (« chaque école consulte les
  // résultats de l'examen blanc de son école respective ») ; pour un
  // directeur le serveur force de toute façon SON école. Sessions par
  // école : le paramètre est ignoré (périmètre déjà celui de la session).
  const { data: results, isLoading: resultsLoading, error } = useQuery({
    queryKey: ["computation", "session", autoSessionId, schoolFilter],
    queryFn: () =>
      computationApi.getSessionResults(
        autoSessionId!,
        hasSchoolSelected ? schoolFilter : undefined,
      ),
    enabled: !!autoSessionId,
  });

  // Filtrer les résultats par classe si classFilter sélectionné.
  const filteredResults = useMemo(() => {
    if (!results) return [];
    if (classFilter === "all") return results.results;
    return results.results.filter((r) => r.class_id === classFilter);
  }, [results, classFilter]);

  // Liste des classes présentes dans les résultats (pour le select classe).
  // Sessions GLOBALES sans focus école : plusieurs écoles partagent des
  // libellés identiques (CM2, CM2, …) — on suffixe « · École » pour
  // distinguer les entrées homonymes du sélecteur.
  const classesInResults = useMemo(() => {
    const seen = new Map<string, { name: string; school?: string }>();
    for (const r of results?.results ?? []) {
      if (r.class_id && r.class_name && !seen.has(r.class_id)) {
        seen.set(r.class_id, { name: r.class_name, school: r.school_name });
      }
    }
    const nameCounts = new Map<string, number>();
    for (const { name } of seen.values()) {
      nameCounts.set(name, (nameCounts.get(name) ?? 0) + 1);
    }
    return Array.from(seen.entries()).map(([id, { name, school }]) => ({
      id,
      name:
        (nameCounts.get(name) ?? 0) > 1 && school ? `${name} · ${school}` : name,
    }));
  }, [results]);

  // États de la cascade stricte :
  // - waitingForSchool : admin/inspector n'a pas encore choisi d'école
  // - waitingForSession : école choisie mais pas de session sélectionnée
  const waitingForSchool = needsSchoolSelect && !hasSchoolSelected;
  const waitingForSession = hasSchoolSelected && !autoSessionId;

  const sessionCfg = selectedSession
    ? SESSION_STATUS_CONFIG[selectedSession.status as keyof typeof SESSION_STATUS_CONFIG]
    : null;

  // === Task 27 — Exports PDF / Word / Excel du CLASSEMENT ===
  // Les 3 modèles partagent les données EXACTES de la vue (filteredResults
  // — filtre classe respecté). La Synthèse du même module possède déjà ses
  // 3 modèles (Task 26) ; infrastructure réutilisée : doc-export.tsx
  // (Word .doc, saveBlob) + exceljs (Excel) — lib/classement-exports.ts.

  // « Toutes les classes » ou le nom de la classe filtrée.
  const filterLabel =
    classFilter !== "all"
      ? classesInResults.find((c) => c.id === classFilter)?.name ?? "Classe"
      : "Toutes les classes";

  const buildClassementInput = (
    header: ClassementHeaderInfo | null = null,
  ): ClassementExportInput => ({
    schoolName: results?.school_name || "École",
    sessionLabel: selectedSession
      ? classementSessionLabel(
          EVAL_TYPE_LABELS[selectedSession.eval_type],
          selectedSession.eval_number,
          selectedSession.month,
          selectedSession.year,
        )
      : "Résultats",
    filterLabel,
    rows: filteredResults,
    stats: results!.statistics,
    aggregateScale: results!.average_scale,
    header,
  });

  const classementBaseName = () =>
    classementFileBase({
      schoolName: results?.school_name || "École",
      sessionLabel: buildClassementInput().sessionLabel,
      filterLabel,
    });

  // Infos IEP pour l'en-tête institutionnel (même endpoint que le document
  // de Synthèse — RBAC vérifié côté handler). Tolérant aux échecs : les
  // rôles sans accès obtiennent l'en-tête simplifié.
  const fetchHeaderInfo = async (): Promise<ClassementHeaderInfo | null> => {
    try {
      const d = await reportsApi.getSyntheseData(
        autoSessionId!,
        "all",
        hasSchoolSelected ? schoolFilter : undefined,
      );
      return {
        iep_region: d.iep_region,
        iep_name: d.iep_name,
        iep_bp: d.iep_bp,
        inspector_phone: d.inspector_phone,
        school_name: results?.school_name || d.school_name,
      };
    } catch {
      return null;
    }
  };

  // PDF : impression navigateur (iframe caché → « Enregistrer au format PDF »).
  const handleExportPdf = async () => {
    if (!results || !selectedSession || exporting) return;
    setExporting("pdf");
    try {
      await printClassementToPdf(
        buildClassementInput(await fetchHeaderInfo()),
        classementBaseName(),
      );
    } catch {
      toast.error("Échec de la génération du PDF");
    } finally {
      setExporting(null);
    }
  };

  // Word : .doc HTML MSO (enveloppe partagée doc-export).
  const handleExportWord = async () => {
    if (!results || exporting) return;
    setExporting("doc");
    try {
      await exportClassementWord(buildClassementInput(), `${classementBaseName()}.doc`);
      toast.success("Classement Word généré");
    } catch {
      toast.error("Échec de la génération Word");
    } finally {
      setExporting(null);
    }
  };

  // Excel : .xlsx exceljs (titres fusionnés + stats en pied).
  const handleExportExcel = async () => {
    if (!results || exporting) return;
    setExporting("xlsx");
    try {
      await exportClassementExcel(buildClassementInput(), `${classementBaseName()}.xlsx`);
      toast.success("Classement Excel généré");
    } catch {
      toast.error("Échec de la génération Excel");
    } finally {
      setExporting(null);
    }
  };

  // Afficher le document de synthèse si demandé
  if (showSynthese && autoSessionId) {
    return (
      <SyntheseDocument
        sessionId={autoSessionId}
        levelGroup={syntheseLevelGroup}
        schoolId={hasSchoolSelected ? schoolFilter : undefined}
        onClose={() => setShowSynthese(false)}
      />
    );
  }

  // Si pas de session sélectionnée, ne pas afficher le bouton
  const canShowSynthese = !!autoSessionId;

  return (
    <div className="space-y-4">
      {/* En-tête + sélecteur */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
                <Trophy className="w-4 h-4" />
              </div>
              <div>
                <h2 className="font-semibold text-base">Résultats & Classement</h2>
                <p className="text-xs text-muted-foreground">
                  {waitingForSchool
                    ? "Sélectionnez une école pour commencer"
                    : waitingForSession
                      ? "Sélectionnez une session pour voir les résultats"
                      : "Moyennes pondérées, rangs par classe (ex-aequo inclus) et mentions automatiques"}
                </p>
              </div>
            </div>
            {sessionCfg && selectedSession && canShowSynthese && (
              <div className="flex items-center gap-2">
                <Badge variant="outline" className={cn("text-xs", sessionCfg.color)}>
                  {sessionCfg.label}
                </Badge>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    let token = "";
                    try {
                      const raw = localStorage.getItem("sygren-auth");
                      if (raw) token = JSON.parse(raw)?.state?.token ?? "";
                    } catch {}
                    const url = `${window.location.origin}/synthese/batch?session_id=${autoSessionId}${
                      hasSchoolSelected ? `&school_id=${encodeURIComponent(schoolFilter)}` : ""
                    }&t=${encodeURIComponent(token)}`;
                    window.open(url, "_blank");
                  }}
                >
                  <FileText className="w-4 h-4 mr-1.5" />
                  Synthèses PDF
                </Button>
                {/* === Relevés PDF — Toutes les classes de la session ===
                    Ouvre /releve/batch?session_id=... dans un nouvel onglet.
                    L'utilisateur sélectionne les classes (checkboxes) puis imprime :
                    un PDF par classe (iframes séquentiels + onafterprint).
                    Remplace l'ancien bouton "Relevé PDF" qui exigeait de filtrer
                    une classe précise — la page batch gère le single ET le bulk
                    (sélection d'1 seule classe possible). Visible dès qu'une
                    session est sélectionnée (pas de classe à filtrer d'abord). */}
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    let token = "";
                    try {
                      const raw = localStorage.getItem("sygren-auth");
                      if (raw) token = JSON.parse(raw)?.state?.token ?? "";
                    } catch {}
                    const url = `${window.location.origin}/releve/batch?session_id=${autoSessionId}${
                      hasSchoolSelected ? `&school_id=${encodeURIComponent(schoolFilter)}` : ""
                    }&t=${encodeURIComponent(token)}`;
                    window.open(url, "_blank");
                  }}
                >
                  <FileSpreadsheet className="w-4 h-4 mr-1.5" />
                  Relevés PDF
                </Button>
              </div>
            )}
          </div>

          {/* === Cascade stricte : École → Session → Classe ===
              - admin/inspector : École (vide au départ) → Session (désactivé
                tant que pas d'école) → Classe (désactivé tant que pas de session)
              - director/teacher : École figée → Session actif → Classe cascade */}
          <div className="flex flex-wrap items-end gap-3">
            {/* Filtre École */}
            {needsSchoolSelect ? (
              <div className="space-y-1.5 min-w-[180px] flex-1 max-w-[280px] min-w-0">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <School className="w-3 h-3" /> École
                </label>
                {/* v11 — bande déroulante scrollable + recherche
                    (lettres du nom ou code ministériel) */}
                <SchoolCombobox
                  schools={schools}
                  value={schoolFilter}
                  onChange={(v) => {
                    setSchoolFilter(v);
                    setSelectedSessionId(undefined);
                    setClassFilter("all");
                  }}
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

            {/* Filtre Session (désactivé tant que pas d'école) */}
            <div className="space-y-1.5 min-w-[220px] flex-1 max-w-[340px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <Calendar className="w-3 h-3" /> Session
              </label>
              <Select
                value={autoSessionId ?? ""}
                onValueChange={(v) => {
                  setSelectedSessionId(v);
                  setClassFilter("all");
                }}
                disabled={!hasSchoolSelected || sessions.length === 0}
              >
                <SelectTrigger className="w-full overflow-hidden">
                  <SelectValue
                    placeholder={
                      !hasSchoolSelected
                        ? "Choisir une école d'abord"
                        : sessions.length === 0
                          ? "Aucune session"
                          : "Choisir une session…"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {sessions.map((s) => {
                    const c = SESSION_STATUS_CONFIG[s.status as keyof typeof SESSION_STATUS_CONFIG];
                    return (
                      <SelectItem key={s.id} value={s.id}>
                        {monthLabel(s.month)} {s.year} — {s.school_name || (s.school_id ? "École" : "Session globale")} ({c.label})
                      </SelectItem>
                    );
                  })}
                </SelectContent>
              </Select>
            </div>

            {/* Revoir les archives — sessions archivées de l'école choisie.
                Off par défaut : aucun changement de comportement tant que
                l'utilisateur n'active pas le bouton. */}
            <div className="space-y-1.5 min-w-[150px] flex-1 max-w-[220px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <Archive className="w-3 h-3" /> Archives
              </label>
              <Button
                variant={showArchived ? "default" : "outline"}
                className="w-full"
                disabled={!hasSchoolSelected}
                onClick={() => {
                  const next = !showArchived;
                  setShowArchived(next);
                  // En désactivant : si la session affichée est une archive,
                  // on la déselectionne (les documents restent consultables
                  // via une session active).
                  if (!next && selectedSession?.status === "archived") {
                    setSelectedSessionId(undefined);
                    setClassFilter("all");
                  }
                }}
              >
                <Archive className="w-4 h-4 mr-1.5" />
                {showArchived ? "Masquer les archives" : "Revoir les archives"}
                {showArchived && archivedCount > 0 && (
                  <Badge variant="secondary" className="ml-1.5 h-4 px-1 text-[10px]">
                    {archivedCount}
                  </Badge>
                )}
              </Button>
            </div>

            {/* Filtre Classe (désactivé tant que pas de session / pas de résultats) */}
            <div className="space-y-1.5 min-w-[140px] flex-1 max-w-[180px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <GraduationCap className="w-3 h-3" /> Classe
              </label>
              {/* v12 — clic dans le champ + premières lettres de la
                  classe : la liste se filtre immédiatement. */}
              <EntityCombobox
                items={classesInResults.map((c) => ({
                  value: c.id,
                  label: c.name,
                }))}
                value={classFilter}
                onChange={setClassFilter}
                disabled={!autoSessionId || classesInResults.length === 0}
                allowEmpty
                emptyValue="all"
                emptyLabel="Toutes les classes"
                placeholder={
                  !autoSessionId ? "Choisir une session d'abord" : "Toutes les classes"
                }
                searchPlaceholder="Premières lettres de la classe…"
              />
            </div>
          </div>

          {/* Indicateur si filtration active */}
          {classFilter !== "all" && results && (
            <div className="text-[11px] text-muted-foreground flex items-center gap-1.5">
              <ShieldOff className="w-3 h-3" />
              Filtrage par classe — {filteredResults.length} élève(s) affiché(s).
              Le classement est calculé par classe côté serveur.
            </div>
          )}
        </CardContent>
      </Card>

      {/* Session archivée sélectionnée : bandeau lecture seule — les documents
          (classement, synthèse, relevés, bulletins) restent consultables et
          réimprimables ; les écritures sont bloquées par le statut terminal. */}
      {selectedSession?.status === "archived" && (
        <div className="flex items-start gap-2 rounded-lg border border-zinc-300 bg-zinc-100 px-3 py-2 text-xs text-zinc-700">
          <Archive className="mt-0.5 w-3.5 h-3.5 shrink-0" />
          <span>
            Session archivée — {monthLabel(selectedSession.month)} {selectedSession.year}.
            Consultation en lecture seule : le classement, la synthèse, le relevé de
            notes et les bulletins peuvent être revus et réimprimés ci-dessous ; les
            notes ne sont plus modifiables.
          </span>
        </div>
      )}

      {/* === États vides de la cascade stricte === */}
      {waitingForSchool ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <School className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium text-foreground">
              Sélectionnez une école pour afficher les sessions
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              Choisissez une école dans le filtre ci-dessus — les sessions et
              résultats associés s&apos;afficheront automatiquement.
            </p>
          </CardContent>
        </Card>
      ) : waitingForSession ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <Calendar className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium text-foreground">
              Sélectionnez une session pour voir les résultats
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              {sessions.length > 0
                ? `${sessions.length} session(s) disponible(s) — choisissez-en une dans le filtre ci-dessus.`
                : "Aucune session n'a été créée pour cette école. Créez une session dans le module Évaluations."}
            </p>
          </CardContent>
        </Card>
      ) : resultsLoading || !results ? (
        <LoadingState message="Calcul des moyennes et du classement…" />
      ) : error ? (
        <ErrorState message={(error as Error).message} />
      ) : (
        <>
          {/* Statistiques agrégées (toutes classes confondues — Approche A) */}
          <StatisticsGrid stats={results.statistics} averageScale={results.average_scale} />

          {/* Avertissement si notes en brouillon */}
          {results.results.some((r) => r.has_drafts) && (
            <Card className="border-amber-200 bg-amber-50">
              <CardContent className="py-3 flex items-center gap-2.5">
                <AlertCircle className="w-4 h-4 text-amber-600 shrink-0" />
                <p className="text-sm text-amber-800">
                  Certaines notes sont encore en brouillon. Les résultats affichés
                  sont provisoires et seront définitifs après validation de la session.
                </p>
              </CardContent>
            </Card>
          )}

          {/* Tableau de classement */}
          <Card className="border-border/60 overflow-hidden">
            <CardHeader className="pb-3">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <CardTitle className="text-base flex items-center gap-2">
                  <Medal className="w-4 h-4 text-primary" />
                  Classement — {monthLabel(results.month)} {results.year}
                  <span className="text-xs font-normal text-muted-foreground">
                    ({results.school_name || "École inconnue"}
                    {classFilter !== "all" && classesInResults.find((c) => c.id === classFilter)
                      ? ` · ${classesInResults.find((c) => c.id === classFilter)?.name}`
                      : " · toutes classes"}
                    )
                  </span>
                </CardTitle>
                {/* Task 27 — Exports du classement affiché (filtre classe
                    respecté) : PDF = impression navigateur, Word = .doc MSO,
                    Excel = exceljs — lib/classement-exports.ts.
                    Task 71 — production de fichiers (Word / Excel) réservée
                    au Super Admin ; PDF (impression papier) réservé aux
                    rôles print-guard (admin + admin IEP). */}
                <div className="flex items-center gap-1.5">
                  {canPrintClassement && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={exporting !== null}
                      onClick={handleExportPdf}
                      title="Exporter le classement en PDF (impression navigateur)"
                    >
                      {exporting === "pdf" ? (
                        <Loader2 className="w-4 h-4 mr-1.5 animate-spin" />
                      ) : (
                        <FileDown className="w-4 h-4 mr-1.5" />
                      )}
                      PDF
                    </Button>
                  )}
                  {canExport && (
                    <>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={exporting !== null}
                        onClick={handleExportWord}
                        title="Exporter le classement en Word (.doc)"
                      >
                        {exporting === "doc" ? (
                          <Loader2 className="w-4 h-4 mr-1.5 animate-spin" />
                        ) : (
                          <FileText className="w-4 h-4 mr-1.5" />
                        )}
                        Word
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={exporting !== null}
                        onClick={handleExportExcel}
                        title="Exporter le classement en Excel (.xlsx)"
                      >
                        {exporting === "xlsx" ? (
                          <Loader2 className="w-4 h-4 mr-1.5 animate-spin" />
                        ) : (
                          <FileSpreadsheet className="w-4 h-4 mr-1.5" />
                        )}
                        Excel
                      </Button>
                    </>
                  )}
                  {!canPrintClassement && !canExport && <ExportLockBadge />}
                </div>
              </div>
            </CardHeader>
            <CardContent className="p-0">
              <div className="overflow-x-auto scroll-sygren">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-[80px]">Rang</TableHead>
                      <TableHead>Élève</TableHead>
                      <TableHead className="text-center">Moyenne</TableHead>
                      <TableHead>Mention</TableHead>
                      <TableHead className="text-center">Notes</TableHead>
                      <TableHead className="w-[72px] text-center">
                        <span className="sr-only">Détail élève</span>
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredResults.map((r) => (
                      <StudentRow
                        key={r.student_id}
                        result={r}
                        expanded={expandedStudent === r.student_id}
                        averageScale={r.average_scale ?? results.average_scale}
                        onToggle={() =>
                          setExpandedStudent(
                            expandedStudent === r.student_id ? null : r.student_id,
                          )
                        }
                        onEyeClick={() => setDetailStudent(r)}
                      />
                    ))}
                    {filteredResults.length === 0 && (
                      <TableRow>
                        <TableCell colSpan={6} className="py-8 text-center text-sm text-muted-foreground">
                          Aucun élève pour ce filtre.
                        </TableCell>
                      </TableRow>
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>

          {/* Bilan annuel de l'élève expandé — le détail des notes par
              matière est accessible via l'icône œil (Dialog) qui offre
              plus d'informations (stats, évolution, lacunes). */}
          {expandedStudent && (() => {
            const r = results.results.find((r) => r.student_id === expandedStudent);
            return r ? (
              <StudentAnnualCard
                studentId={r.student_id}
                studentName={`${r.last_name} ${r.first_name}`}
                classLevel={r.class_level}
                averageScale={r.average_scale ?? results.average_scale}
              />
            ) : null;
          })()}
        </>
      )}

      {/* === Dialog détail élève (œil) ===
          Ouvert par l'icône Eye dans la colonne d'action de chaque ligne.
          Affiche : stats (moyenne/rang/mention) + évolution vs session
          précédente + notes par matière + lacunes à combler. */}
      <StudentDetailDialog
        student={detailStudent}
        session={selectedSession}
        open={detailStudent !== null}
        onOpenChange={(v) => {
          if (!v) setDetailStudent(null);
        }}
      />
    </div>
  );
}

// === Ligne d'élève dans le classement ===
function StudentRow({
  result,
  expanded,
  onToggle,
  onEyeClick,
  averageScale = 20,
}: {
  result: StudentResult;
  expanded: boolean;
  onToggle: () => void;
  onEyeClick: () => void;
  averageScale?: number;
}) {
  const mentionClass = MENTION_COLOR_CLASSES[result.mention_color] ?? "";
  const isTop = result.rank === 1 && result.has_average;
  const passThreshold = averageScale / 2; // 5 pour /10, 10 pour /20
  return (
    <>
      <TableRow
        className={cn(
          "cursor-pointer hover:bg-muted/40 transition-colors",
          expanded && "bg-muted/30",
          isTop && "bg-primary/[0.03]",
        )}
        onClick={onToggle}
      >
        <TableCell>
          <div className="flex items-center gap-1.5">
            {isTop ? (
              <Trophy className="w-4 h-4 text-primary" />
            ) : result.rank <= 3 && result.has_average ? (
              <Medal className="w-4 h-4 text-amber-500" />
            ) : null}
            <span className="font-semibold text-sm">{result.rank_label}</span>
          </div>
        </TableCell>
        <TableCell>
          <div className="flex flex-col">
            <span className="font-medium">
              {result.last_name} {result.first_name}
            </span>
            <span className="text-[11px] text-muted-foreground font-mono flex items-center gap-1.5">
              {result.matricule}
              {result.class_name && (
                <span className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-muted text-[10px]">
                  <GraduationCap className="w-2.5 h-2.5" />
                  {result.class_name}
                </span>
              )}
            </span>
          </div>
        </TableCell>
        <TableCell className="text-center">
          {result.has_average ? (
            <span
              className={cn(
                "font-bold text-base",
                result.average >= passThreshold ? "text-emerald-600" : "text-amber-600",
              )}
            >
              {result.average.toFixed(2)}/{averageScale}
            </span>
          ) : (
            <span className="text-muted-foreground text-sm">—</span>
          )}
        </TableCell>
        <TableCell>
          <Badge variant="outline" className={cn("text-xs", mentionClass)}>
            {result.mention}
          </Badge>
        </TableCell>
        <TableCell className="text-center text-xs text-muted-foreground">
          {result.graded_count}/{result.total_subjects}
        </TableCell>
        <TableCell>
          <div className="flex items-center justify-center gap-1">
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onEyeClick();
              }}
              className="p-1 rounded text-primary hover:bg-primary/10 transition-colors"
              aria-label={`Voir le détail de ${result.last_name} ${result.first_name}`}
              title="Détail de l'élève"
            >
              <Eye className="w-4 h-4" />
            </button>
            {expanded ? (
              <ChevronUp className="w-4 h-4 text-muted-foreground" />
            ) : (
              <ChevronDown className="w-4 h-4 text-muted-foreground" />
            )}
          </div>
        </TableCell>
      </TableRow>
    </>
  );
}

// === Grille de statistiques de classe ===
function StatisticsGrid({
  stats,
  averageScale = 20,
}: {
  stats: SessionResults["statistics"];
  averageScale?: number;
}) {
  const passThreshold = averageScale / 2; // 5 pour /10, 10 pour /20
  const distinctionThreshold = (averageScale * 14) / 20; // 7 pour /10, 14 pour /20
  const items = [
    {
      label: "Moyenne de classe",
      value: stats.class_average > 0 ? `${stats.class_average.toFixed(2)}/${averageScale}` : "—",
      hint: "moyenne des moyennes",
      icon: <TrendingUp className="w-4 h-4" />,
      tone: "primary",
    },
    {
      label: "Meilleure moyenne",
      value: stats.max_average > 0 ? `${stats.max_average.toFixed(2)}/${averageScale}` : "—",
      hint: "max de la classe",
      icon: <Trophy className="w-4 h-4" />,
      tone: "emerald",
    },
    {
      label: "Moyenne la plus basse",
      value: stats.min_average > 0 ? `${stats.min_average.toFixed(2)}/${averageScale}` : "—",
      hint: "min de la classe",
      icon: <TrendingUp className="w-4 h-4 rotate-180" />,
      tone: "amber",
    },
    {
      label: "Médiane",
      value: stats.median_average > 0 ? `${stats.median_average.toFixed(2)}/${averageScale}` : "—",
      hint: "valeur centrale",
      icon: <Target className="w-4 h-4" />,
      tone: "slate",
    },
    {
      label: "Taux de réussite",
      value: `${stats.pass_rate.toFixed(0)}%`,
      hint: `élèves ≥ ${passThreshold}/${averageScale}`,
      icon: <Award className="w-4 h-4" />,
      tone: "emerald",
    },
    {
      label: "Taux de distinction",
      value: `${stats.distinction_rate.toFixed(0)}%`,
      hint: `élèves ≥ ${distinctionThreshold}/${averageScale}`,
      icon: <Medal className="w-4 h-4" />,
      tone: "primary",
    },
  ];
  return (
    <div className="grid gap-3 grid-cols-2 sm:grid-cols-3 lg:grid-cols-6">
      {items.map((s) => (
        <Card key={s.label} className="border-border/60">
          <CardContent className="py-3">
            <div className="flex items-center justify-between mb-1">
              <span className="text-[10px] font-medium text-muted-foreground uppercase tracking-wide">
                {s.label}
              </span>
              <span
                className={cn(
                  s.tone === "primary" && "text-primary",
                  s.tone === "emerald" && "text-emerald-600",
                  s.tone === "amber" && "text-amber-600",
                  s.tone === "slate" && "text-muted-foreground",
                )}
              >
                {s.icon}
              </span>
            </div>
            <p className="text-xl font-bold">{s.value}</p>
            <p className="text-[10px] text-muted-foreground">{s.hint}</p>
          </CardContent>
        </Card>
      ))}
    </div>
  );
}

function LoadingState({ message }: { message: string }) {
  return (
    <Card>
      <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
        <Loader2 className="w-6 h-6 animate-spin text-primary" />
        <p className="text-sm">{message}</p>
      </CardContent>
    </Card>
  );
}

function ErrorState({ message }: { message: string }) {
  return (
    <Card className="border-destructive/40">
      <CardContent className="py-10 text-center">
        <p className="text-sm text-destructive font-medium">
          Impossible de calculer les résultats
        </p>
        <p className="text-xs text-muted-foreground mt-1">{message}</p>
      </CardContent>
    </Card>
  );
}

// === Onglets du module Résultats ===
// « Classement » : moyennes pondérées et rangs par session (existant) —
//   boutons « Synthèses PDF » et « Relevés PDF » (documents officiels).
// « Plan d'action IEPP » : compositions mensuelles + examens blancs CE/CM —
//   suivi du document officiel du ministère (niveau de maîtrise par élève
//   et par matière ; compositions dérivées du module Notes) — boutons
//   « Plan IEPP (centres) » et « Document officiel ».
// « Suivi pluriannuel » : matrice élève × évaluations — niveau d'étude de
//   chaque élève dans les 4 matières désignées, évaluation après évaluation.
// « Fin d'année » : document officiel « RESULTATS DE FIN D'ANNEE » — âge,
//   scolarités, moyennes (compositions / composition de passage / annuelle),
//   décision du conseil des maîtres + tableau récapitulatif G/F/T.
// « Fichiers CM2 » (Task 84) : fichiers par secteur des élèves de CM2 —
//   notes GÉNÉRÉES depuis le module Évaluations (compositions), aucune
//   saisie ici ; Total et C1 (= Σ/8,5) calculés serveur ; export Excel par
//   secteur (13 colonnes exactes).
// « Palmarès » (Task 70) : TOP 10 par niveau (CP1..CM2) et par sexe
//   (1 tableau FILLES + 1 tableau GARÇONS) après chaque composition et
//   examen blanc — moyennes précalculées, classement inter-écoles du
//   périmètre, exports PDF + Excel.
type ResultsTab =
  | "classement"
  | "cm2"
  | "synthese-globale"
  | "palmares"
  | "pda"
  | "timeline"
  | "fin-annee";

export function ResultsView({
  initialTab,
}: {
  /** Task 23 — onglet à ouvrir initialement (bande déroulante du module
   *  Utilisateurs du directeur : « pda » = plan IEPP centres + document
   *  officiel ; « classement » = synthèses PDF + relevés PDF).
   *  Défaut : « classement ». */
  initialTab?: Extract<ResultsTab, "classement" | "pda">;
} = {}) {
  const [tab, setTab] = useState<ResultsTab>(initialTab ?? "classement");
  // Synthèse globale (toutes les écoles, chaque mois) : onglet visible
  // uniquement pour les rôles multi-écoles (admin / inspector / conseiller)
  // — les données restent de toute façon bornées côté handler.
  const role = useAuthStore((s) => s.user?.role);
  const canSeeGlobalSynthese = role === "admin" || role === "inspector" || role === "conseiller";
  return (
    <Tabs
      value={tab}
      onValueChange={(v) => setTab(v as ResultsTab)}
      className="space-y-4"
    >
      <TabsList className="flex-wrap h-auto">
        <TabsTrigger value="classement" className="gap-1.5">
          <Trophy className="w-3.5 h-3.5" />
          Classement
        </TabsTrigger>
        <TabsTrigger value="cm2" className="gap-1.5">
          <FileSpreadsheet className="w-3.5 h-3.5" />
          Fichiers CM2
        </TabsTrigger>
        <TabsTrigger value="palmares" className="gap-1.5">
          <Medal className="w-3.5 h-3.5" />
          Palmarès
        </TabsTrigger>
        {canSeeGlobalSynthese && (
          <TabsTrigger value="synthese-globale" className="gap-1.5">
            <Building2 className="w-3.5 h-3.5" />
            Synthèse globale
          </TabsTrigger>
        )}
        <TabsTrigger value="pda" className="gap-1.5">
          <FileText className="w-3.5 h-3.5" />
          Plan d&apos;action IEPP
        </TabsTrigger>
        <TabsTrigger value="timeline" className="gap-1.5">
          <TrendingUp className="w-3.5 h-3.5" />
          Suivi pluriannuel
        </TabsTrigger>
        <TabsTrigger value="fin-annee" className="gap-1.5">
          <ClipboardCheck className="w-3.5 h-3.5" />
          Fin d&apos;année
        </TabsTrigger>
      </TabsList>
      <TabsContent value="classement" className="space-y-4">
        <ResultsRankingView />
      </TabsContent>
      <TabsContent value="cm2" className="space-y-4">
        <Cm2FilesView />
      </TabsContent>
      <TabsContent value="palmares" className="space-y-4">
        <PalmaresView />
      </TabsContent>
      {canSeeGlobalSynthese && (
        <TabsContent value="synthese-globale" className="space-y-4">
          <GlobalSyntheseView />
        </TabsContent>
      )}
      <TabsContent value="pda" className="space-y-4">
        <PdaView />
      </TabsContent>
      <TabsContent value="timeline" className="space-y-4">
        <PdaTimelineView />
      </TabsContent>
      <TabsContent value="fin-annee" className="space-y-4">
        <EndOfYearView />
      </TabsContent>
    </Tabs>
  );
}

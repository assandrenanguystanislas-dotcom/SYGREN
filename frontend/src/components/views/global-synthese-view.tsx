"use client";

// === Onglet « Synthèse globale » du module Résultats ===
// SYNTHÈSE GLOBALE DES COMPOSITIONS de TOUTES les écoles, chaque mois,
// exportable en PDF / Word / Excel.
//
// Une ligne par école du périmètre de l'utilisateur (admin = DREN,
// inspector = IEP, conseiller = SECTEUR — RBAC vérifié côté handler ; le
// document du conseiller porte le nom de SON secteur) pour la composition
// mensuelle choisie (mois + année) : effectifs, présents, admis G/F/T +
// taux de réussite + moyenne /20 normalisée. Sections par IEP avec
// sous-totaux + ligne TOTAL GÉNÉRAL.
//
// Les sessions en brouillon ou annulées ne sont pas comptées ; les
// sessions « open » sont signalées (⚠ en cours — chiffres provisoires).
// Onglet masqué pour director/teacher (leur synthèse reste le document
// par école « Synthèses PDF » de l'onglet Classement).

import { Fragment, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Building2,
  Loader2,
  AlertCircle,
  School,
  Users,
  UserCheck,
  Award,
  Target,
  TrendingUp,
  FileDown,
  FileText,
  FileSpreadsheet,
  Calendar,
  CalendarX2,
  GraduationCap,
} from "lucide-react";
import { toast } from "sonner";

import { reportsApi, sessionsApi } from "@/lib/api";
import { useAuthStore } from "@/lib/auth-store";
import { canExportFiles, ExportLockBadge } from "@/lib/doc-export";
import { canPrintInternal } from "@/lib/print-guard";
import { monthLabel } from "@/lib/session-utils";
import type { GlobalSyntheseSchoolRow, SessionWithDetails } from "@/lib/types";
import {
  exportGlobalSyntheseExcel,
  exportGlobalSyntheseWord,
  globalSyntheseFileBase,
  groupByIep,
  printGlobalSyntheseToPdf,
  type GlobalSyntheseExportInput,
} from "@/lib/global-synthese-exports";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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

// Rôles multi-écoles : l'onglet n'a de sens que pour eux (le parent le
// masque pour director/teacher — barrière douce doublée ici).
const MULTI_SCHOOL_ROLES = new Set(["admin", "inspector", "conseiller"]);

// Task 94 — DEUX TYPES de synthèse (« d'une part l'ensemble des classes
// de CP1 au CM1 et d'autre part les classes de CM2 ») : le type choisi
// borne les classes comptées (grades exacts classes.name côté handler)
// et suffixe le titre + le nom de fichier des exports.
const GROUPS: { key: "cp1-cm1" | "cm2"; label: string; hint: string }[] = [
  { key: "cp1-cm1", label: "CP1 → CM1", hint: "toutes les classes hors CM2" },
  { key: "cm2", label: "CM2", hint: "classe d'examen (CEPE)" },
];

export function GlobalSyntheseView() {
  const user = useAuthStore((s) => s.user);
  const canExport = canExportFiles(user?.role);
  const canPrint = canPrintInternal(user?.role);
  const allowed = MULTI_SCHOOL_ROLES.has(user?.role ?? "");

  // === Sélecteurs mois + année (dérivés des sessions de COMPOSITION du
  // périmètre — même scoping que la liste des sessions) ===
  const { data: sessionsData } = useQuery({
    queryKey: ["sessions", "global-synthese"],
    queryFn: () => sessionsApi.list(),
    enabled: allowed,
  });
  const compositionSessions = useMemo(
    () => (sessionsData?.sessions ?? []).filter((s: SessionWithDetails) => s.eval_type === "composition"),
    [sessionsData],
  );
  const years = useMemo(() => {
    const set = new Set<number>();
    for (const s of compositionSessions) set.add(s.year);
    return Array.from(set).sort((a, b) => b - a);
  }, [compositionSessions]);
  const monthsOf = (year: number) => {
    const set = new Set<number>();
    for (const s of compositionSessions) if (s.year === year) set.add(s.month);
    return Array.from(set).sort((a, b) => b - a); // mois les plus récents d'abord
  };

  const [year, setYear] = useState<number | null>(null);
  const [month, setMonth] = useState<number | null>(null);
  const [group, setGroup] = useState<"cp1-cm1" | "cm2">("cp1-cm1");
  const [initialized, setInitialized] = useState(false);

  // Auto-sélection : le couple (année, mois) le plus récent avec
  // composition — jamais d'appel automatique sur un mois vide.
  useEffect(() => {
    if (initialized || years.length === 0) return;
    const y = years[0];
    const ms = monthsOf(y);
    if (ms.length > 0) {
      setYear(y);
      setMonth(ms[0]);
      setInitialized(true);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [years, initialized]);

  const { data, isLoading, error } = useQuery({
    queryKey: ["global-synthese", month, year, group],
    queryFn: () => reportsApi.getGlobalSynthese(month!, year!, group),
    enabled: allowed && month !== null && year !== null,
  });

  // === Task — Exports PDF / Word / Excel (spinner par format, convention
  // « doc »/« xlsx » de la barre du classement) ===
  const [exporting, setExporting] = useState<"pdf" | "doc" | "xlsx" | null>(null);

  const input = useMemo<GlobalSyntheseExportInput | null>(() => {
    if (!data) return null;
    return {
      data,
      monthYearLabel: `MOIS DE ${monthLabel(data.month)} ${data.year}`.toUpperCase(),
    };
  }, [data]);

  const baseName = input ? globalSyntheseFileBase(input) : "synthese-globale";

  const handleExportPdf = async () => {
    if (!input || exporting) return;
    setExporting("pdf");
    try {
      await printGlobalSyntheseToPdf(input, baseName);
    } catch {
      toast.error("Échec de la génération du PDF");
    } finally {
      setExporting(null);
    }
  };

  const handleExportWord = async () => {
    if (!input || exporting) return;
    setExporting("doc");
    try {
      await exportGlobalSyntheseWord(input, `${baseName}.doc`);
      toast.success("Synthèse globale Word générée");
    } catch {
      toast.error("Échec de la génération Word");
    } finally {
      setExporting(null);
    }
  };

  const handleExportExcel = async () => {
    if (!input || exporting) return;
    setExporting("xlsx");
    try {
      await exportGlobalSyntheseExcel(input, `${baseName}.xlsx`);
      toast.success("Synthèse globale Excel générée");
    } catch {
      toast.error("Échec de la génération Excel");
    } finally {
      setExporting(null);
    }
  };

  if (!allowed) {
    return (
      <Card className="border-dashed border-primary/30 bg-primary/5">
        <CardContent className="py-12 text-center">
          <Building2 className="w-8 h-8 mx-auto mb-3 text-primary/50" />
          <p className="text-sm font-medium">Synthèse réservée aux inspecteurs et à l&apos;administration</p>
          <p className="text-xs text-muted-foreground mt-1">
            Votre synthèse d&apos;école reste disponible dans l&apos;onglet Classement (« Synthèses PDF »).
          </p>
        </CardContent>
      </Card>
    );
  }

  const groups = data ? groupByIep(data.schools) : [];
  const t = data?.totals;
  const avgScale = 20; // moyennes normalisées /20

  // Numérotation GLOBALE (N° continue d'une école à l'autre à travers les
  // sections IEP — les lignes du backend sont déjà triées IEP puis école).
  const rowNumbers = useMemo(() => {
    const m = new Map<string, number>();
    data?.schools.forEach((r, i) => m.set(r.school_id, i + 1));
    return m;
  }, [data]);

  const stats = t
    ? [
        {
          label: "Écoles",
          value: String(data!.schools_count),
          hint: "composition du mois",
          icon: <School className="w-4 h-4" />,
          tone: "primary",
        },
        {
          label: "Effectif inscrit",
          value: String(t.inscrits_t),
          hint: `${t.inscrits_g} G · ${t.inscrits_f} F`,
          icon: <Users className="w-4 h-4" />,
          tone: "slate",
        },
        {
          label: "Présents",
          value: String(t.presents_t),
          hint: `${t.presents_g} G · ${t.presents_f} F`,
          icon: <UserCheck className="w-4 h-4" />,
          tone: "slate",
        },
        {
          label: "Admis",
          value: String(t.admis_t),
          hint: `${t.admis_g} G · ${t.admis_f} F`,
          icon: <Award className="w-4 h-4" />,
          tone: "emerald",
        },
        {
          label: "Taux de réussite",
          value: t.presents_t > 0 ? `${t.taux_t.toFixed(0)} %` : "—",
          hint: "admis / présents",
          icon: <Target className="w-4 h-4" />,
          tone: "emerald",
        },
        {
          label: "Moyenne générale",
          value: t.presents_t > 0 ? `${t.moyenne.toFixed(2)}/${avgScale}` : "—",
          hint: "normalisée /20",
          icon: <TrendingUp className="w-4 h-4" />,
          tone: "primary",
        },
      ]
    : [];

  return (
    <div className="space-y-4">
      {/* En-tête + sélecteurs mois/année */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
                <Building2 className="w-4 h-4" />
              </div>
              <div>
                <h2 className="font-semibold text-base">Synthèse globale des compositions</h2>
                <p className="text-xs text-muted-foreground">
                  {user?.role === "conseiller"
                    ? "Les écoles de VOTRE SECTEUR — deux types : CP1 → CM1 et CM2, groupées par inspection (IEP)"
                    : user?.role === "inspector"
                      ? "Les écoles de votre inspection — deux types : CP1 → CM1 et CM2, groupées par inspection (IEP)"
                      : "Toutes les écoles de la DREN — deux types : CP1 → CM1 et CM2, groupées par inspection (IEP)"}
                </p>
              </div>
            </div>
            <div className="flex items-end gap-2.5">
              {/* Task 94 — sélecteur du type de synthèse (CP1 → CM1 / CM2) */}
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <GraduationCap className="w-3 h-3" /> Type
                </label>
                <div className="flex rounded-md border border-input overflow-hidden h-9">
                  {GROUPS.map((g, i) => (
                    <button
                      key={g.key}
                      type="button"
                      onClick={() => setGroup(g.key)}
                      title={`Synthèse ${g.label} — ${g.hint}`}
                      className={cn(
                        "px-3 text-xs font-medium transition-colors",
                        i > 0 && "border-l border-input",
                        group === g.key
                          ? "bg-primary text-primary-foreground"
                          : "bg-background hover:bg-muted text-muted-foreground",
                      )}
                    >
                      {g.label}
                    </button>
                  ))}
                </div>
              </div>
              <div className="space-y-1.5 min-w-[150px]">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <Calendar className="w-3 h-3" /> Mois
                </label>
                <Select
                  value={month !== null ? String(month) : ""}
                  onValueChange={(v) => setMonth(Number(v))}
                  disabled={year === null}
                >
                  <SelectTrigger className="w-full">
                    <SelectValue placeholder={year === null ? "Choisir une année" : "Choisir un mois…"} />
                  </SelectTrigger>
                  <SelectContent>
                    {(year !== null ? monthsOf(year) : []).map((m) => (
                      <SelectItem key={m} value={String(m)}>
                        {monthLabel(m)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5 min-w-[110px]">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <CalendarX2 className="w-3 h-3" /> Année
                </label>
                <Select
                  value={year !== null ? String(year) : ""}
                  onValueChange={(v) => {
                    const y = Number(v);
                    setYear(y);
                    const ms = monthsOf(y);
                    setMonth(ms.length > 0 ? (ms.includes(month!) ? month : ms[0]) : null);
                  }}
                  disabled={years.length === 0}
                >
                  <SelectTrigger className="w-full">
                    <SelectValue placeholder={years.length === 0 ? "Aucune session" : "Choisir…"} />
                  </SelectTrigger>
                  <SelectContent>
                    {years.map((y) => (
                      <SelectItem key={y} value={String(y)}>
                        {y}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>
        </CardContent>
      </Card>

      {isLoading ? (
        <Card>
          <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
            <Loader2 className="w-6 h-6 animate-spin text-primary" />
            <p className="text-sm">Agrégation des résultats de toutes les écoles…</p>
          </CardContent>
        </Card>
      ) : error ? (
        <Card className="border-destructive/40">
          <CardContent className="py-10 text-center">
            <p className="text-sm text-destructive font-medium">Impossible de charger la synthèse globale</p>
            <p className="text-xs text-muted-foreground mt-1">{(error as Error).message}</p>
          </CardContent>
        </Card>
      ) : !data || data.schools.length === 0 ? (
        <Card className="border-dashed border-primary/30 bg-primary/5">
          <CardContent className="py-12 text-center">
            <School className="w-8 h-8 mx-auto mb-3 text-primary/50" />
            <p className="text-sm font-medium">
              {data?.header.sector_name
                ? `Aucune composition de ce mois dans le secteur de ${data.header.sector_name}`
                : "Aucune composition de ce mois dans votre périmètre"}
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              Type {GROUPS.find((g) => g.key === group)?.label} — les sessions en brouillon ou annulées ne
              sont pas comptées ; choisissez un autre mois.
            </p>
          </CardContent>
        </Card>
      ) : (
        <>
          {/* Avertissement sessions provisoires */}
          {data.provisional_count > 0 && (
            <Card className="border-amber-200 bg-amber-50">
              <CardContent className="py-3 flex items-center gap-2.5">
                <AlertCircle className="w-4 h-4 text-amber-600 shrink-0" />
                <p className="text-sm text-amber-800">
                  {data.provisional_count} session(s) encore en cours (non clôturée(s)) — les chiffres de ces
                  écoles sont PROVISOIRES.
                </p>
              </CardContent>
            </Card>
          )}

          {/* Statistiques globales */}
          <div className="grid gap-3 grid-cols-2 sm:grid-cols-3 lg:grid-cols-6">
            {stats.map((s) => (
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

          {/* Tableau groupé par IEP + exports */}
          <Card className="border-border/60 overflow-hidden">
            <CardHeader className="pb-3">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <CardTitle className="text-base flex items-center gap-2">
                  <Building2 className="w-4 h-4 text-primary" />
                  Synthèse {GROUPS.find((g) => g.key === group)?.label} — {monthLabel(data.month)} {data.year}
                  <span className="text-xs font-normal text-muted-foreground">
                    ({data.schools_count} école(s)
                    {data.header.sector_name
                      ? ` — secteur de ${data.header.sector_name}${data.header.single_iep ? ` — IEPP ${data.header.iep_name}` : ""}`
                      : data.header.single_iep
                        ? ` — IEPP ${data.header.iep_name}`
                        : " — toutes inspections"})
                  </span>
                </CardTitle>
                {/* Exports PDF / Word / Excel — Task 71 : Word/Excel réservés
                    au Super Admin, PDF aux rôles print-guard. */}
                <div className="flex items-center gap-1.5">
                  {canPrint && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={exporting !== null}
                      onClick={handleExportPdf}
                      title="Exporter la synthèse globale en PDF (impression navigateur, paysage)"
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
                        title="Exporter la synthèse globale en Word (.doc, paysage)"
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
                        title="Exporter la synthèse globale en Excel (.xlsx)"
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
                  {!canPrint && !canExport && <ExportLockBadge />}
                </div>
              </div>
            </CardHeader>
            <CardContent className="p-0">
              <div className="overflow-x-auto scroll-sygren">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-[44px] text-center">N°</TableHead>
                      <TableHead>École</TableHead>
                      <TableHead colSpan={3} className="text-center border-l">
                        Inscrits
                      </TableHead>
                      <TableHead colSpan={3} className="text-center border-l">
                        Présents
                      </TableHead>
                      <TableHead colSpan={3} className="text-center border-l">
                        Admis
                      </TableHead>
                      <TableHead className="text-center border-l">Taux</TableHead>
                      <TableHead className="text-center">Moy. /20</TableHead>
                    </TableRow>
                    <TableRow>
                      <TableHead />
                      <TableHead className="text-[10px] text-muted-foreground">Code</TableHead>
                      {["G", "F", "T", "G", "F", "T", "G", "F", "T"].map((x, i) => (
                        <TableHead
                          key={`${x}-${i}`}
                          className={cn("text-center", i === 0 && "border-l")}
                        >
                          {x}
                        </TableHead>
                      ))}
                      <TableHead className="border-l" />
                      <TableHead />
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {groups.map((g) => (
                      <Fragment key={g.iepName}>
                        {/* Bande de section IEP */}
                        <TableRow className="bg-emerald-50/60 hover:bg-emerald-50/60">
                          <TableCell colSpan={13} className="font-semibold text-[13px] text-emerald-800">
                            Inspection de {g.iepName}
                            {g.iepRegion ? (
                              <span className="font-normal text-emerald-700/80"> — DREN {g.iepRegion}</span>
                            ) : null}
                          </TableCell>
                        </TableRow>
                        {g.rows.map((r) => (
                          <SchoolRow key={r.school_id} row={r} index={rowNumbers.get(r.school_id) ?? 0} />
                        ))}
                        {/* Sous-total IEP */}
                        <TableRow className="bg-orange-50/70 hover:bg-orange-50/70">
                          <TableCell colSpan={2} className="text-right font-semibold text-[12px]">
                            Total {g.iepName}
                          </TableCell>
                          <SubtotalCells row={g.subtotal} />
                        </TableRow>
                      </Fragment>
                    ))}
                    {/* TOTAL GÉNÉRAL */}
                    {t && (
                      <TableRow className="bg-primary text-primary-foreground hover:bg-primary">
                        <TableCell colSpan={2} className="text-right font-bold text-[12px]">
                          Total général — {data.schools_count} école(s)
                        </TableCell>
                        <TotalCells row={t} />
                      </TableRow>
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </>
      )}
    </div>
  );
}

// === Forme minimale partagée lignes école / sous-totaux / TOTAL ===
type GftLike = Pick<
  GlobalSyntheseSchoolRow,
  | "inscrits_g" | "inscrits_f" | "inscrits_t"
  | "presents_g" | "presents_f" | "presents_t"
  | "admis_g" | "admis_f" | "admis_t"
  | "taux_t" | "presents_t" | "moyenne"
>;

// === Cellules G/F/T d'une ligne de données (inscrits, présents, admis) ===
function GftCells({ row, boldTotal = true }: { row: GftLike; boldTotal?: boolean }) {
  const cell = (v: number, bold = false) => (
    <TableCell className={cn("text-center text-[13px]", bold && "font-semibold")}>
      {v > 0 ? v : 0}
    </TableCell>
  );
  return (
    <>
      {cell(row.inscrits_g)}
      {cell(row.inscrits_f)}
      {cell(row.inscrits_t, boldTotal)}
      {cell(row.presents_g)}
      {cell(row.presents_f)}
      {cell(row.presents_t, boldTotal)}
      {cell(row.admis_g)}
      {cell(row.admis_f)}
      {cell(row.admis_t, boldTotal)}
    </>
  );
}

// === Ligne école ===
function SchoolRow({ row, index }: { row: GlobalSyntheseSchoolRow; index: number }) {
  const provisional = row.status === "open";
  return (
    <TableRow className={cn(provisional && "bg-amber-50/40")}>
      <TableCell className="text-center text-xs text-muted-foreground">{index}</TableCell>
      <TableCell>
        <div className="flex flex-col">
          <span className="font-medium text-[13px] flex items-center gap-1.5">
            {row.school_name}
            {provisional && (
              <Badge variant="outline" className="text-[9px] border-amber-300 text-amber-700 bg-amber-50">
                en cours
              </Badge>
            )}
          </span>
          <span className="text-[10px] text-muted-foreground font-mono">{row.school_code || "—"}</span>
        </div>
      </TableCell>
      <GftCells row={row} />
      <TableCell className="text-center border-l font-semibold text-[13px]">
        {row.presents_t > 0 ? `${row.taux_t.toFixed(0)} %` : "—"}
      </TableCell>
      <TableCell className="text-center font-semibold text-[13px]">
        {row.presents_t > 0 ? row.moyenne.toFixed(2) : "—"}
      </TableCell>
    </TableRow>
  );
}

// === Cellules d'une ligne sous-total IEP ===
function SubtotalCells({ row }: { row: GftLike }) {
  return (
    <>
      <GftCells row={row} />
      <TableCell className="text-center border-l font-semibold text-[13px]">
        {row.presents_t > 0 ? `${row.taux_t.toFixed(0)} %` : "—"}
      </TableCell>
      <TableCell className="text-center font-semibold text-[13px]">
        {row.presents_t > 0 ? row.moyenne.toFixed(2) : "—"}
      </TableCell>
    </>
  );
}

// === Cellules de la ligne TOTAL (fond primaire, texte blanc) ===
function TotalCells({ row }: { row: GftLike }) {
  return (
    <>
      <GftCells row={row} />
      <TableCell className="text-center border-l font-bold text-[13px]">
        {row.presents_t > 0 ? `${row.taux_t.toFixed(0)} %` : "—"}
      </TableCell>
      <TableCell className="text-center font-bold text-[13px]">
        {row.presents_t > 0 ? row.moyenne.toFixed(2) : "—"}
      </TableCell>
    </>
  );
}

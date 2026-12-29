"use client";

// === Vue « Fichiers CM2 » — module Résultats (Task 84) ===
//
// Demande (Task 83) : « les fichiers concernent uniquement les élèves de
// CM2 ; ces fichiers doivent être dans le module Résultats ».
// Précision (Task 84) : « le fichier CM2 du module résultat n'est pas
// différent de celui de l'évaluation — ils ont les mêmes caractéristiques
// mais dans le fichier CM2 du module résultat, les notes ne sont pas
// saisies : les notes du module évaluations sont générées directement dans
// le module résultat ».
//
// Fonctionnement :
//   - LECTURE SEULE : aucune saisie ici — les notes (exploitation, eveil,
//     orthographe, math) sont saisies par les écoles dans le MODULE
//     ÉVALUATIONS (compositions) et apparaissent ici AUTOMATIQUEMENT ;
//   - Le sélecteur liste les ROUNDS de composition (année, N°) détectés
//     dans les sessions d'évaluation réelles — « N°1 — 2026 » agrège toutes
//     les écoles, quel que soit leur mois de composition (sept./oct./nov.) ;
//   - Total = Σ notes (dès 1 note) et C1 = Σ / 8,5 (dès les 4 notes —
//     barèmes CM réels 2–50 / 2–20 : 170/20 = 8,5, soit la moyenne /20)
//     calculés par le serveur, rafraîchis en continu ;
//   - Groupement PAR CENTRE DE COMPOSITION (demande : « mettre le fichier
//     CM2 par centre de composition en se référant au module école ») :
//     chaque école est rattachée à un centre d'examen dans le MODULE
//     ÉCOLES (exam_center_id) — les écoles sans centre forment le groupe
//     « HORS CENTRE » ; le périmètre par rôle est inchangé ;
//   - Périmètre par rôle : admin/inspector = tout, conseiller = son
//     secteur (écoles visibles inchangées), director = son école,
//     teacher = ses classes CM2 ;
//   - Table écran : entête EXACTEMENT celle de la demande (13 colonnes,
//     mêmes libellés et même ordre que l'export Excel) — matricule, nom,
//     prenoms, libecole, codeecole, libiep, iep, exploitation, eveil,
//     orthographe, math, Total, C1 ; iep = 000045, libiep = DABOU 1 ;
//   - Export Excel PAR CENTRE DE COMPOSITION (Super Admin) — les 13
//     colonnes exactes de la demande (lib/cm2-export.ts), notes
//     péremplies + formules ;
//   - PDF / WORD imprimables (Task 86) — route dédiée /cm2-file-doc
//     ouverte dans un nouvel onglet (admin + Admin IEP ; Word réservé au
//     Super Admin côté route, print-guard + doc-export).

import { memo, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ChevronDown,
  ChevronUp,
  Database,
  FileDown,
  FileSpreadsheet,
  Loader2,
  MapPin,
  Printer,
  RefreshCw,
  School,
  Users,
} from "lucide-react";
import { toast } from "sonner";

import { cm2Api } from "@/lib/api";
import { useAuthStore } from "@/lib/auth-store";
import {
  cm2CentreFileBase,
  CM2_IEP_CODE,
  CM2_IEP_LIB,
  exportCm2CentreExcel,
} from "@/lib/cm2-export";
import { canPrintInternal } from "@/lib/print-guard";
import type { Cm2StudentRow, Cm2SubjectInfo } from "@/lib/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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

const NOTE_KEYS = ["exploitation", "eveil", "orthographe", "math"] as const;

const fmt = (n: number | null | undefined) =>
  n == null
    ? "—"
    : Number.isInteger(n)
      ? String(n)
      : String(Math.round(n * 100) / 100);

export function Cm2FilesView() {
  const user = useAuthStore((s) => s.user);
  // Export fichiers = Super Admin — déduit du RÔLE (pas de la réponse du
  // fichier) : le bouton doit être visible AVANT le premier chargement.
  const canExport = user?.role === "admin";
  // PDF / Word imprimables (Task 86) : impression papier = admin + Admin
  // IEP (print-guard) — la route /cm2-file-doc applique la politique
  // complète (Word réservé au Super Admin).
  const canPrint = canPrintInternal(user?.role);
  const [roundKey, setRoundKey] = useState<string>(""); // « année-N°-type » (type = composition | exam_blanc)
  const [centreFilter, setCentreFilter] = useState<string>("all");
  const [exporting, setExporting] = useState(false);

  // Rounds de COMPOSITIONS et d'EXAMENS BLANCS détectés dans le module
  // Évaluations (« toutes les notes saisies se retrouvent aussi dans les
  // fichiers CM2 ») — les comptes « noté(s) » suivent les saisies des
  // écoles en continu. Chaque type garde SES rounds : jamais de mélange.
  const { data: roundsData, isLoading: roundsLoading, refetch: refetchRounds } = useQuery({
    queryKey: ["cm2", "rounds"],
    queryFn: () => cm2Api.listRounds(),
    refetchInterval: 60_000,
  });
  const rounds = roundsData?.rounds ?? [];

  // Round par défaut : l'évaluation la plus récente AVEC notes, sinon la
  // plus récente tout court (rounds triés année DESC, N° DESC par l'API).
  useEffect(() => {
    if (roundKey || rounds.length === 0) return;
    const best = rounds.find((r) => r.notated > 0) ?? rounds[0];
    setRoundKey(`${best.year}-${best.number}-${best.eval_type ?? "composition"}`);
  }, [rounds, roundKey]);

  const [year, number, roundType] = useMemo(() => {
    const m = roundKey.match(/^(\d+)-(\d+)-(composition|exam_blanc)$/);
    return m
      ? [parseInt(m[1], 10), parseInt(m[2], 10), m[3] as "composition" | "exam_blanc"]
      : [undefined, undefined, undefined];
  }, [roundKey]);

  const {
    data: file,
    isLoading: fileLoading,
    error: fileError,
    refetch: refetchFile,
    isFetching: fileFetching,
  } = useQuery({
    queryKey: ["cm2", "file", year, number, roundType],
    queryFn: () => cm2Api.getFile(year!, number!, roundType),
    enabled: year !== undefined && number !== undefined,
    // P2 audit bande passante : le fichier complet pèse ~0,76 Mo en JSON non
    // compressé — le recharger toutes les 120 s consommait jusqu'à 3,6 Go/mois
    // sur le quota Render (5 Go) quand la vue restait ouverte. Rafraîchissement
    // automatique espacé à 10 min + bouton « Rafraîchir » ; les comptes
    // « noté(s) » du sélecteur suivent toujours les saisies (60 s, payload
    // minuscule).
    refetchInterval: 600_000,
  });

  const subjects = file?.subjects ?? [];
  const notated =
    rounds.find(
      (r) =>
        r.year === year &&
        r.number === number &&
        (r.eval_type ?? "composition") === (roundType ?? "composition"),
    )?.notated ?? 0;

  // === Export Excel par centre de composition ===
  const selectedCentreName =
    centreFilter === "all" ? null : centreFilter === "hors" ? "HORS CENTRE" : centreFilter;

  // === Version PDF / Word imprimable (Task 86) — route dédiée
  // /cm2-file-doc ouverte dans un nouvel onglet avec le token, même
  // pattern que les autres documents officiels (students-view). ===
  function openCm2Doc() {
    if (!year || !number || !selectedCentreName) return;
    let token = "";
    try {
      const raw = localStorage.getItem("sygren-auth");
      if (raw) token = JSON.parse(raw)?.state?.token ?? "";
    } catch {
      /* token absent — l'API refusera, la page l'affichera */
    }
    const url = `${window.location.origin}/cm2-file-doc?year=${year}&number=${number}` +
      `&eval_type=${roundType ?? "composition"}` +
      `&centre=${encodeURIComponent(centreFilter)}&t=${encodeURIComponent(token)}`;
    window.open(url, "_blank");
  }
  const handleExport = async () => {
    if (!file || !selectedCentreName) return;
    const group =
      centreFilter === "hors"
        ? file.groups.find((g) => g.centre_id === null)
        : file.groups.find((g) => g.centre_id === centreFilter);
    if (!group || group.schools.length === 0) {
      toast.error("Aucune école dans ce centre de composition");
      return;
    }
    setExporting(true);
    try {
      await exportCm2CentreExcel(
        { round: file.round, centreName: group.centre_name, schools: group.schools },
        `${cm2CentreFileBase(file.round, group.centre_name)}.xlsx`,
      );
      toast.success(
        `Fichier Excel « ${group.centre_name} » généré (${group.schools.length} école(s))`,
      );
    } catch {
      toast.error("Échec de la génération du fichier Excel");
    } finally {
      setExporting(false);
    }
  };

  // Groupes visibles selon le filtre centre de composition.
  const visibleGroups = useMemo(() => {
    if (!file) return [];
    if (centreFilter === "all") return file.groups;
    return file.groups.filter((g) =>
      centreFilter === "hors" ? g.centre_id === null : g.centre_id === centreFilter,
    );
  }, [file, centreFilter]);

  const totalVisible = visibleGroups.reduce(
    (n, g) => n + g.schools.reduce((m, s) => m + s.students.length, 0),
    0,
  );

  const noRounds = !roundsLoading && rounds.length === 0;

  return (
    <div className="space-y-4">
      {/* === En-tête : titre + sélecteurs === */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
                <FileSpreadsheet className="w-4 h-4" />
              </div>
              <div>
                <h2 className="font-semibold text-base">Fichiers CM2 — par centre de composition</h2>
                <p className="text-xs text-muted-foreground">
                  {noRounds
                    ? "Aucune composition d'évaluation — les fichiers apparaissent dès que les écoles ouvrent leurs compositions dans le module Évaluations"
                    : !file
                      ? "Choisissez une composition pour consulter le fichier"
                      : "Notes générées automatiquement depuis le module Évaluations — regroupement selon les centres de composition du module Écoles"}
                </p>
              </div>
            </div>
            {file && (
              <Badge
                variant="outline"
                className="text-xs gap-1 text-emerald-600 border-emerald-300"
              >
                <Database className="w-3 h-3" />
                Source : module Évaluations
              </Badge>
            )}
          </div>

          <div className="flex flex-wrap items-end gap-3">
            {/* Évaluation (round du module Évaluations) : COMPOSITIONS et
                EXAMENS BLANCS — chaque type garde son fichier */}
            <div className="space-y-1.5 flex-1 max-w-[340px] min-w-[220px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <Database className="w-3 h-3" /> Évaluation (module Évaluations)
              </label>
              <Select
                value={roundKey}
                onValueChange={(v) => {
                  setRoundKey(v);
                  setCentreFilter("all");
                }}
                disabled={roundsLoading || rounds.length === 0}
              >
                <SelectTrigger className="w-full overflow-hidden">
                  <SelectValue
                    placeholder={
                      rounds.length === 0 ? "Aucune évaluation" : "Choisir une évaluation…"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {rounds.map((r) => (
                    <SelectItem
                      key={`${r.year}-${r.number}-${r.eval_type ?? "composition"}`}
                      value={`${r.year}-${r.number}-${r.eval_type ?? "composition"}`}
                    >
                      {r.eval_type === "exam_blanc" ? "Examen Blanc" : "Composition"} N°{r.number} — {r.year}
                      {r.notated > 0 ? ` (${r.notated} noté(s))` : " (aucune note)"}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {/* Filtre centre de composition (rattachement module Écoles) */}
            <div className="space-y-1.5 flex-1 max-w-[280px] min-w-[200px] min-w-0">
              <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                <MapPin className="w-3 h-3" /> Centre de composition
              </label>
              <Select
                value={centreFilter}
                onValueChange={setCentreFilter}
                disabled={!file || file.groups.length === 0}
              >
                <SelectTrigger className="w-full overflow-hidden">
                  <SelectValue placeholder="Tous les centres de composition" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">Tous les centres de composition</SelectItem>
                  {file?.groups.map((g) => (
                    <SelectItem key={g.centre_id ?? "hors"} value={g.centre_id ?? "hors"}>
                      {g.centre_name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {/* P2 audit bande passante : rafraîchissement MANUEL des compositions
                et du fichier — le rechargement automatique du fichier complet
                passe de 120 s à 10 min (quota de bande passante Render). */}
            <Button
              size="sm"
              variant="outline"
              disabled={fileFetching}
              onClick={() => {
                refetchRounds();
                refetchFile();
              }}
              title="Recharger les compositions et les notes (les notes suivent les saisies des écoles)"
            >
              <RefreshCw className={cn("w-4 h-4 mr-1.5", fileFetching && "animate-spin")} />
              Rafraîchir
            </Button>

            {/* PDF / Word imprimables (admin + Admin IEP — la route
                applique la politique complète : Word = Super Admin) */}
            {canPrint && (
              <Button
                size="sm"
                variant="outline"
                disabled={!selectedCentreName || !file}
                onClick={openCm2Doc}
                title={
                  selectedCentreName
                    ? "Ouvrir la version imprimable (PDF / Word) du fichier du centre de composition"
                    : "Choisissez un centre de composition pour ouvrir sa version imprimable"
                }
              >
                <Printer className="w-4 h-4 mr-1.5" />
                {selectedCentreName
                  ? `Imprimer / PDF / Word — ${selectedCentreName}`
                  : "Imprimer / PDF / Word (choisir un centre)"}
              </Button>
            )}

            {/* Export Excel par centre de composition (Super Admin) */}
            {canExport && (
              <Button
                size="sm"
                variant="outline"
                disabled={!selectedCentreName || exporting || !file}
                onClick={handleExport}
                title={
                  selectedCentreName
                    ? "Générer le fichier Excel du centre de composition (13 colonnes)"
                    : "Choisissez un centre de composition pour exporter son fichier"
                }
              >
                {exporting ? (
                  <Loader2 className="w-4 h-4 mr-1.5 animate-spin" />
                ) : (
                  <FileDown className="w-4 h-4 mr-1.5" />
                )}
                {selectedCentreName
                  ? `Exporter Excel — ${selectedCentreName}`
                  : "Exporter Excel (choisir un centre)"}
              </Button>
            )}
          </div>

          {/* Barème + formule + compteur */}
          {file && (
            <div className="text-[11px] text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 items-center">
              <span className="font-medium text-foreground">
                Barèmes CM :{" "}
                {subjects
                  .map((s) => `${s.label} ${s.min_score}–${s.max_score}`)
                  .join(" · ")}
              </span>
              <span>
                C1 = (exploitation + eveil + orthographe + math) / {file.c1_divisor} —
                soit la moyenne sur /20 dès que les 4 notes sont présentes
              </span>
              <span className="inline-flex items-center gap-1">
                <Users className="w-3 h-3" />
                {totalVisible} élève(s) CM2 affiché(s)
              </span>
              {notated === 0 && (
                <span className="text-amber-600 font-medium">
                  Aucune note dans le module Évaluations pour cette évaluation
                </span>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* === Contenu === */}
      {roundsLoading || (roundKey && fileLoading && !file) ? (
        <Card>
          <CardContent className="py-16 flex flex-col items-center gap-3 text-muted-foreground">
            <Loader2 className="w-6 h-6 animate-spin text-primary" />
            <p className="text-sm">Chargement…</p>
          </CardContent>
        </Card>
      ) : noRounds ? (
        <Card>
          <CardContent className="py-12 text-center text-muted-foreground">
            <Database className="w-8 h-8 mx-auto mb-3 opacity-40" />
            <p className="text-sm">
              Aucune évaluation disponible — ouvrez le module Évaluations et
              saisissez les notes d&apos;une composition ou d&apos;un examen blanc
              pour voir le fichier CM2 se remplir automatiquement.
            </p>
          </CardContent>
        </Card>
      ) : fileError ? (
        <Card className="border-destructive/40">
          <CardContent className="py-10 text-center">
            <p className="text-sm text-destructive font-medium">
              Impossible de charger le fichier CM2
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              {(fileError as Error).message}
            </p>
          </CardContent>
        </Card>
      ) : !file ? (
        <Card>
          <CardContent className="py-12 text-center text-muted-foreground">
            <FileSpreadsheet className="w-8 h-8 mx-auto mb-3 opacity-40" />
            <p className="text-sm">Sélectionnez une composition dans la liste</p>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-4">
          {visibleGroups.map((g) => (
            <CenterCard key={g.centre_id ?? "hors"} group={g} subjects={subjects} />
          ))}
          {visibleGroups.length === 0 && (
            <Card>
              <CardContent className="py-10 text-center text-sm text-muted-foreground">
                Aucun élève de CM2 dans ce périmètre.
              </CardContent>
            </Card>
          )}
        </div>
      )}
    </div>
  );
}

// === Carte d'un centre de composition : bandeau + écoles + lignes élèves
// (lecture seule). Le centre est celui du MODULE ÉCOLES (exam_center_id) ===
interface CenterCardProps {
  group: { centre_id: string | null; centre_name: string; schools: {
    school_id: string; school_name: string; school_code: string; students: Cm2StudentRow[];
  }[] };
  subjects: Cm2SubjectInfo[];
}

function CenterCard({ group, subjects }: CenterCardProps) {
  const [collapsed, setCollapsed] = useState(false);
  const nSchools = group.schools.length;
  const nStudents = group.schools.reduce((n, s) => n + s.students.length, 0);
  const nGraded = group.schools.reduce(
    (n, s) =>
      n +
      s.students.filter((st) =>
        NOTE_KEYS.some((k) => st[`note_${k}` as keyof Cm2StudentRow] != null),
      ).length,
    0,
  );

  return (
    <Card className="border-border/60">
      <CardHeader className="py-3 cursor-pointer select-none" onClick={() => setCollapsed((c) => !c)}>
        <CardTitle className="text-sm flex items-center justify-between gap-2">
          <span className="flex items-center gap-2 min-w-0">
            {collapsed ? (
              <ChevronDown className="w-4 h-4 text-muted-foreground" />
            ) : (
              <ChevronUp className="w-4 h-4 text-muted-foreground" />
            )}
            <MapPin className="w-4 h-4 text-primary shrink-0" />
            <span className="truncate font-semibold">{group.centre_name}</span>
          </span>
          <span className="flex items-center gap-2 text-xs font-normal text-muted-foreground shrink-0">
            <Badge variant="outline" className="text-[11px]">
              {nSchools} école(s)
            </Badge>
            <Badge variant="outline" className="text-[11px]">
              {nStudents} élève(s)
            </Badge>
            <Badge variant="outline" className="text-[11px]">
              {nGraded} noté(s)
            </Badge>
          </span>
        </CardTitle>
      </CardHeader>
      {!collapsed && (
        <CardContent className="p-0">
          {group.schools.map((sch) => (
            <div key={sch.school_id}>
              <div className="bg-muted/60 border-y px-4 py-1.5 text-xs font-semibold flex items-center gap-2">
                <School className="w-3 h-3 text-muted-foreground" />
                ECOLE : {sch.school_name} — CODE : {sch.school_code} —{" "}
                {sch.students.length} élève(s)
              </div>
              <div className="overflow-x-auto">
                <Table>
                  <TableHeader>
                    <TableRow className="hover:bg-transparent">
                      {/* Entête = les 13 libellés EXACTS de la demande, dans
                          l'ordre demandé (identique à l'export Excel) */}
                      <TableHead className="h-8 w-[110px]">matricule</TableHead>
                      <TableHead className="h-8 min-w-[130px]">nom</TableHead>
                      <TableHead className="h-8 min-w-[130px]">prenoms</TableHead>
                      <TableHead className="h-8 min-w-[150px]">libecole</TableHead>
                      <TableHead className="h-8 text-center w-[80px]">codeecole</TableHead>
                      <TableHead className="h-8 text-center w-[90px]">libiep</TableHead>
                      <TableHead className="h-8 text-center w-[80px]">iep</TableHead>
                      {NOTE_KEYS.map((k) => {
                        const subj = subjects.find((s) => s.key === k);
                        return (
                          <TableHead key={k} className="h-8 text-center w-[86px]">
                            <span title={subj ? `barème CM : ${subj.min_score}–${subj.max_score} (${subj.subject_name ?? "?"})` : undefined}>
                              {k}
                              {subj && (
                                <span className="block text-[9px] font-normal text-muted-foreground">
                                  {subj.min_score}–{subj.max_score}
                                </span>
                              )}
                            </span>
                          </TableHead>
                        );
                      })}
                      <TableHead className="h-8 text-center w-[70px]">Total</TableHead>
                      <TableHead className="h-8 text-center w-[70px]">C1</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sch.students.map((row) => (
                      <Cm2Row key={row.student_id} row={row} />
                    ))}
                  </TableBody>
                </Table>
              </div>
            </div>
          ))}
        </CardContent>
      )}
    </Card>
  );
}

// === Ligne élève (mémoïsée — lecture seule, notes du module Évaluations).
// Les 13 colonnes de la demande : identité + libecole/codeecole (école de
// l'élève), libiep/iep (constantes 000045 / DABOU 1), 4 notes, Total, C1 ===
const Cm2Row = memo(function Cm2Row({ row }: { row: Cm2StudentRow }) {
  return (
    <TableRow>
      <TableCell className="py-1.5 font-mono text-xs text-muted-foreground">
        {row.matricule ?? "—"}
      </TableCell>
      <TableCell className="py-1.5 font-medium text-sm">{row.nom}</TableCell>
      <TableCell className="py-1.5 text-sm">{row.prenoms}</TableCell>
      <TableCell className="py-1.5 text-sm">{row.school_name}</TableCell>
      <TableCell className="py-1.5 text-center font-mono text-xs">
        {row.school_code}
      </TableCell>
      <TableCell className="py-1.5 text-center text-sm">{CM2_IEP_LIB}</TableCell>
      <TableCell className="py-1.5 text-center font-mono text-xs">
        {CM2_IEP_CODE}
      </TableCell>
      {NOTE_KEYS.map((k) => (
        <TableCell key={k} className="py-1.5 text-center text-sm font-medium">
          {fmt(row[`note_${k}` as keyof Cm2StudentRow] as number | null)}
        </TableCell>
      ))}
      <TableCell className="py-1.5 text-center font-semibold text-sm">
        {fmt(row.total)}
      </TableCell>
      <TableCell className="py-1.5 text-center font-bold text-sm">
        {row.c1 != null ? (
          <span className={cn(row.c1 >= 10 ? "text-emerald-600" : "text-amber-600")}>
            {row.c1.toFixed(2)}
          </span>
        ) : (
          "—"
        )}
      </TableCell>
    </TableRow>
  );
});

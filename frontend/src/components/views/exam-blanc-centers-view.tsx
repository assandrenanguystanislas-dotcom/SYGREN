"use client";

/**
 * Écran « Centres d'examens » — SAISIE DES NOTES EXAMENS BLANCS.
 *
 * Demande utilisateur :
 *  « lorsqu'on clique sur "saisie des notes examens blancs", on a centres
 *   d'examens, choisir une session et bande deroulante ou on a nom et
 *   prenoms, choix du centre. une fois le centre choisi nous recevons a
 *   l'ecran un nouveau code qui permettra a chaque president de centre
 *   d'avoir acces a son centre. une fois la session terminée ce code
 *   n'est plus valable. »
 *
 * Accessible depuis :
 *  - le module Évaluations → onglet Compositions → « Saisie des notes
 *    examens blancs » (admin + admin IEP) ;
 *  - la pilule « Examens blancs » de l'écran de connexion avec le CODE
 *    MAÎTRE 0011 (rôle exam_admin — entre Admin et Directeur).
 *
 * Le président saisit SON code (généré ici) dans la même pilule pour
 * accéder à la saisie des notes des écoles de SON centre.
 */

import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Building2,
  CalendarDays,
  Copy,
  KeyRound,
  Loader2,
  ShieldBan,
  ShieldCheck,
  Tent,
  UserRound,
} from "lucide-react";
import { toast } from "sonner";

import { examBlancApi, examCentersApi } from "@/lib/api";
import { monthLabel } from "@/lib/session-utils";
import type {
  ExamBlancCodeWithDetails,
  ExamBlancGroup,
  ExamCenterWithStats,
} from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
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

// Libellé d'un groupe de sessions d'examen blanc.
function groupLabel(g: ExamBlancGroup): string {
  return `Examen Blanc N°${g.eval_number} — ${monthLabel(g.month)} ${g.session_year}`;
}

// Badge de validité d'un code (calculée côté serveur).
function CodeStatusBadge({ code }: { code: ExamBlancCodeWithDetails }) {
  if (code.status === "revoked") {
    return (
      <Badge variant="outline" className="gap-1 text-muted-foreground border-muted-foreground/40">
        <ShieldBan className="w-3 h-3" />
        Révoqué
      </Badge>
    );
  }
  if (code.expired) {
    return (
      <Badge variant="outline" className="gap-1 text-amber-700 border-amber-400 bg-amber-50">
        <ShieldBan className="w-3 h-3" />
        Terminé — session clôturée
      </Badge>
    );
  }
  return (
    <Badge variant="outline" className="gap-1 text-emerald-700 border-emerald-400 bg-emerald-50">
      <ShieldCheck className="w-3 h-3" />
      Actif
    </Badge>
  );
}

export function ExamBlancCentersView() {
  const queryClient = useQueryClient();

  // === Sélections (session → président → centre) ===
  const [groupKey, setGroupKey] = useState<string>(""); // "year:number"
  const [presidentName, setPresidentName] = useState<string>("");
  const [centerId, setCenterId] = useState<string>("");

  const [generating, setGenerating] = useState(false);
  // Dernier code généré (affiché EN GRAND jusqu'à la prochaine génération).
  const [lastGenerated, setLastGenerated] = useState<
    null | { code: string; center: string; president: string; session: string }
  >(null);

  // Groupes de sessions exam blanc (année + numéro).
  const { data: groupsData, isLoading: groupsLoading } = useQuery({
    queryKey: ["exam-blanc", "groups"],
    queryFn: () => examBlancApi.groups(),
  });
  const groups: ExamBlancGroup[] = useMemo(
    () => groupsData?.groups ?? [],
    [groupsData],
  );

  // Bande déroulante « Nom et prénoms » — directeurs du périmètre.
  const { data: presidentsData } = useQuery({
    queryKey: ["exam-blanc", "presidents"],
    queryFn: () => examBlancApi.presidents(),
  });
  const presidents = presidentsData?.presidents ?? [];

  // Centres d'examen (scope serveur : admin/exam_admin = tous, inspector = son IEP).
  const { data: centersData } = useQuery({
    queryKey: ["exam-blanc", "centers"],
    queryFn: () => examCentersApi.list(),
  });
  const centers: ExamCenterWithStats[] = centersData?.exam_centers ?? [];

  // Codes déjà générés (liste de suivi + révocation).
  const { data: codesData, isLoading: codesLoading } = useQuery({
    queryKey: ["exam-blanc", "codes"],
    queryFn: () => examBlancApi.listCodes(),
  });
  const codes: ExamBlancCodeWithDetails[] = codesData?.codes ?? [];

  const selectedGroup = groups.find(
    (g) => `${g.session_year}:${g.eval_number}` === groupKey,
  );
  const selectedCenter = centers.find((c) => c.id === centerId);
  const canGenerate = !!(selectedGroup && presidentName.trim() && selectedCenter);

  async function handleGenerate() {
    if (!selectedGroup || !presidentName.trim() || !selectedCenter) return;
    setGenerating(true);
    try {
      const res = await examBlancApi.createCode({
        session_year: selectedGroup.session_year,
        eval_number: selectedGroup.eval_number,
        center_id: selectedCenter.id,
        president_name: presidentName.trim(),
      });
      setLastGenerated({
        code: res.code.code,
        center: res.center_name,
        president: res.code.president_name,
        session: `Examen Blanc N°${res.code.eval_number} — ${monthLabel(res.code.session_month)} ${res.code.session_year}`,
      });
      if (res.center_opened) {
        toast.info(
          `Centre ouvert pour la session : ${res.schools_count} école(s) enclenchée(s), ${res.exempted_classes} classe(s) non-CM2 exemptée(s)`,
        );
      }
      toast.success(`Code ${res.code.code} généré`, {
        description: `Président : ${res.code.president_name} — Centre : ${res.center_name}`,
      });
      await queryClient.invalidateQueries({ queryKey: ["exam-blanc", "codes"] });
    } catch (e) {
      toast.error("Génération impossible", {
        description: e instanceof Error ? e.message : "Erreur inconnue",
      });
    } finally {
      setGenerating(false);
    }
  }

  async function handleRevoke(code: ExamBlancCodeWithDetails) {
    try {
      await examBlancApi.revokeCode(code.id);
      toast.success(`Code ${code.code} révoqué`);
      await queryClient.invalidateQueries({ queryKey: ["exam-blanc", "codes"] });
    } catch (e) {
      toast.error("Révocation impossible", {
        description: e instanceof Error ? e.message : "Erreur inconnue",
      });
    }
  }

  return (
    <div className="space-y-4">
      {/* === En-tête « CENTRES D'EXAMENS » === */}
      <Card className="border-border/60">
        <CardContent className="py-4 space-y-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary/10 text-primary">
              <Tent className="w-4 h-4" />
            </div>
            <div>
              <h2 className="font-semibold text-base">Centres d&apos;examens</h2>
              <p className="text-xs text-muted-foreground">
                Saisie des notes examens blancs — choisir une session, le
                président (nom et prénoms), le centre : le code d&apos;accès du
                président est affiché à l&apos;écran. Il n&apos;est plus valable une
                fois la session terminée.
              </p>
            </div>
          </div>

          {/* Les TROIS sélections demandées — session, président, centre */}
          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1.5">
              <label className="text-xs font-medium flex items-center gap-1.5">
                <CalendarDays className="w-3.5 h-3.5 text-muted-foreground" />
                Choisir une session
              </label>
              <Select value={groupKey} onValueChange={setGroupKey}>
                <SelectTrigger className="w-full">
                  <SelectValue placeholder={groupsLoading ? "Chargement…" : "Session d'examen blanc"} />
                </SelectTrigger>
                <SelectContent>
                  {groups.length === 0 && (
                    <div className="px-3 py-2 text-xs text-muted-foreground">
                      Aucune session d&apos;examen blanc — créez-la d&apos;abord
                      (module Évaluations &gt; Sessions).
                    </div>
                  )}
                  {groups.map((g) => (
                    <SelectItem key={`${g.session_year}:${g.eval_number}`} value={`${g.session_year}:${g.eval_number}`}>
                      {groupLabel(g)}{" "}
                      {g.open_count > 0
                        ? `(${g.open_count} session(s) ouverte(s))`
                        : "(terminée)"}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium flex items-center gap-1.5">
                <UserRound className="w-3.5 h-3.5 text-muted-foreground" />
                Nom et prénoms (président)
              </label>
              <Select value={presidentName} onValueChange={setPresidentName}>
                <SelectTrigger className="w-full">
                  <SelectValue placeholder="Bande déroulante des directeurs" />
                </SelectTrigger>
                <SelectContent>
                  {presidents.map((p) => (
                    <SelectItem key={p.id} value={p.full_name}>
                      {p.full_name}
                      {p.school_name ? ` — ${p.school_name}` : ""}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium flex items-center gap-1.5">
                <Building2 className="w-3.5 h-3.5 text-muted-foreground" />
                Choix du centre
              </label>
              <Select value={centerId} onValueChange={setCenterId}>
                <SelectTrigger className="w-full">
                  <SelectValue placeholder="Centre d'examen" />
                </SelectTrigger>
                <SelectContent>
                  {centers.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name} ({c.school_count} école(s))
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <Button onClick={handleGenerate} disabled={!canGenerate || generating}>
              {generating ? (
                <Loader2 className="w-4 h-4 mr-2 animate-spin" />
              ) : (
                <KeyRound className="w-4 h-4 mr-2" />
              )}
              Générer le code d&apos;accès du président
            </Button>
            <p className="text-xs text-muted-foreground">
              Dès que le centre est choisi, le code permet au président
              d&apos;accéder à son centre via la pilule « Examens blancs » de
              l&apos;écran de connexion.
            </p>
          </div>

          {/* === LE NOUVEAU CODE AFFICHÉ À L'ÉCRAN === */}
          {lastGenerated && (
            <div className="rounded-xl border-2 border-emerald-300 bg-emerald-50/70 p-4 flex flex-wrap items-center justify-between gap-4">
              <div className="space-y-1">
                <p className="text-xs font-medium text-emerald-800 uppercase tracking-wide">
                  Nouveau code d&apos;accès — à communiquer au président
                </p>
                <p className="font-mono text-4xl font-bold tracking-[0.25em] text-emerald-900">
                  {lastGenerated.code}
                </p>
                <p className="text-xs text-emerald-800">
                  {lastGenerated.president} — Centre {lastGenerated.center} —{" "}
                  {lastGenerated.session}
                </p>
                <p className="text-[11px] text-emerald-700">
                  Valable tant que la session est ouverte. Une fois la session
                  terminée, ce code n&apos;est plus valable.
                </p>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(lastGenerated.code);
                    toast.success("Code copié");
                  } catch {
                    toast.error("Copie impossible");
                  }
                }}
              >
                <Copy className="w-3.5 h-3.5 mr-1.5" />
                Copier
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      {/* === Codes générés — suivi + révocation === */}
      <Card className="border-border/60">
        <CardContent className="py-4">
          <h3 className="font-semibold text-sm mb-3">Codes des présidents de centre</h3>
          {codesLoading ? (
            <div className="py-8 flex justify-center text-muted-foreground text-sm">
              <Loader2 className="w-5 h-5 animate-spin" />
            </div>
          ) : codes.length === 0 ? (
            <p className="py-6 text-center text-sm text-muted-foreground">
              Aucun code généré — choisissez une session, un président et un
              centre ci-dessus.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Code</TableHead>
                    <TableHead>Session</TableHead>
                    <TableHead>Centre</TableHead>
                    <TableHead>Président</TableHead>
                    <TableHead>Statut</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {codes.map((c) => (
                    <TableRow key={c.id}>
                      <TableCell className="font-mono font-semibold tracking-widest">
                        {c.code}
                      </TableCell>
                      <TableCell className="text-xs">
                        Examen Blanc N°{c.eval_number} — {monthLabel(c.session_month)} {c.session_year}
                      </TableCell>
                      <TableCell className="text-xs">{c.center_name || "—"}</TableCell>
                      <TableCell className="text-xs">{c.president_name}</TableCell>
                      <TableCell>
                        <CodeStatusBadge code={c} />
                      </TableCell>
                      <TableCell className="text-right">
                        {c.status === "active" && !c.expired ? (
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-7 text-xs text-red-600 border-red-300 hover:bg-red-50"
                            onClick={() => handleRevoke(c)}
                          >
                            <ShieldBan className="w-3 h-3 mr-1" />
                            Révoquer
                          </Button>
                        ) : (
                          <span className="text-xs text-muted-foreground">—</span>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

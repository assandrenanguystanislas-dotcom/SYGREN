"use client";

import { useState } from "react";
import { BookOpenCheck, Calendar, ClipboardList, ListChecks, Tent } from "lucide-react";

import { useAuthStore } from "@/lib/auth-store";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Card, CardContent } from "@/components/ui/card";
import { SessionsView } from "./sessions-view";
import { GradesGrid } from "./grades-view";
import { ExamBlancCentersView } from "./exam-blanc-centers-view";

/**
 * Vue unifiée "Évaluations" — Sessions + Saisie des notes + Compositions.
 *
 * Onglet « Compositions » (demande utilisateur) : après « Sessions » et
 * « Saisie des notes », ajouter « des compositions » d'où on aura
 * « Saisie des notes des compositions » et, SUR LA MÊME LIGNE,
 * « Saisie des notes examens blancs » (écran Centres d'examens —
 * génération des codes des présidents de centre).
 *
 * RBAC :
 *   - admin : voit les 3 onglets (Sessions + Saisie + Compositions, les 2
 *     entrées de l'onglet Compositions) ;
 *   - inspector : « Sessions » + « Compositions » (uniquement l'entrée
 *     examens blancs — la gestion des centres d'examens est son rôle) ;
 *   - director : voit les 3 onglets (Compositions = saisie des compositions
 *     de son école ; l'écran examens blancs est masqué — les notes de ses
 *     élèves apparaissent à la fin de la session) ;
 *   - teacher : voit les 3 onglets (saisie = sa tâche principale, onglet
 *     par défaut « grades » ; examens blancs masqué).
 */
export function EvaluationsView() {
  const user = useAuthStore((s) => s.user);
  const defaultTab = user?.role === "teacher" ? "grades" : "sessions";
  const [tab, setTab] = useState(defaultTab);

  const canSeeSessions = true; // tous les rôles authentifiés
  const canSeeGrades =
    user?.role === "teacher" || user?.role === "director" || user?.role === "admin";
  // Gestion des centres d'examens (« Saisie des notes examens blancs ») :
  // admin + admin IEP uniquement — les présidents passent par la pilule
  // « Examens blancs » de l'écran de connexion (code généré).
  const canSeeExamBlanc =
    user?.role === "admin" || user?.role === "inspector";
  // L'onglet Compositions est visible pour tout le monde (son contenu
  // dépend des permissions ci-dessus).
  const canSeeCompositions = true;

  const visibleTabs = [
    canSeeSessions && "sessions",
    canSeeGrades && "grades",
    canSeeCompositions && "compositions",
  ].filter(Boolean) as string[];

  // Si l'onglet courant n'est plus accessible, utiliser le 1er disponible
  const activeTab = visibleTabs.includes(tab) ? tab : visibleTabs[0] ?? "sessions";

  // Inspecteur → un seul onglet (Sessions) → rendu direct
  if (visibleTabs.length <= 1) {
    if (visibleTabs[0] === "sessions") return <SessionsView />;
    if (visibleTabs[0] === "grades") return <GradesGrid />;
    return <SessionsView />;
  }

  return (
    <Tabs value={activeTab} onValueChange={setTab} className="space-y-4">
      <TabsList>
        <TabsTrigger value="sessions">
          <Calendar className="w-4 h-4 mr-1.5" />
          Sessions
        </TabsTrigger>
        {canSeeGrades && (
          <TabsTrigger value="grades">
            <ClipboardList className="w-4 h-4 mr-1.5" />
            Saisie des notes
          </TabsTrigger>
        )}
        <TabsTrigger value="compositions">
          <BookOpenCheck className="w-4 h-4 mr-1.5" />
          Compositions
        </TabsTrigger>
      </TabsList>
      <TabsContent value="sessions">
        <SessionsView />
      </TabsContent>
      {canSeeGrades && (
        <TabsContent value="grades">
          <GradesGrid />
        </TabsContent>
      )}
      <TabsContent value="compositions">
        <CompositionsTab
          canSeeGrades={canSeeGrades}
          canSeeExamBlanc={canSeeExamBlanc}
        />
      </TabsContent>
    </Tabs>
  );
}

/**
 * Contenu de l'onglet « Compositions » : deux entrées SUR LA MÊME LIGNE —
 * « Saisie des notes des compositions » et « Saisie des notes examens
 * blancs ». Une seule entrée disponible → rendu direct (sans carte
 * d'ouverture) ; deux entrées → deux cartes côte à côte.
 */
function CompositionsTab({
  canSeeGrades,
  canSeeExamBlanc,
}: {
  canSeeGrades: boolean;
  canSeeExamBlanc: boolean;
}) {
  const [entry, setEntry] = useState<null | "compositions" | "exam_blanc">(null);

  // Un seul accès possible → rendu direct (ex : inspecteur = examens blancs).
  if (canSeeGrades && !canSeeExamBlanc) {
    return (
      <GradesGrid
        restrictEvalType="composition"
        title="Saisie des notes des compositions"
      />
    );
  }
  if (!canSeeGrades && canSeeExamBlanc) {
    return <ExamBlancCentersView />;
  }
  if (!canSeeGrades && !canSeeExamBlanc) {
    return (
      <Card>
        <CardContent className="py-10 text-center text-sm text-muted-foreground">
          Aucune saisie disponible pour votre fonction.
        </CardContent>
      </Card>
    );
  }

  if (entry === "compositions") {
    return (
      <div className="space-y-3">
        <button
          type="button"
          onClick={() => setEntry(null)}
          className="text-xs font-medium text-primary hover:underline inline-flex items-center gap-1"
        >
          ← Retour aux compositions
        </button>
        <GradesGrid
          restrictEvalType="composition"
          title="Saisie des notes des compositions"
        />
      </div>
    );
  }
  if (entry === "exam_blanc") {
    return (
      <div className="space-y-3">
        <button
          type="button"
          onClick={() => setEntry(null)}
          className="text-xs font-medium text-primary hover:underline inline-flex items-center gap-1"
        >
          ← Retour aux compositions
        </button>
        <ExamBlancCentersView />
      </div>
    );
  }

  // === Les DEUX entrées SUR LA MÊME LIGNE (demande utilisateur) ===
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <button
        type="button"
        onClick={() => setEntry("compositions")}
        className="text-left rounded-xl border border-border/70 bg-card p-5 transition-colors hover:border-primary/50 hover:bg-primary/[0.03] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40"
      >
        <div className="flex items-start gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
            <ListChecks className="w-5 h-5" />
          </div>
          <div className="space-y-1">
            <h3 className="font-semibold">Saisie des notes des compositions</h3>
            <p className="text-xs text-muted-foreground">
              Compositions mensuelles et de passage — grille de saisie par
              école, classe et session.
            </p>
          </div>
        </div>
      </button>

      <button
        type="button"
        onClick={() => setEntry("exam_blanc")}
        className="text-left rounded-xl border border-border/70 bg-card p-5 transition-colors hover:border-primary/50 hover:bg-primary/[0.03] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40"
      >
        <div className="flex items-start gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-emerald-100 text-emerald-700">
            <Tent className="w-5 h-5" />
          </div>
          <div className="space-y-1">
            <h3 className="font-semibold">Saisie des notes examens blancs</h3>
            <p className="text-xs text-muted-foreground">
              Centres d&apos;examens — choisir une session, le président (nom
              et prénoms) et le centre : un code d&apos;accès est généré pour le
              président, valable tant que la session est ouverte.
            </p>
          </div>
        </div>
      </button>
    </div>
  );
}

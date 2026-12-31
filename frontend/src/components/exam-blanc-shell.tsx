"use client";

/**
 * Shell dédié « EXAMENS BLANCS » — les deux identités par CODE (sans
 * compte users dans la table users) :
 *
 *   - role "exam_admin" (code maître 0011, pilule « Examens blancs »
 *     insérée ENTRE Admin et Directeur à l'écran de connexion) :
 *     écran « Centres d'examens » — génération des codes des présidents ;
 *
 *   - role "center_president" (code généré communiqué par
 *     l'administration) : saisie des notes d'examen blanc des écoles de
 *     SON centre — tant que la session est ouverte ; une fois la session
 *     terminée, le code n'est plus valable (contrôle serveur à chaque
 *     écriture) et chaque directeur retrouve les notes de ses élèves dans
 *     les sessions de son école.
 *
 * Ce shell ne passe PAS par la nav dynamique (modules[]) : un écran unique
 * par rôle, en-tête tricolore SYGREN + déconnexion.
 */

import { GraduationCap, LogOut, ShieldCheck, Tent, UserRound, KeyRound } from "lucide-react";
import { toast } from "sonner";

import { useAuthStore } from "@/lib/auth-store";
import { GradesGrid } from "@/components/views/grades-view";
import { ExamBlancCentersView } from "@/components/views/exam-blanc-centers-view";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";

export function ExamBlancShell() {
  const user = useAuthStore((s) => s.user);
  const logout = useAuthStore((s) => s.logout);
  const isPresident = user?.role === "center_president";

  return (
    <div className="min-h-screen bg-background">
      {/* Bande tricolore — charte Côte d'Ivoire */}
      <div className="h-1.5 ci-flag-stripe" aria-hidden="true" />

      {/* En-tête */}
      <header className="border-b bg-card">
        <div className="max-w-7xl mx-auto px-4 py-3 flex items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-md shadow-primary/25">
              <GraduationCap className="w-6 h-6" />
            </div>
            <div>
              <h1 className="font-bold leading-tight">SYGREN — Examens blancs</h1>
              <p className="text-xs text-muted-foreground">
                {isPresident
                  ? "Président de centre — saisie des notes de son centre"
                  : "Gestion des centres d'examens (code d'accès 0011)"}
              </p>
            </div>
          </div>
          <div className="flex items-center gap-3">
            <div className="hidden sm:flex items-center gap-2">
              {isPresident ? (
                <Badge variant="outline" className="gap-1.5">
                  <UserRound className="w-3 h-3" />
                  {user?.full_name}
                </Badge>
              ) : (
                <Badge variant="outline" className="gap-1.5">
                  <KeyRound className="w-3 h-3" />
                  Code maître 0011
                </Badge>
              )}
            </div>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                logout();
                toast.success("Déconnecté");
              }}
            >
              <LogOut className="w-3.5 h-3.5 mr-1.5" />
              Déconnexion
            </Button>
          </div>
        </div>
      </header>

      <main className="max-w-7xl mx-auto px-4 py-5 space-y-4">
        {isPresident ? (
          <>
            {/* Rappel du périmètre du président : SON centre, LA session de
                son code, saisie possible tant que la session est ouverte. */}
            <div className="rounded-xl border border-emerald-200 bg-emerald-50/60 px-4 py-3 flex flex-wrap items-center gap-x-6 gap-y-1">
              <span className="flex items-center gap-1.5 text-sm font-medium text-emerald-900">
                <Tent className="w-4 h-4" />
                Centre d&apos;examen
              </span>
              <span className="flex items-center gap-1.5 text-sm text-emerald-800">
                <ShieldCheck className="w-4 h-4" />
                Saisie ouverte tant que la session est active
              </span>
              <span className="text-xs text-emerald-700">
                À la fin de la session, chaque directeur d&apos;école verra les
                notes de ses élèves.
              </span>
            </div>
            <GradesGrid />
          </>
        ) : (
          <ExamBlancCentersView />
        )}
      </main>
    </div>
  );
}

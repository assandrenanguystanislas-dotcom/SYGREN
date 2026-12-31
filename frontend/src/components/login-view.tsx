"use client";

import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { GraduationCap, Loader2, Lock, User as UserIcon, KeyRound, UserPlus, TimerReset, DoorOpen } from "lucide-react";
import { toast } from "sonner";

import { useAuthStore } from "@/lib/auth-store";
import { authApi } from "@/lib/api";
import { clearLastSession, readLastSession } from "@/lib/last-session";
import { RegisterAccessDialog } from "@/components/register-access-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from "@/components/ui/dialog";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";

const loginSchema = z.object({
  identifier: z
    .string()
    .min(1, "Identifiant requis"),
  password: z.string().min(1, "Mot de passe requis"),
});

type LoginValues = z.infer<typeof loginSchema>;

export function LoginView() {
  const login = useAuthStore((s) => s.login);
  // Déconnexion automatique (20 min d'inactivité) : bannière « Session
  // expirée » + bouton « Se reconnecter » (demande utilisateur).
  const sessionExpired = useAuthStore((s) => s.sessionExpired);
  const examBlancLogin = useAuthStore((s) => s.examBlancLogin);
  const [submitting, setSubmitting] = useState(false);
  // Demande utilisateur : « en plus du bouton se reconnecter ajouter un bouton
  // QUITTER ». quitting = vrai quand l'écran d'adieu est affiché (la fermeture
  // d'onglet demandée a été refusée par le navigateur — onglet ouvert
  // manuellement : window.close() ne fonctionne que sur les fenêtres ouvertes
  // par script).
  const [quitting, setQuitting] = useState(false);
  // Task 26 — ajout de l'onglet « Parent » : code ET mot de passe = numéro
  // de téléphone. Tout le reste est grisé pour le parent sauf le Portail
  // Parent (dashboard-shell + page.tsx).
  // Examens blancs par CENTRE — pilule « Examens blancs » insérée ENTRE
  // Admin et Directeur : connexion par CODE d'accès seul (0011 = écran de
  // gestion « Centres d'examens » ; code généré = président de centre).
  const [loginRole, setLoginRole] = useState<
    "admin" | "exam" | "director" | "teacher" | "parent" | "conseiller"
  >("director");

  // Config adaptative selon le rôle sélectionné.
  // Task 25/26 — Directeur ET Enseignant se connectent avec le CODE ÉCOLE
  // dédié à leur école (créé eux-mêmes via « Créer vos accès ») ; le mot
  // de passe standard est le numéro de téléphone (modifiable à tout
  // moment). Le PARENT saisit son numéro de téléphone comme code ET mot
  // de passe.
  const roleConfig = {
    admin: { label: "Email", placeholder: "admin@sygren.ci" },
    // Examens blancs — le CODE est l'identité : 0011 (administration) ou
    // le code généré communiqué au président de son centre.
    exam: { label: "Code d'accès", placeholder: "ex : 0011" },
    // Format réel des codes écoles (base officielle) : lettre E + chiffres
    director: { label: "Code école", placeholder: "ex: E001103" },
    teacher: { label: "Code école", placeholder: "ex: E001103" },
    parent: { label: "Code (numéro de téléphone)", placeholder: "ex: 0701020304" },
    // v5 (session 26) — le conseiller se connecte avec son téléphone OU
    // son email (compte créé par l'administration, non rattaché à une école).
    conseiller: { label: "Téléphone ou email", placeholder: "ex: 0701020304" },
  }[loginRole];

  // Task 25/26 — (ancien indice « Mot de passe standard : votre numéro de
  // téléphone… » SUPPRIMÉ — demande utilisateur : plus aucun texte
  // d'aide/demo sur l'écran de connexion).

  // Task 26 — auto-inscription (fin de la phase pilote) : les directeurs
  // et enseignants créent leurs accès depuis cette interface.
  const isRegisterableRole = loginRole === "director" || loginRole === "teacher";
  const [registerOpen, setRegisterOpen] = useState(false);

  const roles = [
    { v: "admin" as const, l: "Admin" },
    { v: "exam" as const, l: "Examens blancs" },
    { v: "director" as const, l: "Directeur" },
    { v: "teacher" as const, l: "Adjoint(e) au directeur" },
    { v: "parent" as const, l: "Parent" },
    { v: "conseiller" as const, l: "Conseiller" },
  ];

  // === Reset password modal ===
  const [resetOpen, setResetOpen] = useState(false);
  const [resetRole, setResetRole] = useState<"admin" | "inspector" | "director" | "teacher" | "parent" | "conseiller">("director");
  const [resetId, setResetId] = useState("");
  const [resetLoading, setResetLoading] = useState(false);
  const [resetDone, setResetDone] = useState(false);

  async function handleReset() {
    if (!resetId.trim()) return;
    setResetLoading(true);
    try {
      await authApi.resetRequest({ identifier: resetId.trim(), role_hint: resetRole });
      setResetDone(true);
      toast.success("Demande envoyée", { description: "L'administrateur va traiter votre demande." });
    } catch (e) {
      toast.error("Erreur", { description: e instanceof Error ? e.message : "Erreur inconnue" });
    } finally {
      setResetLoading(false);
    }
  }

  const form = useForm<LoginValues>({
    resolver: zodResolver(loginSchema),
    defaultValues: { identifier: "", password: "" },
  });

  // Session expirée (20 min d'inactivité) : DEMANDE UTILISATEUR — « pour se
  // reconnecter de nouveau on doit saisir le mot de passe » : l'identifiant
  // de la dernière session (mémorisé à chaque connexion réussie) est
  // PRÉ-REMPLI et le curseur est posé dans le champ MOT DE PASSE — la
  // reconnexion ne demande plus que le mot de passe (validé côté serveur
  // par l'API de connexion, aucun contournement). Sans mémoire (première
  // visite, ou mémoire effacée par « Quitter ») : comportement inchangé,
  // focus sur l'identifiant. L'identifiant reste MODIFIABLE (un autre
  // utilisateur peut se connecter à la place).
  useEffect(() => {
    if (!sessionExpired) return;
    const last = readLastSession();
    if (last) {
      if (!form.getValues("identifier")) {
        form.setValue("identifier", last.identifier);
      }
      setLoginRole(last.tab);
      form.setFocus("password");
    } else {
      form.setFocus("identifier");
    }
  }, [sessionExpired, form]);

  // Bouton « Quitter » (après déconnexion automatique) : tente de fermer
  // l'onglet ; si le navigateur l'interdit, affiche l'écran d'adieu — la
  // session est déjà purgée, rien de sensible ne reste à l'écran.
  function handleQuit() {
    // Quitter = fin définitive sur ce poste : la mémoire de reconnexion
    // (identifiant pré-rempli) est effacée — l'utilisateur suivant repart
    // d'un écran de connexion totalement vierge.
    clearLastSession();
    try {
      window.close();
    } catch {
      // Fermeture refusée → l'écran d'adieu s'affichera.
    }
    window.setTimeout(() => {
      if (!window.closed) {
        setQuitting(true);
      }
    }, 300);
  }

  async function onSubmit(values: LoginValues) {
    setSubmitting(true);
    try {
      const user = await login(values.identifier, values.password);
      toast.success(`Bienvenue, ${user.full_name} !`, {
        description: `Connecté en tant que ${
          user.role === "admin"
            ? "Super-Administrateur"
            : user.role === "director"
              ? "Directeur"
              : user.role === "inspector"
                ? "Admin IEP"
                : user.role === "parent"
                  ? "Parent"
                  : user.role === "conseiller"
                    ? "Conseiller"
                    : "Adjoint(e) au directeur"
        }`,
      });
    } catch (e) {
      toast.error("Échec de connexion", {
        description: e instanceof Error ? e.message : "Erreur inconnue",
      });
    } finally {
      setSubmitting(false);
    }
  }

  // === Examens blancs — connexion par CODE ===
  const [examCode, setExamCode] = useState("");
  async function onExamSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!examCode.trim()) return;
    setSubmitting(true);
    try {
      const user = await examBlancLogin(examCode.trim());
      toast.success(`Bienvenue, ${user.full_name} !`, {
        description:
          user.role === "exam_admin"
            ? "Espace « Examens blancs » — gestion des centres d'examens"
            : "Espace « Examens blancs » — saisie des notes de votre centre",
      });
    } catch (e) {
      toast.error("Connexion refusée", {
        description: e instanceof Error ? e.message : "Erreur inconnue",
      });
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="relative min-h-screen flex items-center justify-center bg-gradient-to-br from-white via-orange-50/40 to-green-50/30 p-4">
      {/* Bande tricolore fixe en haut de page — PLEINE LARGEUR : l'écran de
          connexion n'a pas de barre latérale verte, la bande peut couvrir
          tout le viewport (elle n'est plus posée globalement par layout.tsx
          — cf. demande utilisateur : sur les modules elle doit s'aligner
          sur le bord de la zone verte, pas la recouvrir). */}
      <div className="fixed inset-x-0 top-0 z-[60] h-1.5 ci-flag-stripe" aria-hidden="true" />

      {/* Motif décoratif subtil */}
      <div
        className="absolute inset-0 opacity-[0.04] pointer-events-none"
        style={{
          backgroundImage:
            "radial-gradient(#f77f00 1px, transparent 1px)",
          backgroundSize: "24px 24px",
        }}
      />

      {/* ARMOIRIES DE LA CÔTE D'IVOIRE en filigrane (demande utilisateur) :
          posée au-dessus du dégradé de fond, DERRIÈRE la carte de connexion
          (non interactive, très faible opacité — l'armoirie reste lisible
          sans gêner la saisie). À l'impression : masqué (les documents ont
          leur propre filigrane). */}
      <div
        className="absolute inset-0 flex items-center justify-center overflow-hidden pointer-events-none select-none"
        aria-hidden="true"
      >
        <img
          src="/ci-coat-of-arms.png"
          alt=""
          draggable={false}
          className="w-[min(62vmin,540px)] max-w-[80vw] opacity-[0.07] saturate-[0.9]"
        />
      </div>

      <div className="relative w-full max-w-md animate-in-up">
        {/* En-tête de marque */}
        <div className="text-center mb-6">
          <div className="inline-flex items-center justify-center w-16 h-16 rounded-2xl bg-primary text-primary-foreground shadow-lg shadow-primary/30 mb-3">
            <GraduationCap className="w-9 h-9" />
          </div>
          <h1 className="text-3xl font-bold tracking-tight text-foreground">
            SYGREN
          </h1>
          <p className="text-sm text-muted-foreground mt-1">
            Système de Gestion de Relevé Électronique de Note
          </p>
          {/* Filet tricolore — rappel du drapeau sous le nom du système */}
          <div className="mx-auto mt-2.5 h-1 w-24 rounded-full ci-flag-stripe" aria-hidden="true" />
        </div>

        {/* === LE PETIT CADRE DE CONNEXION — DRAPEAU IVOIRIEN EN PLEINE LUMIÈRE ===
            Demande utilisateur : utiliser la carte de connexion pour mieux
            faire ressortir le drapeau ivoirien. La carte porte donc :
              1. un LISÉRÉ TRICOLORE intégral (orange · blanc · vert, ordre
                 officiel du drapeau — l'orange côté mât, à gauche) ;
              2. un RUBAN TRICOLORE épaissi en tête et en pied de carte ;
              3. un MINI DRAPEAU ivoirien (mât + tissu tricolore) ;
              4. l'ARMOIRIE DE LA RÉPUBLIQUE en filigrane derrière le
                 formulaire (opacité 5 %, non interactive). */}
        <div className="relative rounded-2xl p-1 shadow-xl shadow-black/15 ring-1 ring-black/10 ci-flag-stripe">
          {/* NB : carte OPAQUE (bg-card, pas .glass) — sinon le fond
              tricolore du cadre transparaît à travers la carte et teinte
              tout le formulaire. Seul le liseré de 4px reste tricolore. */}
          <Card className="relative overflow-hidden rounded-xl border-0 shadow-none gap-0 py-0">
            {/* Armoiries de la République EN FILIGRANE DANS LA CARTE */}
            <div
              className="absolute inset-0 flex items-center justify-center overflow-hidden pointer-events-none select-none"
              aria-hidden="true"
            >
              <img
                src="/ci-coat-of-arms.png"
                alt=""
                draggable={false}
                className="w-[68%] max-w-[320px] opacity-[0.05]"
              />
            </div>

            {/* Ruban tricolore — tête de la carte */}
            <div className="relative h-2.5 ci-flag-stripe" aria-hidden="true" />

            <CardHeader className="relative justify-items-center gap-1 pt-4 pb-1 text-center">
              {/* Mini drapeau ivoirien — mât + tissu tricolore (orange côté
                  mât) — FLOTTANT (demande utilisateur) : l'ensemble lévite
                  doucement et le tissu ondule autour du mât comme sous une
                  brise légère (cf. .ci-flag-float / .ci-flag-float-fabric). */}
              <div className="relative w-fit mb-1 ci-flag-float" aria-hidden="true">
                <div className="absolute left-[-3px] top-[-3px] bottom-[-3px] w-[3px] rounded-full bg-gradient-to-b from-stone-300 via-stone-400 to-stone-500 shadow-sm" />
                <div className="ci-flag-stripe ci-flag-float-fabric h-8 w-[72px] rounded-[2px] shadow-md ring-1 ring-black/15" />
              </div>
              <CardTitle className="text-xl">Connexion</CardTitle>
              <CardDescription className="text-xs">
                Espace officiel — République de Côte d&apos;Ivoire
              </CardDescription>
            </CardHeader>

            <CardContent className="relative pb-5">
            {/* Bouton « QUITTER » (demande utilisateur) : après une déconnexion
                automatique, l'utilisateur choisit — se reconnecter OU quitter.
                Si le navigateur refuse la fermeture de l'onglet, un écran d'adieu
                s'affiche à la place (aucune donnée sensible reste visible). */}
            {quitting ? (
              <div className="py-6 text-center space-y-4" role="status">
                <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
                  <DoorOpen className="w-6 h-6" />
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-semibold">Merci d&apos;avoir utilisé SYGREN</p>
                  <p className="text-xs text-muted-foreground">
                    Vous pouvez fermer cet onglet pour quitter la plateforme.
                  </p>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setQuitting(false)}
                >
                  Revenir à la connexion
                </Button>
              </div>
            ) : (
            <>
            {/* Déconnexion automatique (20 min d'inactivité) — bannière « Session
                expirée » : explique POURQUOI l'utilisateur est revenu à l'écran de
                connexion et l'invite à se reconnecter (demande utilisateur). */}
            {sessionExpired && (
              <div
                className="relative mb-4 flex items-start gap-2.5 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2.5 text-amber-900"
                role="alert"
              >
                <TimerReset className="w-4 h-4 mt-0.5 shrink-0" />
                <div className="text-xs leading-relaxed">
                  <p className="font-semibold">Session expirée</p>
                  <p>
                    Votre session a été fermée après 20 minutes d&apos;inactivité.
                    Saisissez votre mot de passe pour vous reconnecter.
                  </p>
                </div>
              </div>
            )}
            {/* Sélecteur de fonction (pills animées — 4 onglets depuis la Task 26) */}
            <div className="relative flex p-1 bg-muted rounded-full mb-5">
              {/* Fond coulissant animé — position calculée par index (générique) */}
              <div
                className="absolute top-1 bottom-1 rounded-full bg-primary transition-all duration-300 ease-out"
                style={(() => {
                  const idx = roles.findIndex((r) => r.v === loginRole);
                  const seg = 100 / roles.length; // 25 % par onglet
                  return {
                    left:
                      idx === 0
                        ? "4px"
                        : `calc(${idx * seg}% + 2px)`,
                    right:
                      idx === roles.length - 1
                        ? "4px"
                        : `calc(${(roles.length - 1 - idx) * seg}% + 2px)`,
                  };
                })()}
              />
              {roles.map(({ v, l }) => (
                <button
                  key={v}
                  type="button"
                  onClick={() => setLoginRole(v)}
                  className={`relative z-10 flex-1 py-1.5 text-xs font-medium rounded-full transition-colors duration-200 ${
                    loginRole === v ? "text-primary-foreground" : "text-muted-foreground hover:text-foreground"
                  }`}
                >
                  {l}
                </button>
              ))}
            </div>

            <Form {...form}>
              {/* === Examens blancs — UN SEUL champ : le CODE d'accès ===
                  Pilule « Examens blancs » (entre Admin et Directeur) :
                  0011 → écran de gestion « Centres d'examens » (génération
                  des codes) ; code généré → président de son centre. Pas de
                  mot de passe : le code EST l'identité (contrôle serveur,
                  code inutilisable dès la fin de la session). */}
              {loginRole === "exam" ? (
                <form
                  onSubmit={onExamSubmit}
                  className="space-y-4"
                  noValidate
                >
                  <div>
                    <label className="text-sm font-medium">Code d&apos;accès</label>
                    <div className="relative mt-1.5">
                      <KeyRound className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                      <Input
                        type="text"
                        inputMode="numeric"
                        autoComplete="off"
                        value={examCode}
                        onChange={(e) => setExamCode(e.target.value)}
                        placeholder="ex : 0011"
                        className="pl-9 tracking-[0.3em] font-mono"
                        disabled={submitting}
                      />
                    </div>
                    <p className="text-[11px] text-muted-foreground mt-1.5">
                      Président de centre : saisissez le code communiqué par
                      l&apos;administration — il n&apos;est valable que tant que la
                      session d&apos;examen blanc est ouverte.
                    </p>
                  </div>
                  <Button
                    type="submit"
                    className="w-full h-11 text-base shadow-md shadow-primary/20"
                    disabled={submitting || !examCode.trim()}
                  >
                    {submitting ? (
                      <>
                        <Loader2 className="w-4 h-4 mr-2 animate-spin" />
                        Connexion en cours…
                      </>
                    ) : (
                      "Accéder aux examens blancs"
                    )}
                  </Button>
                </form>
              ) : (
              <form
                onSubmit={form.handleSubmit(onSubmit)}
                className="space-y-4"
                noValidate
              >
                <FormField
                  control={form.control}
                  name="identifier"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{roleConfig.label}</FormLabel>
                      <FormControl>
                        <div className="relative">
                          <UserIcon className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                          <Input
                            {...field}
                            type="text"
                            autoComplete="username"
                            placeholder={roleConfig.placeholder}
                            className="pl-9"
                            disabled={submitting}
                          />
                        </div>
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="password"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Mot de passe</FormLabel>
                      <FormControl>
                        <div className="relative">
                          <Lock className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                          <Input
                            {...field}
                            type="password"
                            autoComplete="current-password"
                            placeholder={
                              loginRole === "director" || loginRole === "teacher" || loginRole === "parent"
                                ? "Votre numéro de téléphone"
                                : "••••••••"
                            }
                            className="pl-9"
                            disabled={submitting}
                          />
                        </div>
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <Button
                  type="submit"
                  className="w-full h-11 text-base shadow-md shadow-primary/20"
                  disabled={submitting}
                >
                  {submitting ? (
                    <>
                      <Loader2 className="w-4 h-4 mr-2 animate-spin" />
                      Connexion en cours…
                    </>
                  ) : sessionExpired ? (
                    // Déconnexion automatique → libellé « Se reconnecter » (demande utilisateur)
                    "Se reconnecter"
                  ) : (
                    "Se connecter"
                  )}
                </Button>

                {/* Demande utilisateur : « en plus du bouton se reconnecter ajouter
                    un bouton quitter » — présent UNIQUEMENT après une déconnexion
                    automatique (sessionExpired), pas sur l'écran de connexion normal. */}
                {sessionExpired && (
                  <Button
                    type="button"
                    variant="outline"
                    className="w-full h-10"
                    onClick={handleQuit}
                    disabled={submitting}
                  >
                    <DoorOpen className="w-4 h-4 mr-2" />
                    Quitter
                  </Button>
                )}
              </form>
              )}
            </Form>

            {/* Task 26 — auto-inscription (directeur / enseignant uniquement) */}
            {isRegisterableRole && (
              <div className="text-center mt-3">
                <button
                  type="button"
                  onClick={() => setRegisterOpen(true)}
                  className="text-xs font-medium text-primary hover:underline inline-flex items-center gap-1.5"
                >
                  <UserPlus className="w-3.5 h-3.5" />
                  Pas encore d&apos;accès ? Créer vos accès
                </button>
              </div>
            )}

            {/* Mot de passe oublié */}
            <div className="text-center mt-3">
              <button
                type="button"
                onClick={() => { setResetOpen(true); setResetDone(false); setResetId(""); }}
                className="text-xs text-muted-foreground hover:text-foreground inline-flex items-center gap-1"
              >
                <KeyRound className="w-3 h-3" />
                Mot de passe oublié ?
              </button>
            </div>

            </>
            )}

            {/* === Task 26 — Modal auto-inscription === */}
            <RegisterAccessDialog
              open={registerOpen}
              onOpenChange={setRegisterOpen}
              role={loginRole === "teacher" ? "teacher" : "director"}
              onRegistered={(schoolCode, phone) => {
                // Pré-remplit la connexion : identifiant = code école,
                // mot de passe = numéro de téléphone (standard).
                form.setValue("identifier", schoolCode);
                form.setValue("password", phone);
              }}
            />

            {/* === Modal reset password === */}
            <Dialog open={resetOpen} onOpenChange={setResetOpen}>
              <DialogContent className="max-w-md">
                <DialogHeader>
                  <DialogTitle className="flex items-center gap-2">
                    <KeyRound className="w-5 h-5" />
                    Réinitialiser le mot de passe
                  </DialogTitle>
                  <DialogDescription>
                    Sélectionnez votre fonction + saisissez votre identifiant.
                    L'administrateur recevra votre demande.
                  </DialogDescription>
                </DialogHeader>
                {resetDone ? (
                  <div className="py-6 text-center space-y-3">
                    <p className="text-sm font-medium text-emerald-600">Demande envoyée</p>
                    <p className="text-xs text-muted-foreground">
                      L'administrateur va traiter votre demande et vous communiquer
                      votre nouveau mot de passe ou un lien de réinitialisation.
                    </p>
                    <Button onClick={() => setResetOpen(false)} size="sm">Fermer</Button>
                  </div>
                ) : (
                  <div className="space-y-4">
                    <div>
                      <label className="text-xs font-medium mb-1.5 block">Votre fonction</label>
                      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                        {([
                          { v: "admin" as const, l: "Admin" },
                          { v: "director" as const, l: "Directeur" },
                          { v: "teacher" as const, l: "Adjoint(e) au directeur" },
                          { v: "parent" as const, l: "Parent" },
                          { v: "conseiller" as const, l: "Conseiller" },
                        ]).map(({ v, l }) => (
                          <button key={v} type="button" onClick={() => setResetRole(v)}
                            className={`px-2 py-2 rounded text-xs border ${resetRole === v ? "bg-primary text-primary-foreground border-primary" : "border-border hover:bg-muted"}`}>
                            {l}
                          </button>
                        ))}
                      </div>
                    </div>
                    <div>
                      <label className="text-xs font-medium mb-1.5 block">
                        {resetRole === "admin" || resetRole === "inspector" ? "Email" : resetRole === "director" ? "Code école" : resetRole === "parent" || resetRole === "conseiller" ? "Téléphone ou email" : "Téléphone"}
                      </label>
                      <Input value={resetId} onChange={(e) => setResetId(e.target.value)}
                        placeholder={resetRole === "director" ? "ex: E001103" : resetRole === "teacher" ? "ex: 0700000000" : "ex: email@sygren.ci"}
                        disabled={resetLoading} />
                    </div>
                    <Button onClick={handleReset} disabled={resetLoading || !resetId.trim()} className="w-full">
                      {resetLoading ? <Loader2 className="w-4 h-4 animate-spin mr-1.5" /> : <KeyRound className="w-4 h-4 mr-1.5" />}
                      Envoyer la demande
                    </Button>
                  </div>
                )}
              </DialogContent>
            </Dialog>

            </CardContent>

            {/* Ruban tricolore — pied de la carte */}
            <div className="relative h-2.5 ci-flag-stripe" aria-hidden="true" />
          </Card>
        </div>

        <p className="text-center text-xs text-muted-foreground mt-4">
          © {new Date().getFullYear()} SYGREN — Direction de l'Enseignement
          Primaire, Côte d'Ivoire
        </p>
      </div>
    </div>
  );
}

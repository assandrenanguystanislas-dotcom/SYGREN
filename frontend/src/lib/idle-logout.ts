"use client";

// Déconnexion automatique après 20 minutes d'inactivité (demande utilisateur).
//
// Fonctionnement :
// 1. Chaque interaction (souris, clavier, tactile, scroll) rafraîchit l'horloge
//    d'activité partagée (cf. src/lib/activity.ts) et ré-arme les minuteurs.
// 2. À 19 minutes sans activité : toast d'alerte « Déconnexion automatique
//    dans 1 minute » avec bouton « Rester connecté » (une interaction
//    quelconque fait aussi disparaître l'alerte).
// 3. À 20 minutes sans activité : la session est purgée avec le marqueur
//    « session expirée » → l'écran de connexion affiche la bannière
//    « Session expirée » et le bouton « Se reconnecter ».
//
// Robustesse :
// - MULTI-ONGLETS : l'horloge est partagée via localStorage — une activité
//   dans un onglet maintient les autres connectés. Avant de déconnecter, le
//   minuteur REVÉRIFIE l'horloge partagée (un autre onglet a pu être actif
//   pendant notre compte à rebours local).
// - VEILLE / ONGLET EN ARRIÈRE-PLAN : les minuteurs sont gelés par le
//   navigateur ; un filet de sécurité (intervalle 15 s) et un contrôle au
//   retour de visibilité ferment la session au réveil si l'absence dépasse
//   20 minutes (ex. PC mis en veille, retour le lendemain → « session
//   expirée » au lieu d'une session fantôme).
// - SYNCHRONISATION INTER-ONGLETS : si la session est fermée dans un onglet
//   (expiration ou bouton Déconnexion), l'événement `storage` aligne les
//   autres onglets immédiatement.
// - Le hook ne fait RIEN tant qu'il n'y a pas de token (écran de connexion) :
//   la règle ne s'applique qu'aux sessions réellement ouvertes.

import { useEffect } from "react";
import { toast } from "sonner";
import { useAuthStore } from "./auth-store";
import {
  ACTIVITY_EVENT,
  IDLE_TIMEOUT_MS,
  WARN_BEFORE_MS,
  isIdleExpired,
  markNowActive,
  readLastActivity,
  touchActivity,
  writeLastActivity,
} from "./activity";

/** Événements d'activité utilisateur écoutés (pointermove couvre la souris ET le stylet). */
const ACTIVITY_EVENTS = [
  "pointerdown",
  "pointermove",
  "keydown",
  "wheel",
  "touchstart",
  "scroll",
] as const;

/** Ré-armement des minuteurs : ≤ 1 fois par seconde (les milliers d'événements pointermove ne re-arment pas le timer à chaque pixel). */
const RESET_THROTTLE_MS = 1000;

/** Écriture de l'horloge partagée : ≤ 1 fois / 10 s (granularité suffisante pour une échéance de 20 min). */
const WRITE_THROTTLE_MS = 10 * 1000;

/** Filet de sécurité (veille, autre onglet) : vérification toutes les 15 s. */
const SAFETY_INTERVAL_MS = 15 * 1000;

/** Tolérance de la revérification multi-onglets au déclenchement du minuteur. */
const FIRE_TOLERANCE_MS = 1000;

/**
 * Branche la déconnexion automatique sur la session courante.
 * À appeler UNE FOIS au sommet de l'application (AppContent) — le hook
 * s'active tout seul quand un token est présent et se nettoie quand il disparaît.
 */
export function useIdleLogout(): void {
  const token = useAuthStore((s) => s.token);
  const logoutExpired = useAuthStore((s) => s.logoutExpired);
  const logout = useAuthStore((s) => s.logout);

  useEffect(() => {
    if (!token) return;

    let disposed = false;
    let idleTimer: ReturnType<typeof setTimeout> | null = null;
    let warnTimer: ReturnType<typeof setTimeout> | null = null;
    let safetyInterval: ReturnType<typeof setInterval> | null = null;
    let lastReset = 0;
    let lastWrite = 0;
    let warnToastId: string | number | null = null;

    const dismissWarnToast = () => {
      if (warnToastId !== null) {
        toast.dismiss(warnToastId);
        warnToastId = null;
      }
    };

    const removeListeners = () => {
      window.removeEventListener(ACTIVITY_EVENT, onActivity);
      for (const evt of ACTIVITY_EVENTS) {
        window.removeEventListener(evt, onActivity);
      }
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("storage", onStorage);
      if (safetyInterval) {
        clearInterval(safetyInterval);
        safetyInterval = null;
      }
    };

    const clearTimers = () => {
      if (idleTimer) {
        clearTimeout(idleTimer);
        idleTimer = null;
      }
      if (warnTimer) {
        clearTimeout(warnTimer);
        warnTimer = null;
      }
    };

    const cleanup = () => {
      clearTimers();
      removeListeners();
    };

    /** Ferme la session avec le marqueur « session expirée » (bannière « Se reconnecter »). */
    const expire = () => {
      if (disposed) return;
      disposed = true;
      cleanup();
      dismissWarnToast();
      logoutExpired();
    };

    const armTimers = () => {
      clearTimers();
      idleTimer = setTimeout(onIdleFire, IDLE_TIMEOUT_MS);
      warnTimer = setTimeout(onWarnFire, Math.max(IDLE_TIMEOUT_MS - WARN_BEFORE_MS, 0));
    };

    /** 19 min sans activité : alerte avec bouton « Rester connecté ». */
    const onWarnFire = () => {
      if (disposed) return;
      warnToastId = toast.warning("Déconnexion automatique dans 1 minute", {
        description:
          "Aucune activité détectée depuis 19 minutes. Bougez la souris ou cliquez sur « Rester connecté » pour poursuivre votre session.",
        duration: 65_000,
        action: { label: "Rester connecté", onClick: () => touchActivity() },
      });
    };

    /** 20 min sans activité : fermeture — avec revérification de l'horloge PARTAGÉE (un autre onglet a pu être actif). */
    const onIdleFire = () => {
      if (disposed) return;
      if (Date.now() - readLastActivity() >= IDLE_TIMEOUT_MS - FIRE_TOLERANCE_MS) {
        expire();
      } else {
        // Activité récente dans un autre onglet → on re-arme notre minuteur.
        armTimers();
      }
    };

    const onActivity = () => {
      if (disposed) return;
      const now = Date.now();
      dismissWarnToast();
      if (now - lastWrite >= WRITE_THROTTLE_MS) {
        lastWrite = now;
        writeLastActivity(now);
      }
      if (now - lastReset >= RESET_THROTTLE_MS) {
        lastReset = now;
        armTimers();
      }
    };

    /** Filet de sécurité : veille, onglet gelé, horloge partagée vieillie. */
    const safetyCheck = () => {
      if (disposed) return;
      if (isIdleExpired()) expire();
    };

    const onVisibility = () => {
      if (disposed) return;
      if (document.visibilityState === "visible") safetyCheck();
    };

    /** Déconnexion/expiration effectuée dans un AUTRE onglet → aligne celui-ci. */
    const onStorage = (e: StorageEvent) => {
      if (disposed) return;
      if (e.key !== "sygren-auth") return;
      try {
        const next = e.newValue ? JSON.parse(e.newValue) : null;
        if (!next?.state?.token) {
          disposed = true;
          cleanup();
          dismissWarnToast();
          logout();
        }
      } catch {
        // Valeur persistée illisible → ignorée (le prochain check la traitera).
      }
    };

    // — Boot — Session existante au chargement de la page :
    // si l'utilisateur revient après PLUS de 20 minutes d'absence (onglet
    // fermé, PC en veille), la session est fermée d'emblée avec la bannière
    // « Session expirée » au lieu de ré-ouvrir une session fantôme.
    if (isIdleExpired()) {
      expire();
      return;
    }

    // Session fraîche : horloge initialisée, minuteurs armés, écouteurs posés.
    markNowActive();
    armTimers();
    window.addEventListener(ACTIVITY_EVENT, onActivity);
    for (const evt of ACTIVITY_EVENTS) {
      window.addEventListener(evt, onActivity);
    }
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("storage", onStorage);
    safetyInterval = setInterval(safetyCheck, SAFETY_INTERVAL_MS);

    return cleanup;
  }, [token, logoutExpired, logout]);
}

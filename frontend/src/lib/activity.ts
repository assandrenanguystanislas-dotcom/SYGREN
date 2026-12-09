// Horloge d'activité partagée — socle de la déconnexion automatique après
// 20 minutes d'inactivité (demande utilisateur).
//
// Principe : chaque interaction de l'utilisateur (souris, clavier, tactile,
// scroll) rafraîchit un timestamp stocké dans localStorage
// ("sygren-last-activity"). Ce timestamp est PARTAGÉ entre tous les onglets
// du navigateur : une interaction dans n'importe quel onglet maintient la
// session ouverte partout. L'écriture est throttlée côté appelant (≤ 1 fois
// / 10 s) pour éviter des milliers d'écritures par seconde lors des
// mouvements de souris.
//
// Ce module n'a AUCUNE dépendance (ni React ni store) : il est importé à la
// fois par le store d'authentification (reset au login) et par le hook
// useIdleLogout — sans cycle d'import.

/** Délai d'inactivité avant déconnexion automatique : 20 minutes (demande utilisateur). */
export const IDLE_TIMEOUT_MS = 20 * 60 * 1000;

/** Alerte utilisateur avant la déconnexion : 1 minute avant l'échéance. */
export const WARN_BEFORE_MS = 60 * 1000;

const LAST_ACTIVITY_KEY = "sygren-last-activity";

/** Nom de l'événement DOM dispatché pour signaler une activité simulée (bouton « Rester connecté »). */
export const ACTIVITY_EVENT = "sygren-activity";

/** Lit le timestamp de dernière activité (0 si absent/illisible). */
export function readLastActivity(): number {
  try {
    const raw = window.localStorage.getItem(LAST_ACTIVITY_KEY);
    const n = raw ? Number.parseInt(raw, 10) : NaN;
    return Number.isFinite(n) ? n : 0;
  } catch {
    return 0;
  }
}

/** Écrit le timestamp de dernière activité. */
export function writeLastActivity(now: number): void {
  try {
    window.localStorage.setItem(LAST_ACTIVITY_KEY, String(now));
  } catch {
    // localStorage indisponible (navigation privée stricte) : la règle des
    // 20 min reste appliquée en mémoire via les minuteurs du hook.
  }
}

/** Marque « actif maintenant » (appelé au login et à chaque interaction). */
export function markNowActive(): void {
  writeLastActivity(Date.now());
}

/** Simule une activité utilisateur (bouton « Rester connecté » du toast) : rafraîchit l'horloge partagée ET prévient tous les onglets. */
export function touchActivity(): void {
  markNowActive();
  try {
    window.dispatchEvent(new Event(ACTIVITY_EVENT));
  } catch {
    // Environnement sans Event constructor (très vieux navigateurs) : l'horloge
    // locale est déjà à jour, les autres onglets rattraperont au prochain check.
  }
}

/** Vrai si la session est inactive depuis AU MOINS IDLE_TIMEOUT_MS. Renvoie false si aucun timestamp connu (première visite). */
export function isIdleExpired(now = Date.now()): boolean {
  const last = readLastActivity();
  if (last <= 0) return false;
  return now - last >= IDLE_TIMEOUT_MS;
}

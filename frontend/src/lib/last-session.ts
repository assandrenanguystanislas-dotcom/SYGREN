"use client";

// Mémoire de la DERNIÈRE session ouverte (reconnexion après inactivité).
//
// Demande utilisateur : « après les 20 minutes d'inactivité, pour se
// reconnecter de nouveau, on doit saisir le mot de passe » — après une
// déconnexion automatique, l'écran « Session expirée » pré-remplit
// l'identifiant (code école, email, téléphone…) de la dernière session :
// la reconnexion ne demande PLUS QUE LA SAISIE DU MOT DE PASSE, validée
// côté serveur par l'API de connexion habituelle (aucun contournement).
//
// SÉCURITÉ :
// - le mot de passe n'est JAMAIS mémorisé — uniquement l'identifiant et
//   l'onglet de fonction correspondant ;
// - la mémoire est ÉCRASÉE à chaque connexion réussie (elle correspond
//   toujours au dernier utilisateur réellement connecté) ;
// - le bouton « Quitter » l'EFFACE (poste partagé : rien ne reste pour
//   l'utilisateur suivant) ;
// - l'écran de connexion NORMAL reste vierge : le pré-remplissage ne
//   s'applique qu'à la reconnexion après expiration (sessionExpired).

export type LoginTab = "admin" | "director" | "teacher" | "parent" | "conseiller";

interface LastSession {
  identifier: string;
  tab: LoginTab;
}

const KEY = "sygren-derniere-session";

/** Rôle du profil connecté → onglet de l'écran de connexion (inspector se connecte comme admin : email). */
export function roleToLoginTab(role: string): LoginTab | null {
  switch (role) {
    case "admin":
    case "inspector":
      return "admin";
    case "director":
      return "director";
    case "teacher":
      return "teacher";
    case "parent":
      return "parent";
    case "conseiller":
      return "conseiller";
    default:
      return null;
  }
}

/** Dernière session mémorisée (ou null — première visite, mémoire effacée, valeur illisible). */
export function readLastSession(): LastSession | null {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<LastSession>;
    if (typeof parsed.identifier !== "string" || parsed.identifier.trim() === "") return null;
    return { identifier: parsed.identifier, tab: parsed.tab ?? "director" };
  } catch {
    // Valeur corrompue ou localStorage indisponible → reconnexion manuelle complète.
    return null;
  }
}

/** Mémorise la session ouverte (appelé après CHAQUE connexion réussie). */
export function writeLastSession(identifier: string, tab: LoginTab | null): void {
  try {
    const value: LastSession = { identifier: identifier.trim(), tab: tab ?? "director" };
    window.localStorage.setItem(KEY, JSON.stringify(value));
  } catch {
    // localStorage indisponible (navigation privée) → prochaine reconnexion manuelle.
  }
}

/** Efface la mémoire (bouton « Quitter » — rien ne reste affiché sur le poste). */
export function clearLastSession(): void {
  try {
    window.localStorage.removeItem(KEY);
  } catch {
    // ignoré
  }
}

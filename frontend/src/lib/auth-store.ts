"use client";

// Store d'authentification SYGREN (Zustand + persist).
//
// Gère :
// - le token JWT et le profil utilisateur
// - la persistance dans localStorage (survit au rafraîchissement)
// - l'hydratation au démarrage de l'app
// - la liste des modules accessibles (Architecture D — nav dynamique)
//
// Le token est lu par le client API (src/lib/api.ts) via la clé localStorage
// "sygren-auth" (format zustand-persist : { state: { token, user }, version }).

import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { User } from "./types";
import { authApi } from "./api";
import { markNowActive } from "./activity";
import { roleToLoginTab, writeLastSession } from "./last-session";

interface AuthState {
  token: string | null;
  user: User | null;
  loading: boolean;
  hydrated: boolean;
  mustChangePassword: boolean;
  // Architecture D — Liste des modules accessibles au user (pour nav dynamique)
  modules: string[];
  // Déconnexion automatique (20 min d'inactivité) : vrai quand la session a
  // été fermée PAR LE SYSTÈME — l'écran de connexion affiche alors la bannière
  // « Session expirée » et le bouton « Se reconnecter ». Transient (non
  // persisté) : une déconnexion MANUELLE ne déclenche jamais cette bannière.
  sessionExpired: boolean;

  /** Tente une connexion et stocke le token. */
  login: (identifier: string, password: string) => Promise<User>;
  /** Examens blancs — connexion par CODE (0011 maître / code président
   *  généré). Identités SANS compte users : le token est seul porteur, la
   *  nav est vide (écran dédié « Examens blancs »). */
  examBlancLogin: (code: string) => Promise<User>;
  /** Déconnexion : purge le token et le profil. */
  logout: () => void;
  /** Déconnexion AUTOMATIQUE (inactivité 20 min) : purge + marque « session expirée ». */
  logoutExpired: () => void;
  /** Recharge le profil depuis l'API (utile après rafraîchissement). */
  refreshUser: () => Promise<User | null>;
  /** Marque le store comme hydraté (appelé par useHydrateAuth). */
  setHydrated: (v: boolean) => void;
  /** Efface le flag mustChangePassword (après changement de mot de passe). */
  clearMustChangePassword: () => void;
  /** Architecture D — Recharge la liste des modules accessibles. */
  refreshModules: () => Promise<string[]>;
  /** Architecture D — Setter manuel (au login). */
  setModules: (mods: string[]) => void;
}

export const useAuthStore = create<AuthState>()(
  persist(
    (set, get) => ({
      token: null,
      user: null,
      loading: false,
      hydrated: false,
      mustChangePassword: false,
      modules: [],
      sessionExpired: false,

      login: async (identifier, password) => {
        set({ loading: true });
        try {
          const { token, user, must_change_password } = await authApi.login(identifier, password);
          // Session (re)commencée : horloge d'inactivité remise à zéro (sinon
          // un ancien timestamp d'avant la déconnexion fermerait la session
          // fraîchement ouverte) + la bannière « session expirée » disparaît.
          markNowActive();
          // Mémoire de reconnexion (demande utilisateur : « après les 20 min
          // d'inactivité, pour se reconnecter, on doit saisir le mot de
          // passe ») : l'identifiant de la session ouverte est mémorisé —
          // l'écran « Session expirée » le pré-remplira et la reconnexion ne
          // demandera PLUS QUE LE MOT DE PASSE (validé côté serveur). JAMAIS
          // de mot de passe mémorisé ici ; « Quitter » efface la mémoire.
          writeLastSession(identifier, roleToLoginTab(user.role));
          set({ token, user, loading: false, mustChangePassword: must_change_password, sessionExpired: false });
          // Fetch modules en arrière-plan (non bloquant)
          get().refreshModules().catch(() => {});
          return user;
        } catch (e) {
          set({ loading: false });
          throw e;
        }
      },

      examBlancLogin: async (code) => {
        set({ loading: true });
        try {
          const { token, user } = await authApi.examBlancLogin(code);
          // Identités SANS compte users : aucun module (la vue est dédiée
          // « Examens blancs » — shell propre, hors nav dynamique).
          set({ token, user: user as User, loading: false, modules: [], mustChangePassword: false });
          return user as User;
        } catch (e) {
          set({ loading: false });
          throw e;
        }
      },

      logout: () => {
        // Déconnexion MANUELLE (bouton « Déconnexion ») : jamais de bannière
        // « session expirée ».
        set({ token: null, user: null, mustChangePassword: false, modules: [], sessionExpired: false });
      },

      logoutExpired: () => {
        // Déconnexion AUTOMATIQUE après 20 minutes d'inactivité : l'écran de
        // connexion affiche la bannière « Session expirée » + « Se reconnecter ».
        set({ token: null, user: null, mustChangePassword: false, modules: [], sessionExpired: true });
      },

      refreshUser: async () => {
        const token = get().token;
        if (!token) return null;
        try {
          const user = await authApi.me();
          set({ user });
          // Refresh modules en arrière-plan
          get().refreshModules().catch(() => {});
          return user;
        } catch {
          // Token expiré ou invalide → déconnexion (technique, sans bannière)
          set({ token: null, user: null, modules: [] });
          return null;
        }
      },

      setHydrated: (v) => set({ hydrated: v }),
      clearMustChangePassword: () => set({ mustChangePassword: false }),

      refreshModules: async () => {
        const token = get().token;
        if (!token) {
          set({ modules: [] });
          return [];
        }
        try {
          const { modules } = await authApi.modules();
          set({ modules });
          return modules;
        } catch {
          // Erreur réseau ou token expiré → on garde l'ancienne liste
          return get().modules;
        }
      },

      setModules: (mods) => set({ modules: mods }),
    }),
    {
      name: "sygren-auth",
      // sessionExpired VOLONTAirement hors persistance : transient (une
      // bannière d'expiration ne doit pas survivre à un rafraîchissement —
      // le hook useIdleLogout re-ferme la session si l'absence dépasse 20 min).
      partialize: (state) => ({
        token: state.token,
        user: state.user,
        mustChangePassword: state.mustChangePassword,
        modules: state.modules,
      }),
    },
  ),
);

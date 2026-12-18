// Task 96 — ORDRE DE SAISIE PÉDAGOGIQUE DES MATIÈRES PAR CLASSE
// Demande utilisateur : « dans le module évaluation, saisie des notes,
// l'ordre de saisie des notes des classes est le suivant :
//   CM2        = Exploitation de Texte, Éveil au Milieu, Dictée, Mathématiques, EPS
//   CE1 et CE2 = Exploitation de Texte, Éveil au Milieu, Dictée, Mathématiques
//   CP1 et CP2 = Copie, Écriture, Dictée, Expression écrite, Mathématiques,
//                Dessin, EDHC, Lecture, Poésie/Chant »
//
// Portée : la GRILLE DE SAISIE DES NOTES (grades-view) uniquement — les
// documents officiels (relevés, bulletins A5, détail élève) conservent leur
// ordre alphabétique issu du backend (subjects.name ASC), aucune régression
// sur des mises en page validées.
//
// CM1 : la demande ne le cite pas ; il partage les MÊMES matières que CE1/CE2
// (EPS n'existe qu'en CM2 — subjects.levels), donc il suit naturellement
// l'ordre CE/CM. Les matières absentes de la liste canonique (création
// future par l'admin, renommage…) passent en fin de liste dans leur ordre
// alphabétique : le tri ne supprime ni ne masque jamais une matière.

/**
 * Ordre canonique CP1/CP2 (noms techniques des matières en base —
 * `Etude du Milieu` etc. ; les accents/& sont neutralisés au matching).
 */
export const SUBJECT_ORDER_CP: readonly string[] = [
  "Copie",
  "Ecriture",
  "Dictée",
  "Expression Ecrites",
  "Mathématiques",
  "Dessin",
  "EDHC",
  "Lecture",
  "Poesie & Chant",
];

/** Ordre canonique CE1/CE2/CM1/CM2 (EPS n'existe qu'en CM2 en base). */
export const SUBJECT_ORDER_CE_CM: readonly string[] = [
  "Exploitation de Texte",
  "Etude du Milieu",
  "Dictée",
  "Mathématiques",
  "EPS",
];

/**
 * Normalise un nom de matière pour le matching d'ordre : majuscules,
 * accents retirés (NFD), tout caractère non alphanumérique retiré.
 * « Poesie & Chant » → POESIECHANT, « POESIE/CHANT » → POESIECHANT,
 * « Expression Ecrites » → EXPRESSIONECRITES, « Dictée » → DICTEE.
 */
export function normalizeSubjectName(name: string): string {
  return name
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toUpperCase()
    .replace(/[^A-Z0-9]/g, "");
}

// Classement (rang) par liste canonique normalisée, avec alias pédagogiques
// (libellés oraux usuels différents du nom en base : « Éveil au Milieu » =
// `Etude du Milieu`, « Expression écrite » = `Expression Ecrites`).
const CP_RANK: Record<string, number> = {};
SUBJECT_ORDER_CP.forEach((n, i) => {
  CP_RANK[normalizeSubjectName(n)] = i;
});
CP_RANK["EXPRESSIONECRITE"] = CP_RANK["EXPRESSIONECRITES"];

const CE_CM_RANK: Record<string, number> = {};
SUBJECT_ORDER_CE_CM.forEach((n, i) => {
  CE_CM_RANK[normalizeSubjectName(n)] = i;
});
CE_CM_RANK["EVEILAUMILIEU"] = CE_CM_RANK["ETUDEDUMILIEU"];
CE_CM_RANK["EXPRESSIONECRITE"] = CE_CM_RANK["EXPRESSIONECRITES"];

// Classes par liste : CP1/CP2 → ordre CP ; CE1/CE2/CM1/CM2 → ordre CE/CM.
const CLASS_ORDER_MAP: Record<string, readonly string[]> = {
  CP1: SUBJECT_ORDER_CP,
  CP2: SUBJECT_ORDER_CP,
  CE1: SUBJECT_ORDER_CE_CM,
  CE2: SUBJECT_ORDER_CE_CM,
  CM1: SUBJECT_ORDER_CE_CM,
  CM2: SUBJECT_ORDER_CE_CM,
};

/**
 * Rang de tri d'une matière dans une liste canonique — les matières
 * inconnues reçoivent un rang de repli (1000+) pour passer après les
 * canoniques, entre elles dans leur ordre d'entrée (tri stable).
 */
function subjectRank(name: string, rank: Record<string, number>, fallback: number): number {
  const r = rank[normalizeSubjectName(name)];
  return r !== undefined ? r : fallback;
}

/**
 * Trie les matières de la grille de saisie selon l'ordre pédagogique de la
 * classe. Classe inconnue (hors CP1…CM2) → liste inchangée (comportement
 * historique). Le tri est STABLE : l'ordre d'entrée est conservé à rang
 * égal (matières inconnues).
 */
export function orderSubjectsForClass<T extends { name: string }>(
  subjects: T[],
  className: string,
): T[] {
  const upper = className.trim().toUpperCase();
  if (!CLASS_ORDER_MAP[upper]) return subjects;
  const rankMap = upper.startsWith("CP") ? CP_RANK : CE_CM_RANK;
  return [...subjects]
    .map((s, i) => ({ s, i, rank: subjectRank(s.name, rankMap, 1000 + i) }))
    .sort((a, b) => a.rank - b.rank || a.i - b.i)
    .map((e) => e.s);
}

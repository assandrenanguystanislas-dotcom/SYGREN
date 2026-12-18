// Test Task 96 — ordre de saisie pédagogique des matières par classe
// Exécuter : bun tests/subject-order.test.ts (depuis la racine du dépôt)
// Matières RÉELLES de Neon (name, levels) :
const DB_SUBJECTS = [
  { name: "Copie", levels: "CP" },
  { name: "Dessin", levels: "CP" },
  { name: "Dictée", levels: "CP,CE,CM" },
  { name: "EDHC", levels: "CP" },
  { name: "EPS", levels: "CM2" },
  { name: "Ecriture", levels: "CP" },
  { name: "Etude du Milieu", levels: "CE,CM" },
  { name: "Exploitation de Texte", levels: "CE,CM" },
  { name: "Expression Ecrites", levels: "CP" },
  { name: "Lecture", levels: "CP" },
  { name: "Mathématiques", levels: "CP,CE,CM" },
  { name: "Poesie & Chant", levels: "CP1,CP2" },
];

// parseLevels (miroir frontend/lib/types.ts) — expansion CP/CE/CM
const LEVEL_TO_CLASSES: Record<string, string[]> = {
  CP: ["CP1", "CP2"],
  CE: ["CE1", "CE2"],
  CM: ["CM1", "CM2"],
};
function parseLevels(levels?: string | null): string[] {
  if (!levels) return ["CP1", "CP2", "CE1", "CE2", "CM1", "CM2"];
  const result: string[] = [];
  const seen = new Set<string>();
  for (const raw of levels.split(",")) {
    const token = raw.trim().toUpperCase();
    if (LEVEL_TO_CLASSES[token]) {
      for (const c of LEVEL_TO_CLASSES[token]) if (!seen.has(c)) { seen.add(c); result.push(c); }
    } else if (token) {
      if (!seen.has(token)) { seen.add(token); result.push(token); }
    }
  }
  return result;
}

import { orderSubjectsForClass, normalizeSubjectName } from "../frontend/src/lib/subject-order";

let failures = 0;
function check(label: string, got: string[], expected: string[]) {
  const ok = JSON.stringify(got) === JSON.stringify(expected);
  console.log(`\n[${label}] ${ok ? "OK" : "ÉCHEC"}`);
  console.log("  obtenu   :", got.join(" | "));
  if (!ok) { failures++; console.log("  attendu  :", expected.join(" | ")); }
}

// Matières visibles par classe (même logique que grades-view)
function subjectsFor(cls: string) {
  return DB_SUBJECTS.filter((s) => parseLevels(s.levels).includes(cls));
}

// Ordres attendus (demande utilisateur, noms en base)
const CP_EXPECT = ["Copie", "Ecriture", "Dictée", "Expression Ecrites", "Mathématiques", "Dessin", "EDHC", "Lecture", "Poesie & Chant"];
const CE_EXPECT = ["Exploitation de Texte", "Etude du Milieu", "Dictée", "Mathématiques"];

for (const cls of ["CP1", "CP2"]) {
  check(`${cls} (9 matières)`, orderSubjectsForClass(subjectsFor(cls), cls).map((s: any) => s.name), CP_EXPECT);
}
for (const cls of ["CE1", "CE2", "CM1"]) {
  check(`${cls} (4 matières)`, orderSubjectsForClass(subjectsFor(cls), cls).map((s: any) => s.name), CE_EXPECT);
}
check("CM2 (5 matières, EPS en dernier)", orderSubjectsForClass(subjectsFor("CM2"), "CM2").map((s: any) => s.name),
  ["Exploitation de Texte", "Etude du Milieu", "Dictée", "Mathématiques", "EPS"]);

// Robustesse : matière inconnue → en fin de liste, sans disparition
const withUnknown = [...subjectsFor("CP1"), { name: "Arts Plastiques", levels: "CP1" }];
const gotUnknown = orderSubjectsForClass(withUnknown, "CP1").map((s: any) => s.name);
check("CP1 + matière inconnue (fin de liste, aucune perte)", gotUnknown, [...CP_EXPECT, "Arts Plastiques"]);

// Classe inconnue → liste retournée TELLE QUELLE (ordre reçu de l'API,
// comportement historique — la lib ne trie pas hors CP1…CM2)
check("classe hors périmètre → ordre inchangé", orderSubjectsForClass(DB_SUBJECTS, "6EME").map((s: any) => s.name), DB_SUBJECTS.map((s) => s.name));

// Normalisation : variantes pédagogiques usuelles
const aliases: Array<[string, string]> = [
  ["Poesie & Chant", "POESIECHANT"],
  ["POESIE/CHANT", "POESIECHANT"],
  ["Dictée", "DICTEE"],
  ["Mathématiques", "MATHEMATIQUES"],
  ["Expression Ecrites", "EXPRESSIONECRITES"],
  ["Etude du Milieu", "ETUDEDUMILIEU"],
  ["Éveil au Milieu", "EVEILAUMILIEU"],
];
console.log("\n[normalisation]");
for (const [raw, exp] of aliases) {
  const got = normalizeSubjectName(raw);
  const ok = got === exp;
  if (!ok) failures++;
  console.log(`  ${ok ? "OK" : "ÉCHEC"} ${JSON.stringify(raw)} -> ${got}${ok ? "" : " (attendu " + exp + ")"}`);
}

console.log(failures === 0 ? "\n=== TOUS LES TESTS PASSENT ===" : `\n=== ${failures} ÉCHEC(S) ===`);
process.exit(failures === 0 ? 0 : 1);

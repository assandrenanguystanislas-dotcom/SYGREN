// Test Task 98 — le fichier CM2 Excel affiche Total et C1 PARTOUT (formule
// + valeur en cache + recalcul forcé à l'ouverture).
//
// Demande corrigée : « dans le module résultats, dans le fichier CM2, lors
// du téléchargement du fichier centre, le total et la moyenne n'apparaissent
// pas » — exceljs écrivait les formules (=IF(COUNT...)) SANS valeur
// calculée : LibreOffice (pas de recalcul xlsx à l'ouverture par défaut),
// Excel mobile, WPS et les aperçus affichaient la formule brute ou une
// cellule VIDE. Le correctif écrit chaque formule avec { formula, result }
// (résultat serveur en cache) et pose workbook.calcProperties.fullCalcOnLoad
// = true (recalcul forcé à l'ouverture — Excel comme LibreOffice).
//
// Exécuter : bun tests/cm2-export-cache.test.ts (depuis la racine du dépôt)

// exceljs vit dans frontend/node_modules (aucune dépendance à la racine) —
// import direct par chemin de paquet pour rester résoluble depuis tests/.
import * as ExcelJS from "../frontend/node_modules/exceljs";
import { inflateRawSync } from "node:zlib";

// --- Interception de saveBlob : le module réel (cm2-export.ts) termine par
// --- saveBlob(blob, filename) → URL.createObjectURL(blob). On capte le blob
// --- à ce point (pas de document/URL natifs sous Bun).
let captured: { blob: Blob } | null = null;
(globalThis as any).URL = {
  ...(globalThis as any).URL,
  createObjectURL: (blob: Blob) => {
    captured = { blob };
    return "blob:task98";
  },
  revokeObjectURL: () => {},
};
(globalThis as any).document = {
  createElement: () => ({ href: "", download: "", click: () => {}, remove: () => {} }),
  body: { appendChild: () => {} },
};

const { exportCm2CentreExcel } = await import("../frontend/src/lib/cm2-export");

let failures = 0;
function check(label: string, ok: boolean, detail = "") {
  if (!ok) failures++;
  console.log(`  ${ok ? "OK" : "ÉCHEC"} ${label}${ok ? "" : " — " + detail}`);
}

// --- Lecture minimale d'une entrée ZIP (xlsx) : central directory +
// --- inflateRaw. Sert à vérifier <calcPr fullCalcOnLoad="1"/> dans
// --- xl/workbook.xml (exceljs ne relit pas calcPr au chargement).
function extractZipEntry(zip: Buffer, name: string): string | null {
  // End of Central Directory : signature 0x06054b50 (cherchée depuis la fin)
  let eocd = -1;
  for (let i = zip.length - 22; i >= 0; i--) {
    if (zip.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) return null;
  const total = zip.readUInt16LE(eocd + 10);
  const cdOffset = zip.readUInt32LE(eocd + 16);
  let p = cdOffset;
  for (let n = 0; n < total; n++) {
    if (zip.readUInt32LE(p) !== 0x02014b50) break;
    const method = zip.readUInt16LE(p + 10);
    const compSize = zip.readUInt32LE(p + 20);
    const nameLen = zip.readUInt16LE(p + 28);
    const extraLen = zip.readUInt16LE(p + 30);
    const commentLen = zip.readUInt16LE(p + 32);
    const localOffset = zip.readUInt32LE(p + 42);
    const entryName = zip.slice(p + 46, p + 46 + nameLen).toString("utf8");
    if (entryName === name) {
      // Local file header : signature 0x04034b50 — sauter son propre
      // nameLen/extraLen (les longueurs du central directory peuvent
      // différer des locales quand les bits UTF-8/data descriptor varient).
      const lNameLen = zip.readUInt16LE(localOffset + 26);
      const lExtraLen = zip.readUInt16LE(localOffset + 28);
      const dataStart = localOffset + 30 + lNameLen + lExtraLen;
      const data = zip.slice(dataStart, dataStart + compSize);
      return method === 0
        ? data.toString("utf8")
        : inflateRawSync(data).toString("utf8");
    }
    p += 46 + nameLen + extraLen + commentLen;
  }
  return null;
}

// --- Fixture : les 3 cas de la règle serveur (cm2TotalC1) ---
// 1) 4 notes   → Total = Σ, C1 = Σ/8,5 (la moyenne attendue par l'IEP)
// 2) 2 notes   → Total = Σ, C1 = "" (règle : C1 dès les 4 notes)
// 3) 0 note    → Total = "", C1 = ""
const S1 = { total: 50 + 17 + 14 + 11, c1: (50 + 17 + 14 + 11) / 8.5 };
const mkStudent = (o: Partial<any>): any => ({
  student_id: "x", matricule: null, nom: "ELEVE", prenoms: "TEST",
  class_name: "CM2", school_id: "s1", school_name: "EPP TEST CM2",
  school_code: "00TEST1",
  note_exploitation: null, note_eveil: null, note_orthographe: null,
  note_math: null, total: null, c1: null,
  ...o,
});
const fixture = {
  round: { year: 2026, number: 2 },
  centreName: "DABOU AGNIMEL",
  schools: [
    {
      school_id: "s1",
      school_name: "EPP TEST CM2",
      school_code: "00TEST1",
      students: [
        mkStudent({
          student_id: "e1", matricule: "26M002", nom: "ASSAMOI",
          prenoms: "PAULE ESTELLE",
          note_exploitation: 50, note_eveil: 17, note_orthographe: 14, note_math: 11,
          total: S1.total, c1: S1.c1,
        }),
        mkStudent({
          student_id: "e2", matricule: "26M004", nom: "GBAGBO", prenoms: "SIMONE",
          note_exploitation: 25, note_orthographe: 11,
          total: 36, c1: null,
        }),
        mkStudent({ student_id: "e3", matricule: null, nom: "ZOUZOU", prenoms: "KOFFI" }),
      ],
    },
  ],
};

await (exportCm2CentreExcel as any)(fixture as any, "FICHIER-CM2-DABOU-AGNIMEL-S2-2026.xlsx");
if (!captured) {
  console.log("  ÉCHEC saveBlob n'a pas été appelé (interception URL.createObjectURL)");
  process.exit(1);
}
console.log(`Blob capturé (${(captured.blob as Blob).size} octets)`);

// --- Relecture du classeur produit (exceljs) ---
const buf = Buffer.from(await (captured as { blob: Blob }).blob.arrayBuffer());
const wb = new ExcelJS.Workbook();
await wb.xlsx.load(buf);
const ws = wb.getWorksheet("CM2")!;

// Ligne 4 = entêtes, ligne 5 = bandeau école, lignes 6..8 = élèves
const head = (ws.getRow(4).values as any[]).slice(1);
check("entête 13 colonnes avec Total et C1 en position 12/13",
  head[11] === "Total" && head[12] === "C1", JSON.stringify(head.slice(11)));

const totals: any[] = [];
const c1s: any[] = [];
for (const r of [6, 7, 8]) {
  totals.push(ws.getCell(r, 12).value);
  c1s.push(ws.getCell(r, 13).value);
}

// 1) Chaque cellule porte la formule ; celle dont la valeur est calculable
//    porte EN PLUS son résultat en cache (exceljs omet le cache pour la
//    chaîne vide — sémantiquement correct : la cellule est réellement vide
//    quand la règle « Total dès 1 note / C1 dès 4 notes » le veut, et
//    fullCalcOnLoad garantit le recalcul partout ailleurs).
const cached = (v: any) => typeof v === "object" && v.result !== undefined && v.result !== null;
const emptyCache = (v: any) =>
  typeof v === "object" && (v.result === "" || v.result === undefined || v.result === null);
for (let i = 0; i < 3; i++) {
  const t = totals[i];
  const c = c1s[i];
  check(`ligne ${6 + i} Total : formule live (SUM)`,
    typeof t === "object" && !!t.formula && t.formula.includes("SUM"), JSON.stringify(t));
  check(`ligne ${6 + i} Total : cache présent ou vide-sémantique`,
    typeof t === "object" && (cached(t) || emptyCache(t)), JSON.stringify(t));
  check(`ligne ${6 + i} C1 : formule live (÷8,5)`,
    typeof c === "object" && !!c.formula && c.formula.includes("8.5"), JSON.stringify(c));
  check(`ligne ${6 + i} C1 : cache présent ou vide-sémantique`,
    typeof c === "object" && (cached(c) || emptyCache(c)), JSON.stringify(c));
}

// 2) Les valeurs en cache = EXACTEMENT les valeurs serveur (payload) —
//    ce que l'utilisateur doit VOIR dès l'ouverture du fichier centre.
check(`cache Total élève 1 = Σ des 4 notes (${S1.total})`,
  (totals[0] as any).result === S1.total, JSON.stringify(totals[0]));
check("cache C1 élève 1 = Σ/8,5 (10,82…)",
  Math.abs((c1s[0] as any).result - S1.c1) < 1e-9, JSON.stringify(c1s[0]));
check("cache Total élève 2 = Σ des 2 notes notées (36)",
  (totals[1] as any).result === 36, JSON.stringify(totals[1]));
check('cache C1 élève 2 : vide (règle : 4 notes requises)',
  emptyCache(c1s[1]), JSON.stringify(c1s[1]));
check('cache Total élève 3 : vide (aucune note)',
  emptyCache(totals[2]), JSON.stringify(totals[2]));
check('cache C1 élève 3 : vide', emptyCache(c1s[2]), JSON.stringify(c1s[2]));

// 3) Recalcul forcé à l'ouverture : <calcPr fullCalcOnLoad="1"/> dans
//    xl/workbook.xml — Excel ET LibreOffice recalculent à l'ouverture.
const workbookXml = extractZipEntry(buf, "xl/workbook.xml");
check("xl/workbook.xml lisible", !!workbookXml, "entrée absente du zip");
check("calcPr fullCalcOnLoad présent dans xl/workbook.xml",
  !!workbookXml && /fullCalcOnLoad="(1|true)"/.test(workbookXml),
  (workbookXml ?? "").slice(0, 400));

// 4) Les formules restent EXACTEMENT celles validées par l'utilisateur
check("formule Total inchangée",
  (totals[0] as any).formula === 'IF(COUNT(H6:K6)=0,"",SUM(H6:K6))', JSON.stringify(totals[0]));
check("formule C1 inchangée",
  (c1s[0] as any).formula === 'IF(COUNT(H6:K6)=4,SUM(H6:K6)/8.5,"")', JSON.stringify(c1s[0]));

console.log(failures === 0 ? "\n=== TOUS LES TESTS PASSENT ===" : `\n=== ${failures} ÉCHEC(S) ===`);
process.exit(failures === 0 ? 0 : 1);

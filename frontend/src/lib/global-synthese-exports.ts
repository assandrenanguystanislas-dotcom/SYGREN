"use client";

// === Exports de la SYNTHÈSE GLOBALE DES COMPOSITIONS — PDF / Word / Excel
// (module Résultats → onglet « Synthèse globale ») ===
//
// « Ajouter dans le module résultat la synthèse globale des compositions
// de toutes les écoles chaque mois en Word PDF Excel » : le backend
// (/api/reports/global-synthese) fournit une ligne par école du périmètre
// (effectifs, présents, admis G/F/T + taux + moyenne /20 normalisée) pour
// la composition mensuelle demandée ; ce module génère les 3 formats à
// partir de ces données EXACTES — même infrastructure que le classement
// (Task 27) et la synthèse par école (Task 26) :
//   - WORD  : enveloppe `buildWordShell` (.doc HTML MSO A4 PAYSAGE,
//     armoiries en base64) + `saveWordDoc` ;
//   - EXCEL : exceljs (import dynamique) — titres fusionnés, en-tête sur
//     2 lignes (G/F/T), sections par IEP avec sous-totaux, TOTAL général,
//     impression paysage ajustée, `saveBlob` + `XLSX_MIME` ;
//   - PDF   : iframe caché imprimable (boîte « Enregistrer au format
//     PDF » du navigateur), même corps HTML que le Word, en-tête
//     institutionnel fidèle aux documents SYGREN.
//
// NB — le document ne porte pas de verrou canPrintDocument (vue de
// travail consolidée) : l'accès aux DONNÉES est déjà borné par le RBAC du
// handler (admin = DREN, inspector = IEP, conseiller = secteur) et les
// boutons suivent la politique Task 71 (Word/Excel = Super Admin,
// PDF = rôles print-guard).

import {
  armoiriesBase64,
  buildWordShell,
  escHtml,
  saveBlob,
  saveWordDoc,
  slugFile,
  XLSX_MIME,
} from "@/lib/doc-export";
import type { GlobalSyntheseData, GlobalSyntheseSchoolRow } from "@/lib/types";

// ─────────────────────────────────────────────────────────────────────────
// Couleurs du décor ivoirien (mêmes valeurs que components/ci-decor)
// ─────────────────────────────────────────────────────────────────────────

const CI_GREEN = "#009E60";
const CI_GREEN_BG = "#E4F4ED";
const CI_GREEN_TEXT = "#00734A";
const CI_ORANGE_BG = "#FDEBDA";
const CI_ORANGE_TEXT = "#B45309";

// ─────────────────────────────────────────────────────────────────────────
// Regroupement par IEP — partagé avec la vue (source unique)
// ─────────────────────────────────────────────────────────────────────────

/** Groupe de lignes d'UNE IEP + sous-total recalculé. */
export interface GlobalSyntheseIepGroup {
  iepName: string;
  iepRegion: string;
  rows: GlobalSyntheseSchoolRow[];
  subtotal: GlobalSyntheseSchoolRow;
}

/** Sous-totaux d'un groupe de lignes (sommes + taux + moyenne pondérée). */
export function subtotalRows(rows: GlobalSyntheseSchoolRow[]): GlobalSyntheseSchoolRow {
  const st: GlobalSyntheseSchoolRow = {
    ...rows[0],
    school_id: "",
    school_name: "",
    school_code: "",
    session_id: "",
    eval_number: 0,
    status: "",
    inscrits_g: 0,
    inscrits_f: 0,
    inscrits_t: 0,
    presents_g: 0,
    presents_f: 0,
    presents_t: 0,
    admis_g: 0,
    admis_f: 0,
    admis_t: 0,
    taux_g: 0,
    taux_f: 0,
    taux_t: 0,
    moyenne: 0,
    moyenne_sum: 0,
  };
  for (const r of rows) {
    st.inscrits_g += r.inscrits_g;
    st.inscrits_f += r.inscrits_f;
    st.inscrits_t += r.inscrits_t;
    st.presents_g += r.presents_g;
    st.presents_f += r.presents_f;
    st.presents_t += r.presents_t;
    st.admis_g += r.admis_g;
    st.admis_f += r.admis_f;
    st.admis_t += r.admis_t;
    st.moyenne_sum += r.moyenne_sum;
  }
  st.taux_g = st.presents_g > 0 ? round2((st.admis_g / st.presents_g) * 100) : 0;
  st.taux_f = st.presents_f > 0 ? round2((st.admis_f / st.presents_f) * 100) : 0;
  st.taux_t = st.presents_t > 0 ? round2((st.admis_t / st.presents_t) * 100) : 0;
  st.moyenne = st.presents_t > 0 ? round2(st.moyenne_sum / st.presents_t) : 0;
  return st;
}

/** Regroupe les lignes (déjà triées par IEP puis école côté backend)
 *  par nom d'IEP — sous-totaux recalculés. */
export function groupByIep(rows: GlobalSyntheseSchoolRow[]): GlobalSyntheseIepGroup[] {
  const groups: GlobalSyntheseIepGroup[] = [];
  const index = new Map<string, GlobalSyntheseIepGroup>();
  for (const r of rows) {
    const key = r.iep_name || "—";
    let g = index.get(key);
    if (!g) {
      g = { iepName: r.iep_name || "—", iepRegion: r.iep_region, rows: [], subtotal: subtotalRows([]) };
      index.set(key, g);
      groups.push(g);
    }
    g.rows.push(r);
  }
  for (const g of groups) g.subtotal = subtotalRows(g.rows);
  return groups;
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

// ─────────────────────────────────────────────────────────────────────────
// Types d'entrée + formats
// ─────────────────────────────────────────────────────────────────────────

export interface GlobalSyntheseExportInput {
  /** Données du handler (lignes + totals + en-tête institutionnel). */
  data: GlobalSyntheseData;
  /** « MOIS DE MAI 2026 » (sous-titre du document). */
  monthYearLabel: string;
}

/** Date du jour au format jj/mm/aaaa (« Édité le … »). */
function todayFr(): string {
  const d = new Date();
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getDate())}/${p(d.getMonth() + 1)}/${d.getFullYear()}`;
}

/** Nombre à la française (virgule décimale) — vide si nul. */
function fmtFr(v: number, digits: number): string {
  if (!v) return "—";
  return v.toFixed(digits).replace(".", ",");
}

/** Taux % à 1 décimale (ou — si aucun présent). */
function fmtPct(v: number): string {
  if (!v) return "—";
  const s = v.toFixed(1).replace(".", ",");
  return s.endsWith(",0") ? `${s.slice(0, -2)} %` : `${s} %`;
}

// ─────────────────────────────────────────────────────────────────────────
// Identité de périmètre — le conseiller porte le nom de SON secteur
// ─────────────────────────────────────────────────────────────────────────

/** Bande de section d'un groupe d'IEP : avec secteur du conseiller,
 *  « SECTEUR PÉDAGOGIQUE DE X — INSPECTION DE Y — DREN Z » ; sinon la
 *  bande historique « INSPECTION DE Y — DREN Z ». */
function sectionBandText(d: GlobalSyntheseData, g: GlobalSyntheseIepGroup, upper: boolean): string {
  const iepName = upper ? g.iepName.toUpperCase() : g.iepName;
  const region = g.iepRegion ? (upper ? g.iepRegion.toUpperCase() : g.iepRegion) : "";
  const iep = `INSPECTION DE ${iepName}${region ? ` — DREN ${region}` : ""}`;
  if (d.header.sector_name) {
    const sector = upper ? d.header.sector_name.toUpperCase() : d.header.sector_name;
    return `SECTEUR PÉDAGOGIQUE DE ${sector} — ${iep}`;
  }
  return iep;
}

/** Libellé du sous-total d'un groupe : pour un conseiller dont le secteur
 *  ne couvre qu'UNE IEP, le sous-total IEP EST le total du secteur —
 *  « TOTAL SECTEUR X » ; sinon « TOTAL {IEP} » (plusieurs IEP dans le
 *  périmètre — les sous-totaux restent par IEP). */
function subtotalLabelText(d: GlobalSyntheseData, g: GlobalSyntheseIepGroup, groupCount: number, upper: boolean): string {
  if (d.header.sector_name && groupCount === 1) {
    const sector = upper ? d.header.sector_name.toUpperCase() : d.header.sector_name;
    return `TOTAL SECTEUR ${sector}`;
  }
  return upper ? `TOTAL ${g.iepName.toUpperCase()}` : `TOTAL ${g.iepName}`;
}

// ─────────────────────────────────────────────────────────────────────────
// En-tête institutionnel (fidèle aux documents SYGREN)
// ─────────────────────────────────────────────────────────────────────────

function buildInstitutionHeaderHtml(input: GlobalSyntheseExportInput, armoiriesImg: string): string {
  const h = input.data.header;
  const region = h.iep_region || "..............";
  // Secteur du conseiller (« chaque conseiller doit avoir les synthèses
  // globales de son secteur ») : ligne institutionnelle entre l'IEP et le BP.
  const sectorLines = h.sector_name
    ? `<p style="font-weight:bold; margin:0;">SECTEUR PÉDAGOGIQUE DE ${escHtml(h.sector_name)}</p>`
    : "";
  const left = `
    <p style="font-weight:bold; margin:0;">République de Côte d'Ivoire</p>
    <p style="font-weight:bold; margin:0;">Ministère de l'Éducation Nationale</p>
    <p style="font-weight:bold; margin:0;">Et de l'Alphabétisation</p>
    <p style="font-weight:bold; margin:0;">Direction Régionale de ${escHtml(region)}</p>
    ${
      h.single_iep
        ? `<p style="font-weight:bold; margin:0;">Inspection de l'Enseignement</p>
    <p style="font-weight:bold; margin:0;">Préscolaire et Primaire de ${escHtml(h.iep_name || "..............")}</p>
    ${sectorLines}
    <p style="font-weight:bold; margin:0;">BP : ${escHtml(h.iep_bp || ".........")} / Tél : ${escHtml(h.inspector_phone || "............")}</p>`
        : `${sectorLines}<p style="font-weight:bold; margin:0;">Synthèse consolidée des inspections de la DREN</p>`
    }`;
  const right = `
    <p style="font-weight:bold; margin:0 0 4px 0;">Union - Discipline - Travail</p>
    ${armoiriesImg}`;
  return `<table width="100%" cellspacing="0" cellpadding="0" style="margin-bottom:8px;">
  <tr>
    <td width="62%" style="border:none; font-size:9pt; text-align:left; vertical-align:top; padding:0;">${left}</td>
    <td width="38%" style="border:none; font-size:9pt; text-align:right; vertical-align:top; padding:0;">${right}</td>
  </tr>
</table>
<hr color="${CI_GREEN}" style="border:none; border-top:1.5px solid ${CI_GREEN}; margin:6px 0 12px 0;">`;
}

function buildTitleBoxHtml(title: string, subtitle: string): string {
  return `<table width="72%" align="center" cellspacing="0" cellpadding="0" style="border:2.2px solid ${CI_GREEN}; background:${CI_ORANGE_BG}; margin:0 auto 12px auto;">
  <tr>
    <td style="border:none; background:${CI_ORANGE_BG}; text-align:center; padding:6px 20px;">
      <div style="font-size:14pt; font-weight:bold; letter-spacing:1px; color:#000;">${escHtml(title)}</div>
      <div style="font-size:10.5pt; font-weight:bold; margin-top:2px; color:${CI_GREEN_TEXT};">${escHtml(subtitle)}</div>
    </td>
  </tr>
</table>`;
}

// ─────────────────────────────────────────────────────────────────────────
// Corps HTML commun (PDF + Word) — tableau groupé par IEP
// ─────────────────────────────────────────────────────────────────────────

const CELL_BASE = `border:1px solid ${CI_GREEN}; padding:2px 4px; vertical-align:middle;`;
const TH_STYLE = `${CELL_BASE} background:${CI_GREEN}; color:#ffffff; font-weight:bold; text-align:center; font-size:8pt;`;

/** Corps HTML complet de la synthèse globale. `armoiriesImg` : balise img
 *  (PDF : URL absolue ; Word : base64 ; vide : sans armoiries). */
export function buildGlobalSyntheseBodyHtml(input: GlobalSyntheseExportInput, armoiriesImg: string): string {
  const d = input.data;
  const groups = groupByIep(d.schools);
  let n = 0;

  // Ligne école du tableau (N° recalculé globalement).
  const schoolRow = (r: GlobalSyntheseSchoolRow): string => {
    n += 1;
    const zebra = n % 2 === 0 ? ` background:${CI_GREEN_BG};` : "";
    const td = (v: string, extra = "", align = "center") =>
      `<td style="${CELL_BASE}${zebra} text-align:${align}; font-size:8pt;${extra}">${v}</td>`;
    const provisional =
      r.status === "open"
        ? `<span style="color:${CI_ORANGE_TEXT}; font-size:7pt;">&#9888; en cours</span>`
        : "";
    return `<tr>
  ${td(String(n))}
  ${td(`<b>${escHtml(r.school_name)}</b> ${provisional}`, "", "left")}
  ${td(escHtml(r.school_code || "—"), " font-family:Consolas,monospace;")}
  ${td(r.inscrits_g ? String(r.inscrits_g) : "0")}
  ${td(r.inscrits_f ? String(r.inscrits_f) : "0")}
  ${td(`<b>${r.inscrits_t}</b>`)}
  ${td(r.presents_g ? String(r.presents_g) : "0")}
  ${td(r.presents_f ? String(r.presents_f) : "0")}
  ${td(`<b>${r.presents_t}</b>`)}
  ${td(r.admis_g ? String(r.admis_g) : "0")}
  ${td(r.admis_f ? String(r.admis_f) : "0")}
  ${td(`<b>${r.admis_t}</b>`)}
  ${td(`<b>${fmtPct(r.taux_t)}</b>`)}
  ${td(`<b>${fmtFr(r.moyenne, 2)}</b>`)}
</tr>`;
  };

  // Ligne sous-total IEP.
  const subtotalRow = (st: GlobalSyntheseSchoolRow, label: string): string =>
    `<tr>
  <td colspan="3" style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:right; font-weight:bold; font-size:8pt;">${escHtml(label)}</td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.inscrits_g}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.inscrits_f}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.inscrits_t}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.presents_g}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.presents_f}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.presents_t}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.admis_g}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.admis_f}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${st.admis_t}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${fmtPct(st.taux_t)}</b></td>
  <td style="${CELL_BASE} background:${CI_ORANGE_BG}; text-align:center; font-size:8pt;"><b>${fmtFr(st.moyenne, 2)}</b></td>
</tr>`;

  // Sections par IEP (avec région) — bande secteur du conseiller.
  const sectionRows = groups
    .map((g) => {
      const head = `<tr><td colspan="14" style="${CELL_BASE} background:#DDF0E6; text-align:left; font-weight:bold; font-size:8.5pt; color:${CI_GREEN_TEXT};">${escHtml(
        sectionBandText(d, g, false),
      )}</td></tr>`;
      return `${head}${g.rows.map(schoolRow).join("\n")}${subtotalRow(g.subtotal, subtotalLabelText(d, g, groups.length, false))}`;
    })
    .join("\n");

  // Ligne TOTAL GÉNÉRAL.
  const t = d.totals;
  const totalRow = `<tr>
  <td colspan="3" style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:right; font-weight:bold; font-size:8.5pt;">TOTAL GÉNÉRAL — ${d.schools_count} ÉCOLE(S)</td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.inscrits_g}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.inscrits_f}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.inscrits_t}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.presents_g}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.presents_f}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.presents_t}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.admis_g}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.admis_f}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${t.admis_t}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${fmtPct(t.taux_t)}</b></td>
  <td style="${CELL_BASE} background:${CI_GREEN}; color:#fff; text-align:center; font-size:8pt;"><b>${fmtFr(t.moyenne, 2)}</b></td>
</tr>`;

  const emptyRow =
    d.schools.length === 0
      ? `<tr><td colspan="14" style="${CELL_BASE} text-align:center; padding:14px;">Aucune composition de ce mois ${
          d.header.sector_name ? `dans le secteur de ${escHtml(d.header.sector_name)}` : "dans votre périmètre"
        } (les sessions en brouillon ou annulées ne sont pas comptées).</td></tr>`
      : "";

  const provisionalNote =
    d.provisional_count > 0
      ? `<p style="font-size:8pt; color:${CI_ORANGE_TEXT}; text-align:center; margin:0 0 8px 0;">
  &#9888; ${d.provisional_count} session(s) encore EN COURS — les chiffres de ces écoles sont provisoires.
</p>`
      : "";

  return `${buildInstitutionHeaderHtml(input, armoiriesImg)}
${buildTitleBoxHtml(globalSyntheseTitle(d), input.monthYearLabel)}
${provisionalNote}
<table width="100%" cellspacing="0" cellpadding="0" style="border-collapse:collapse; color:#000;">
  <thead>
    <tr style="display:table-header-group;">
      <th rowspan="2" style="${TH_STYLE} width:4%;">N&deg;</th>
      <th rowspan="2" style="${TH_STYLE} width:20%;">ÉCOLE</th>
      <th rowspan="2" style="${TH_STYLE} width:7%;">CODE</th>
      <th colspan="3" style="${TH_STYLE}">INSCRITS</th>
      <th colspan="3" style="${TH_STYLE}">PRÉSENTS</th>
      <th colspan="3" style="${TH_STYLE}">ADMIS</th>
      <th rowspan="2" style="${TH_STYLE} width:8%;">TAUX<br>RÉUSSITE</th>
      <th rowspan="2" style="${TH_STYLE} width:7%;">MOY.<br>/20</th>
    </tr>
    <tr style="display:table-header-group;">
      ${["G", "F", "T", "G", "F", "T", "G", "F", "T"]
        .map((x) => `<th style="${TH_STYLE} width:4.2%;">${x}</th>`)
        .join("\n      ")}
    </tr>
  </thead>
  <tbody>
    ${sectionRows}
    ${emptyRow}
    ${totalRow}
  </tbody>
</table>
<p style="font-size:7.5pt; color:#555555; margin-top:8px;">
  Admis : moyenne &ge; seuil officiel sur l'échelle propre du niveau (CP /10, CE et CM /20).
  Moyennes normalisées sur /20 (moyenne CP /10 &times; 2) pour comparer des valeurs homogènes.
  Les sessions en brouillon ou annulées ne sont pas comptées. Édité le ${todayFr()} — SYGREN.
</p>`;
}

/** Titre du document — Task 94 : suffixé par le type de synthèse
 *  (« CP1 AU CM1 » / « CM2 » ; sans suffixe en mode historique) ; pour un
 *  conseiller, le document porte SON secteur (« … DU SECTEUR DE … »). */
export function globalSyntheseTitle(d: GlobalSyntheseData): string {
  const sector = d.header.sector_name ? ` DU SECTEUR DE ${d.header.sector_name}` : "";
  return d.group_label
    ? `SYNTHÈSE GLOBALE DES COMPOSITIONS${sector} — ${d.group_label}`
    : `SYNTHÈSE GLOBALE DES COMPOSITIONS${sector}`;
}

/** Nom de fichier de base (sans extension, slugifié) — Task 94 : le type
 *  de synthèse (CP1 AU CM1 / CM2) distingue les deux documents ; le
 *  secteur du conseiller distingue les documents entre conseillers. */
export function globalSyntheseFileBase(input: GlobalSyntheseExportInput): string {
  const group = input.data.group_label ? ` ${input.data.group_label.toLowerCase()}` : "";
  const sector = input.data.header.sector_name
    ? ` secteur ${input.data.header.sector_name.toLowerCase()}`
    : "";
  return slugFile(
    `synthese globale compositions${sector}${group} ${input.monthYearLabel.toLowerCase()}`,
  );
}

// ─────────────────────────────────────────────────────────────────────────
// PDF — impression navigateur via iframe caché (pas de route dédiée)
// ─────────────────────────────────────────────────────────────────────────

function buildPrintHtml(title: string, bodyHtml: string): string {
  return `<!DOCTYPE html>
<html lang="fr">
<head>
<meta charset="utf-8">
<title>${escHtml(title)}</title>
<style>
@page { size: A4 landscape; margin: 9mm; }
html, body { margin: 0; padding: 0; }
body {
  font-family: Arial, Helvetica, sans-serif;
  font-size: 11px;
  color: #000;
  -webkit-print-color-adjust: exact;
  print-color-adjust: exact;
}
table { border-collapse: collapse; }
p { margin: 4px 0; }
</style>
</head>
<body>${bodyHtml}</body>
</html>`;
}

/** Imprime la synthèse globale dans un iframe caché — le navigateur
 *  propose « Enregistrer au format PDF » (paysage A4). Images attendues
 *  AVANT l'impression ; iframe retiré après (onafterprint + filet 120 s). */
export function printGlobalSyntheseToPdf(input: GlobalSyntheseExportInput, title: string): Promise<void> {
  const armoiriesImg = `<img src="${window.location.origin}/ci-coat-of-arms.png" width="60" height="60" alt="" style="width:60px;height:60px;object-fit:contain;">`;
  const bodyHtml = buildGlobalSyntheseBodyHtml(input, armoiriesImg);
  return new Promise((resolve) => {
    const iframe = document.createElement("iframe");
    iframe.style.position = "fixed";
    iframe.style.right = "0";
    iframe.style.bottom = "0";
    iframe.style.width = "0";
    iframe.style.height = "0";
    iframe.style.border = "0";
    iframe.setAttribute("aria-hidden", "true");
    document.body.appendChild(iframe);
    const win = iframe.contentWindow;
    const doc = iframe.contentDocument;
    if (!win || !doc) {
      iframe.remove();
      resolve();
      return;
    }
    doc.open();
    doc.write(buildPrintHtml(title, bodyHtml));
    doc.close();

    let cleaned = false;
    const cleanup = () => {
      if (cleaned) return;
      cleaned = true;
      try {
        iframe.remove();
      } catch {
        /* déjà retiré */
      }
      resolve();
    };
    const safety = setTimeout(cleanup, 120000);
    win.onafterprint = () => {
      clearTimeout(safety);
      cleanup();
    };
    const imgs = Array.from(doc.images ?? []);
    Promise.all(
      imgs.map((img) =>
        img.complete
          ? Promise.resolve()
          : new Promise<void>((res) => {
              img.onload = () => res();
              img.onerror = () => res();
            }),
      ),
    ).then(() => {
      setTimeout(() => {
        win.focus();
        win.print();
      }, 350);
    });
  });
}

// ─────────────────────────────────────────────────────────────────────────
// WORD — .doc HTML MSO (enveloppe partagée doc-export, paysage)
// ─────────────────────────────────────────────────────────────────────────

/** Génère et télécharge la synthèse globale en Word (.doc) — A4 paysage,
 *  marge 9 mm, thead répété à chaque page (table-header-group). */
export async function exportGlobalSyntheseWord(
  input: GlobalSyntheseExportInput,
  filename: string,
): Promise<void> {
  const b64 = await armoiriesBase64();
  const armoiriesImg = b64
    ? `<img src="${b64}" width="60" height="60" alt="" style="width:60px;height:60px;object-fit:contain;">`
    : "";
  const html = buildWordShell({
    title: globalSyntheseTitle(input.data).toLowerCase(),
    orientation: "landscape",
    marginMm: 9,
    styles: `table { border-collapse:collapse; }
th, td { border:1px solid ${CI_GREEN}; padding:2px 4px; }
p { margin:0 0 4px 0; }`,
    bodyHtml: buildGlobalSyntheseBodyHtml(input, armoiriesImg),
  });
  saveWordDoc(html, filename);
}

// ─────────────────────────────────────────────────────────────────────────
// EXCEL — .xlsx exceljs (import dynamique, convention Task 26)
// ─────────────────────────────────────────────────────────────────────────

const EXCEL_BORDER = { style: "thin" as const, color: { argb: "FF000000" } };
const EXCEL_BOX = {
  top: EXCEL_BORDER,
  left: EXCEL_BORDER,
  bottom: EXCEL_BORDER,
  right: EXCEL_BORDER,
};

const COLS = 14;

/** Génère et télécharge la synthèse globale en Excel (.xlsx) : titres
 *  fusionnés, en-tête 2 lignes (G/F/T), sections par IEP + sous-totaux +
 *  TOTAL, valeurs NUMÉRIQUES (taux et moyennes), impression paysage. */
export async function exportGlobalSyntheseExcel(
  input: GlobalSyntheseExportInput,
  filename: string,
): Promise<void> {
  const { Workbook } = await import("exceljs");
  const wb = new Workbook();
  wb.creator = "SYGREN";
  // FORMULES VISIBLES — recalcul forcé à l'ouverture (même mécanique que le
  // fichier CM2 Task 98) : T = G + F, sous-totaux/TOTAL = SOMME des écoles,
  // TAUX = ADMIS / PRÉSENTS, MOYENNE pondérée = Σ(moy×présents)/Σprésents —
  // chaque formule avec sa valeur en cache, calcul vérifiable d'un clic.
  wb.calcProperties.fullCalcOnLoad = true;
  const ws = wb.addWorksheet("Synthèse globale", {
    views: [{ state: "frozen", ySplit: 6, showGridLines: false }],
    pageSetup: {
      paperSize: 9,
      orientation: "landscape",
      fitToPage: true,
      fitToWidth: 1,
      fitToHeight: 0,
      margins: { left: 0.35, right: 0.35, top: 0.5, bottom: 0.5, header: 0.2, footer: 0.2 },
      printTitlesRow: "5:6",
    },
  });
  ws.columns = [5, 34, 9, 6, 6, 6, 6.5, 6.5, 6.5, 6, 6, 6, 9.5, 8].map((width) => ({ width }));

  const font = (size: number, bold = false, argb?: string) => ({
    name: "Arial",
    size,
    bold,
    ...(argb ? { color: { argb } } : {}),
  });
  const fill = (argb: string) => ({ type: "pattern" as const, pattern: "solid" as const, fgColor: { argb } });

  // Titres fusionnés sur les 14 colonnes.
  const d = input.data;
  const titles = [
    { text: globalSyntheseTitle(d), size: 14, bold: true },
    { text: input.monthYearLabel, size: 11, bold: true, color: "FF00734A" },
    {
      text: d.header.sector_name
        ? `${d.header.iep_region ? `DREN ${d.header.iep_region} — ` : ""}${
            d.header.single_iep && d.header.iep_name ? `IEPP ${d.header.iep_name} — ` : ""
          }SECTEUR PÉDAGOGIQUE DE ${d.header.sector_name}`
        : d.header.single_iep
          ? `${d.header.iep_region ? `DREN ${d.header.iep_region} — ` : ""}IEPP ${d.header.iep_name}`
          : `DREN ${d.header.iep_region || "—"} — toutes inspections`,
      size: 9.5,
      bold: true,
    },
    {
      text: `${d.schools_count} école(s)${d.provisional_count > 0 ? ` — ⚠ ${d.provisional_count} session(s) en cours (provisoire)` : ""} — Édité le ${todayFr()}`,
      size: 9,
      bold: false,
    },
  ];
  titles.forEach((t, i) => {
    const row = i + 1;
    ws.mergeCells(row, 1, row, COLS);
    const c = ws.getCell(row, 1);
    c.value = t.text;
    c.font = font(t.size, t.bold, t.color);
    c.alignment = { horizontal: "center", vertical: "middle" };
  });

  // En-tête sur 2 lignes (rows 5-6) — fond vert drapeau, blanc gras.
  const headerRow1 = ws.getRow(5);
  const headerRow2 = ws.getRow(6);
  const setHeaderCell = (r: number, col: number, value: string) => {
    const c = ws.getRow(r).getCell(col);
    c.value = value;
    c.font = font(8.5, true, "FFFFFFFF");
    c.fill = fill("FF009E60");
    c.alignment = { horizontal: "center", vertical: "middle", wrapText: true };
    c.border = EXCEL_BOX;
  };
  // Cellules fusionnées verticalement (N°, École, Code, Taux, Moyenne).
  ws.mergeCells(5, 1, 6, 1);
  ws.mergeCells(5, 2, 6, 2);
  ws.mergeCells(5, 3, 6, 3);
  ws.mergeCells(5, 13, 6, 13);
  ws.mergeCells(5, 14, 6, 14);
  setHeaderCell(5, 1, "N°");
  setHeaderCell(5, 2, "ÉCOLE");
  setHeaderCell(5, 3, "CODE");
  setHeaderCell(5, 13, "TAUX RÉUSSITE");
  setHeaderCell(5, 14, "MOY. /20");
  // Groupes G/F/T (EFFECTIF, PRÉSENTS, ADMIS).
  const groups: Array<[string, number]> = [
    ["INSCRITS", 4],
    ["PRÉSENTS", 7],
    ["ADMIS", 10],
  ];
  groups.forEach(([label, col]) => {
    ws.mergeCells(5, col, 5, col + 2);
    setHeaderCell(5, col, label);
    ["G", "F", "T"].forEach((x, i) => setHeaderCell(6, col + i, x));
  });

  // Sections par IEP + sous-totaux + TOTAL (formules visibles + caches).
  type XCell = string | number | { formula: string; result: string | number };
  const writeNumericRow = (
    rowIdx: number,
    values: Array<XCell>,
    opts: { bold?: boolean; bg?: string; white?: boolean; alignLeft?: boolean } = {},
  ) => {
    const row = ws.getRow(rowIdx);
    values.forEach((v, j) => {
      const c = row.getCell(j + 1);
      c.value = v;
      c.font = font(8.5, opts.bold, opts.white ? "FFFFFFFF" : undefined);
      c.alignment = {
        horizontal: j === 1 && opts.alignLeft !== false ? "left" : "center",
        vertical: "middle",
        wrapText: j === 1,
      };
      c.border = EXCEL_BOX;
      if (opts.bg) c.fill = fill(opts.bg);
    });
  };

  const groupsIep = groupByIep(d.schools);
  let rowIdx = 7;
  let n = 0;
  // Plages écoles (première/dernière ligne de chaque section IEP) pour le
  // TOTAL GÉNÉRAL — sommé sur les écoles (les sous-totaux sont exclus).
  const schoolRanges: Array<[number, number]> = [];
  for (const g of groupsIep) {
    // Bande de section IEP (secteur du conseiller en tête le cas échéant).
    ws.mergeCells(rowIdx, 1, rowIdx, COLS);
    const sec = ws.getRow(rowIdx).getCell(1);
    sec.value = sectionBandText(d, g, true);
    sec.font = font(9, true, "FF00734A");
    sec.fill = fill("FFDDF0E6");
    sec.alignment = { horizontal: "left", vertical: "middle" };
    for (let col = 1; col <= COLS; col++) ws.getRow(rowIdx).getCell(col).border = EXCEL_BOX;
    rowIdx += 1;

    const firstSchoolRow = rowIdx;
    for (const r of g.rows) {
      n += 1;
      const zebra = n % 2 === 0 ? "FFE4F4ED" : undefined;
      // FORMULES VISIBLES : T = G + F (inscrits/présents/admis) et
      // TAUX = ADMIS T / PRÉSENTS T — valeur en cache écrite avec chaque
      // formule. La MOYENNE /20 (moyennes normalisées serveur) reste donnée.
      writeNumericRow(
        rowIdx,
        [
          n,
          `${r.school_name}${r.status === "open" ? " (en cours)" : ""}`,
          r.school_code || "—",
          r.inscrits_g,
          r.inscrits_f,
          { formula: `D${rowIdx}+E${rowIdx}`, result: r.inscrits_t },
          r.presents_g,
          r.presents_f,
          { formula: `G${rowIdx}+H${rowIdx}`, result: r.presents_t },
          r.admis_g,
          r.admis_f,
          { formula: `J${rowIdx}+K${rowIdx}`, result: r.admis_t },
          r.presents_t > 0
            ? { formula: `IF(I${rowIdx}=0,"—",L${rowIdx}/I${rowIdx})`, result: r.taux_t / 100 }
            : "—",
          r.presents_t > 0 ? r.moyenne : "—",
        ],
        { bg: zebra, bold: false },
      );
      ws.getRow(rowIdx).getCell(13).numFmt = "0.##%";
      rowIdx += 1;
    }
    const lastSchoolRow = rowIdx - 1;
    schoolRanges.push([firstSchoolRow, lastSchoolRow]);
    const st = g.subtotal;
    const sumCol = (col: string, cached: number): XCell => ({
      formula: `SUM(${col}${firstSchoolRow}:${col}${lastSchoolRow})`,
      result: cached,
    });
    writeNumericRow(
      rowIdx,
      [
        "",
        subtotalLabelText(d, g, groupsIep.length, true),
        "",
        sumCol("D", st.inscrits_g),
        sumCol("E", st.inscrits_f),
        sumCol("F", st.inscrits_t),
        sumCol("G", st.presents_g),
        sumCol("H", st.presents_f),
        sumCol("I", st.presents_t),
        sumCol("J", st.admis_g),
        sumCol("K", st.admis_f),
        sumCol("L", st.admis_t),
        st.presents_t > 0
          ? { formula: `IF(I${rowIdx}=0,"—",L${rowIdx}/I${rowIdx})`, result: st.taux_t / 100 }
          : "—",
        st.presents_t > 0
          ? {
              formula: `IF(SUM(I${firstSchoolRow}:I${lastSchoolRow})=0,"—",SUMPRODUCT(N${firstSchoolRow}:N${lastSchoolRow},I${firstSchoolRow}:I${lastSchoolRow})/SUM(I${firstSchoolRow}:I${lastSchoolRow}))`,
              result: st.moyenne,
            }
          : "—",
      ],
      { bold: true, bg: "FFFDEBDA" },
    );
    ws.getRow(rowIdx).getCell(13).numFmt = "0.##%";
    rowIdx += 1;
  }

  // TOTAL GÉNÉRAL — SOMME sur TOUTES les lignes écoles (plages disjointes
  // par section IEP) ; TAUX et MOYENNE pondérée recalculés sur le même
  // périmètre — chaque agrégat est vérifiable d'un clic.
  const t = d.totals;
  {
    const colSum = (col: string, cached: number): XCell => ({
      formula: `SUM(${schoolRanges.map(([a, b]) => `${col}${a}:${col}${b}`).join(",")})`,
      result: cached,
    });
    const presAll = schoolRanges.map(([a, b]) => `I${a}:I${b}`).join(",");
    const admAll = schoolRanges.map(([a, b]) => `L${a}:L${b}`).join(",");
    const moyProd = schoolRanges
      .map(([a, b]) => `SUMPRODUCT(N${a}:N${b},I${a}:I${b})`)
      .join("+");
    writeNumericRow(
      rowIdx,
      [
        "",
        `TOTAL GÉNÉRAL — ${d.schools_count} ÉCOLE(S)`,
        "",
        colSum("D", t.inscrits_g),
        colSum("E", t.inscrits_f),
        colSum("F", t.inscrits_t),
        colSum("G", t.presents_g),
        colSum("H", t.presents_f),
        colSum("I", t.presents_t),
        colSum("J", t.admis_g),
        colSum("K", t.admis_f),
        colSum("L", t.admis_t),
        t.presents_t > 0
          ? { formula: `IF(I${rowIdx}=0,"—",L${rowIdx}/I${rowIdx})`, result: t.taux_t / 100 }
          : "—",
        t.presents_t > 0
          ? {
              formula: `IF(SUM(${presAll})=0,"—",(${moyProd})/SUM(${presAll}))`,
              result: t.moyenne,
            }
          : "—",
      ],
      { bold: true, bg: "FF009E60", white: true },
    );
    ws.getRow(rowIdx).getCell(13).numFmt = "0.##%";
  }
  rowIdx += 2;

  // Pied : note de bas de document.
  const note = ws.getRow(rowIdx);
  ws.mergeCells(rowIdx, 1, rowIdx, COLS);
  const nc = note.getCell(1);
  nc.value =
    "Admis : moyenne ≥ seuil officiel sur l'échelle propre du niveau (CP /10, CE et CM /20). Moyennes normalisées sur /20 (CP /10 × 2). Les sessions en brouillon ou annulées ne sont pas comptées.";
  nc.font = font(8, false, "FF555555");
  nc.alignment = { horizontal: "left", vertical: "middle", wrapText: true };

  const buf = await wb.xlsx.writeBuffer();
  saveBlob(new Blob([buf], { type: XLSX_MIME }), filename);
}

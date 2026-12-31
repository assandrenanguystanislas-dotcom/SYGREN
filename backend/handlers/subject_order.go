package handlers

// ORDRE PÉDAGOGIQUE DES MATIÈRES SUR LES RELEVÉS DE NOTES
//
// Demande utilisateur : « l'ordre de saisies des notes doit aussi être pareil
// sur les relevés des notes du CP1 au CM2. On doit avoir sur les relevés au
// CP copie, écriture, dictée, expr. écrite, math, dessin, EDHC, lecture,
// poésie/chant. Au CE et au CM on a exploitation de texte, eveil au milieu,
// dictée, mathématiques. Examen blanc CM2 on a exploitation de texte, eveil
// au milieu, dictée, mathématiques, EPS ».
//
// Miroir Go EXACT du module frontend src/lib/subject-order.ts (Task 96) qui
// gouverne déjà la GRILLE DE SAISIE — les relevés répliquent désormais la
// même liste canonique par classe :
//   CP1/CP2         = Copie, Ecriture, Dictée, Expression Ecrites,
//                     Mathématiques, Dessin, EDHC, Lecture, Poesie & Chant
//   CE1/CE2/CM1/CM2 = Exploitation de Texte, Etude du Milieu, Dictée,
//                     Mathématiques (+ EPS — présente uniquement pour CM2,
//                     et seulement en exam blanc : le filtrage est déjà
//                     assuré en amont par computeSessionResults)
//
// Portée volontairement limitée au RELEVÉ DE NOTES (buildReleveData —
// handler générique + portail parent, PDF/Word/Excel du même JSON). Les
// autres documents (synthèses, bulletins A5, fichiers CM2, palmarès)
// conservent leur ordre alphabétique issu du backend : aucune régression
// sur des mises en page déjà validées.
//
// Les matières absentes de la liste canonique (création future par l'admin,
// renommage…) passent en fin de liste dans leur ordre d'entrée : le tri ne
// supprime ni ne masque jamais une matière.

import (
        "sort"
        "strings"
        "unicode"

        "golang.org/x/text/unicode/norm"
)

// Listes canoniques (noms techniques en base — `Etude du Milieu`, `Poesie &
// Chant`, `Expression Ecrites` ; accents/& neutralisés au matching).
var subjectOrderCP = []string{
        "Copie",
        "Ecriture",
        "Dictée",
        "Expression Ecrites",
        "Mathématiques",
        "Dessin",
        "EDHC",
        "Lecture",
        "Poesie & Chant",
}

var subjectOrderCECM = []string{
        "Exploitation de Texte",
        "Etude du Milieu",
        "Dictée",
        "Mathématiques",
        "EPS",
}

// normalizeSubjectNameGo — miroir de normalizeSubjectName (frontend) :
// accents retirés (décomposition NFD), majuscules, tout caractère non
// alphanumérique retiré. « Poesie & Chant » → POESIECHANT,
// « POESIE/CHANT » → POESIECHANT, « Dictée » → DICTEE,
// « Expression Ecrites » → EXPRESSIONECRITES.
func normalizeSubjectNameGo(name string) string {
        decomposed := norm.NFD.String(strings.ToUpper(strings.TrimSpace(name)))
        var b strings.Builder
        for _, r := range decomposed {
                if unicode.Is(unicode.Mn, r) { // marques combinantes = accents
                        continue
                }
                if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
                        b.WriteRune(r)
                }
        }
        return b.String()
}

// Rangs par liste canonique (maps en lecture seule après init).
var (
        releveRankCP   = buildSubjectRank(subjectOrderCP)
        releveRankCECM = buildSubjectRank(subjectOrderCECM)
)

func buildSubjectRank(names []string) map[string]int {
        m := make(map[string]int, len(names)+2)
        for i, n := range names {
                m[normalizeSubjectNameGo(n)] = i
        }
        return m
}

func init() {
        // Alias pédagogiques : libellés oraux usuels différents du nom en base
        // (« Éveil au Milieu » = `Etude du Milieu`, « Expression écrite » =
        // `Expression Ecrites`).
        if r, ok := releveRankCP["EXPRESSIONECRITES"]; ok {
                releveRankCP["EXPRESSIONECRITE"] = r
        }
        if r, ok := releveRankCECM["ETUDEDUMILIEU"]; ok {
                releveRankCECM["EVEILAUMILIEU"] = r
        }
        if r, ok := releveRankCECM["EXPRESSIONECRITES"]; ok {
                releveRankCECM["EXPRESSIONECRITE"] = r
        }
}

// orderSubjectGradesForClass — réordonne les notes par matière d'un élève
// selon l'ordre pédagogique de la classe (même liste que la grille de
// saisie). Tri STABLE : les matières inconnues conservent leur ordre
// d'entrée après les matières canoniques. Classe hors CP1…CM2 → liste
// inchangée (comportement historique).
func orderSubjectGradesForClass(grades []SubjectGrade, className string) []SubjectGrade {
        upper := strings.ToUpper(strings.TrimSpace(className))
        var rank map[string]int
        switch upper {
        case "CP1", "CP2":
                rank = releveRankCP
        case "CE1", "CE2", "CM1", "CM2":
                rank = releveRankCECM
        default:
                return grades
        }
        type indexed struct {
                grade SubjectGrade
                pos   int
                rank  int
        }
        items := make([]indexed, 0, len(grades))
        for i, g := range grades {
                r, ok := rank[normalizeSubjectNameGo(g.SubjectName)]
                if !ok {
                        r = 1000 + i // inconnue → après les canoniques, ordre d'entrée
                }
                items = append(items, indexed{grade: g, pos: i, rank: r})
        }
        sort.SliceStable(items, func(a, b int) bool {
                if items[a].rank != items[b].rank {
                        return items[a].rank < items[b].rank
                }
                return items[a].pos < items[b].pos
        })
        out := make([]SubjectGrade, 0, len(items))
        for _, it := range items {
                out = append(out, it.grade)
        }
        return out
}

// === Plan d'action IEPP — colonnes GARÇONS (section A + B) ===
//
// « ajouter apres la colonne des filles la colonne des garcons, ajouter
// aussi admis(garcons) et % admis (garcons) » : les effectifs garçons
// (inscrits, admis, difficultés, remédiation) sont suivis à l'identique
// des filles ; le pourcentage suit la formule du modèle reçu :
//
//      % Admis (Garçons) = Admis garçons / Garçons inscrits
//
// Test unitaire (sans base) de l'agrégat TOTAL d'un groupe centre —
// les pourcentages sont recalculés sur les effectifs cumulés — et de
// l'exposition JSON du nouveau champ (contrat frontend).
package handlers

import (
        "encoding/json"
        "math"
        "strings"
        "testing"
)

// planRowFixture — une ligne école avec les effectifs fournis.
func planRowFixture(insc, admis, presents [3]int) planSchoolRow {
        row := planSchoolRow{
                SchoolID:    "sch-x",
                SchoolName:  "ÉCOLE X",
                HasData:     true,
                Inscrits:    pdaCountRow{Total: insc[0], Filles: insc[1], Garcons: insc[2]},
                Difficultes: pdaCountRow{Total: 1, Filles: 1, Garcons: 0},
                Disciplines: map[string]*planDisciplineStats{},
        }
        for _, key := range planActionDisciplines {
                row.Disciplines[key] = &planDisciplineStats{
                        Presents: pdaCountRow{Total: presents[0], Filles: presents[1], Garcons: presents[2]},
                        Admis:    pdaCountRow{Total: admis[0], Filles: admis[1], Garcons: admis[2]},
                }
        }
        return row
}

func assertPct(t *testing.T, label string, got, want float64) {
        t.Helper()
        if math.Abs(got-want) > 0.005 {
                t.Fatalf("%s : attendu %.2f, obtenu %.2f", label, want, got)
        }
}

// TestPlanActionAggregateGarconsPct — l'agrégat TOTAL recalcule les trois
// formules du modèle sur les effectifs cumulés (dont % Admis Garçons).
func TestPlanActionAggregateGarconsPct(t *testing.T) {
        // École 1 : 10 inscrits (6 F / 4 G), 8 admis (5 F / 3 G).
        // École 2 : 12 inscrits (6 F / 6 G), 10 admis (5 F / 5 G).
        // TOTAL   : 22 inscrits (12 F / 10 G), 18 admis (10 F / 8 G)
        //   % Admis = 18/22 = 81,82 ; % Filles = 10/12 = 83,33 ; % Garçons = 8/10 = 80,00.
        rows := []planSchoolRow{
                planRowFixture([3]int{10, 6, 4}, [3]int{8, 5, 3}, [3]int{9, 6, 3}),
                planRowFixture([3]int{12, 6, 6}, [3]int{10, 5, 5}, [3]int{11, 6, 5}),
        }
        tot := aggregatePlanRows(rows)

        if tot.Inscrits.Total != 22 || tot.Inscrits.Filles != 12 || tot.Inscrits.Garcons != 10 {
                t.Fatalf("inscrits cumulés : attendu 22/12/10, obtenu %+v", tot.Inscrits)
        }
        disc := tot.Disciplines["exploitation"]
        if disc.Admis.Total != 18 || disc.Admis.Filles != 10 || disc.Admis.Garcons != 8 {
                t.Fatalf("admis cumulés : attendu 18/10/8, obtenu %+v", disc.Admis)
        }
        assertPct(t, "% Admis (Total)", disc.PctAdmis, 81.82)
        assertPct(t, "% Admis (Filles)", disc.PctAdmisFilles, 83.33)
        assertPct(t, "% Admis (Garçons)", disc.PctAdmisGarcons, 80.00)
        // Les 4 disciplines portent les mêmes effectifs (fixture homogène).
        for _, key := range planActionDisciplines {
                if tot.Disciplines[key].PctAdmisGarcons != disc.PctAdmisGarcons {
                        t.Fatalf("discipline %s : %% garçons incohérent (%v)", key, tot.Disciplines[key].PctAdmisGarcons)
                }
        }
        // Garçons zéro : le pourcentage reste 0 (pas de division par zéro).
        zero := aggregatePlanRows([]planSchoolRow{
                planRowFixture([3]int{5, 5, 0}, [3]int{4, 4, 0}, [3]int{5, 5, 0}),
        })
        assertPct(t, "% Admis (Garçons) sans garçon", zero.Disciplines["math"].PctAdmisGarcons, 0)
}

// TestPlanActionJSONGarconsField — le JSON exposé au frontend porte bien
// les effectifs garçons (inscrits, admis, section B) et pct_admis_garcons.
func TestPlanActionJSONGarconsField(t *testing.T) {
        row := planRowFixture([3]int{10, 6, 4}, [3]int{8, 5, 3}, [3]int{9, 6, 3})
        row.Disciplines["exploitation"].PctAdmisGarcons = 75
        payload, err := json.Marshal(row)
        if err != nil {
                t.Fatalf("marshal : %v", err)
        }
        js := string(payload)
        for _, field := range []string{
                `"pct_admis_garcons":75`,
                `"garcons":4`,   // inscrits
                `"garcons":3`,   // admis (discipline)
                `"garcons":0`,   // difficultés
                `"pct_admis_filles"`,
        } {
                if !strings.Contains(js, field) {
                        t.Fatalf("champ %s absent du JSON : %s", field, js)
                }
        }
}

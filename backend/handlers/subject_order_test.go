package handlers

import "testing"

// ORDRE PÉDAGOGIQUE DES MATIÈRES SUR LES RELEVÉS — même liste canonique que
// la grille de saisie (src/lib/subject-order.ts Task 96) répliquée côté Go
// dans buildReleveData. Demande utilisateur : « l'ordre de saisies des notes
// doit aussi être pareil sur les relevés des notes du CP1 au CM2. On doit
// avoir sur les relevés au CP copie, écriture, dictée, expr. écrite, math,
// dessin, EDHC, lecture, poesie/chant. Au CE et au CM on a exploitation de
// texte, eveil au milieu, dictée, mathematiques. Examen blanc CM2 on a
// exploitation de texte, eveil au milieu, dictée, mathematiques, EPS ».

// Les entrées simulent l'ordre ALPHABÉTIQUE produit par computeSessionResults
// (subjects chargés Order("name ASC")).
func alphabeticalSubjects(names []string) []SubjectGrade {
	out := make([]SubjectGrade, 0, len(names))
	for _, n := range names {
		out = append(out, SubjectGrade{SubjectID: n, SubjectName: n})
	}
	return out
}

func subjectNames(grades []SubjectGrade) []string {
	out := make([]string, 0, len(grades))
	for _, g := range grades {
		out = append(out, g.SubjectName)
	}
	return out
}

func assertOrder(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("longueur %d ≠ %d : %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rang %d : '%s' ≠ attendu '%s' (liste obtenue %v)", i, got[i], want[i], got)
		}
	}
}

// CP : ordre saisie = ordre relevé (9 matières, fin de l'ordre alphabétique
// actuel : Copie, Dessin, Dictée, EDHC, Ecriture, Expression Ecrites,
// Lecture, Mathématiques, Poesie & Chant).
func TestSubjectOrderReleveCP(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"Copie", "Dessin", "Dictée", "EDHC", "Ecriture",
		"Expression Ecrites", "Lecture", "Mathématiques", "Poesie & Chant",
	})
	want := []string{
		"Copie", "Ecriture", "Dictée", "Expression Ecrites", "Mathématiques",
		"Dessin", "EDHC", "Lecture", "Poesie & Chant",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CP1")), want)
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CP2")), want)
}

// CE/CM : Exploitation de Texte, Etude du Milieu, Dictée, Mathématiques.
func TestSubjectOrderReleveCECM(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"Dictée", "Etude du Milieu", "Exploitation de Texte", "Mathématiques",
	})
	want := []string{
		"Exploitation de Texte", "Etude du Milieu", "Dictée", "Mathématiques",
	}
	for _, cls := range []string{"CE1", "CE2", "CM1"} {
		assertOrder(t, subjectNames(orderSubjectGradesForClass(in, cls)), want)
	}
}

// Examen blanc CM2 : mêmes 4 matières + EPS EN FIN (EPS chargée par
// computeSessionResults uniquement en exam_blanc CM2 — le tri la place à sa
// position canonique après Mathématiques).
func TestSubjectOrderReleveCM2ExamBlancWithEPS(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"Dictée", "EPS", "Etude du Milieu", "Exploitation de Texte", "Mathématiques",
	})
	want := []string{
		"Exploitation de Texte", "Etude du Milieu", "Dictée",
		"Mathématiques", "EPS",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CM2")), want)
}

// CM2 COMPOSITION : EPS absente (filtrée en amont) — ordre sans EPS.
func TestSubjectOrderReleveCM2CompositionNoEPS(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"Dictée", "Etude du Milieu", "Exploitation de Texte", "Mathématiques",
	})
	want := []string{
		"Exploitation de Texte", "Etude du Milieu", "Dictée", "Mathématiques",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CM2")), want)
}

// Normalisation : casse, accents et séparateurs neutres —
// « POESIE/CHANT » se classe comme « Poesie & Chant »,
// « ÉVEIL AU MILIEU » comme « Etude du Milieu »,
// « Expression écrite » (singulier accentué) comme « Expression Ecrites ».
func TestSubjectOrderReleveNormalization(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"POESIE/CHANT", "ECRITURE", "DICTEE", "Expression écrite",
		"Mathématiques", "dessin", "EDHC", "lecture", "Copie",
	})
	want := []string{
		"Copie", "ECRITURE", "DICTEE", "Expression écrite", "Mathématiques",
		"dessin", "EDHC", "lecture", "POESIE/CHANT",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CP1")), want)

	inCM := alphabeticalSubjects([]string{
		"ÉVEIL AU MILIEU", "EXPLOITATION DE TEXTE", "dictée", "MATHÉMATIQUES",
	})
	wantCM := []string{
		"EXPLOITATION DE TEXTE", "ÉVEIL AU MILIEU", "dictée", "MATHÉMATIQUES",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(inCM, "CE2")), wantCM)
}

// Matière inconnue (création future) : jamais perdue ni masquée — passe en
// fin de liste dans son ordre d'entrée, après les canoniques.
func TestSubjectOrderReleveUnknownSubjectKept(t *testing.T) {
	in := alphabeticalSubjects([]string{
		"Dictée", "Informatique", "Exploitation de Texte", "Mathématiques",
	})
	want := []string{
		"Exploitation de Texte", "Dictée", "Mathématiques", "Informatique",
	}
	assertOrder(t, subjectNames(orderSubjectGradesForClass(in, "CM2")), want)
}

// Classe hors CP1…CM2 (ex. maternelle) : liste inchangée (aucune régression
// sur des classes non couvertes par la demande).
func TestSubjectOrderReleveUnknownClassUnchanged(t *testing.T) {
	in := alphabeticalSubjects([]string{"Zebra", "Alpha", "Médium"})
	got := orderSubjectGradesForClass(in, "Maternelle A")
	assertOrder(t, subjectNames(got), []string{"Zebra", "Alpha", "Médium"})
}

// Caisse à outils : la fonction ne MUTED pas l'entrée (buildReleveData
// réutilise res.SubjectGrades — Total/Average déjà calculés).
func TestSubjectOrderReleveInputNotMutated(t *testing.T) {
	in := alphabeticalSubjects([]string{"Dictée", "Copie"})
	_ = orderSubjectGradesForClass(in, "CP1")
	if in[0].SubjectName != "Dictée" || in[1].SubjectName != "Copie" {
		t.Fatalf("entrée mutée : %v", subjectNames(in))
	}
}

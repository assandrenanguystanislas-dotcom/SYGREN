package handlers

// Task 91-ter — tests de la normalisation matricule + clé d'homonymes.
// Demande utilisateur : « il faut faire attention tenir compte des écritures
// en minuscules ou vice versa, là aussi il y a des doublons » — un matricule
// saisi en minuscules (ou avec espaces/tirets) doit être reconnu ÉGAL à sa
// forme officielle, et deux noms différant seulement par la casse, les
// accents ou les séparateurs doivent être reconnus homonymes.

import "testing"

func TestNormalizeMatricule(t *testing.T) {
	cases := []struct {
		in   string
		want *string
	}{
		{"", nil},
		{"   ", nil},
		{"27725171M", strPtr("27725171M")},
		{"27725171m", strPtr("27725171M")},            // minuscules → majuscules
		{" 27725171m ", strPtr("27725171M")},          // + blancs autour
		{"30032145 R", strPtr("30032145R")},           // espace interne retiré
		{"29158779-v", strPtr("29158779V")},           // tiret interne retiré
		{"3184/R12", strPtr("3184R12")},               // slash retiré
		{"3024_5176.W", strPtr("30245176W")},          // underscore + point retirés
		{"m", strPtr("M")},
		{"---", nil}, // ne devient pas une chaîne vide invalide : que des séparateurs → NULL
	}
	for _, c := range cases {
		got := normalizeMatricule(c.in)
		if c.want == nil {
			if got != nil {
				t.Errorf("normalizeMatricule(%q) = %q, attendu nil", c.in, *got)
			}
			continue
		}
		if got == nil || *got != *c.want {
			t.Errorf("normalizeMatricule(%q) = %v, attendu %q", c.in, got, *c.want)
		}
	}
}

func TestNormNameKeyCasseAccents(t *testing.T) {
	// Chaque paire doit être reconnue IDENTIQUE (casse/accents/séparateurs rabattus).
	same := [][2]string{
		{"KONE Aman", "KONE AMAN"},
		{"KONÉ Aman", "KONE AMAN"},                 // accents
		{"N'GUESSAN Jean", "NGUESSAN Jean"},        // apostrophe
		{"Marie  Deux  Espaces", "Marie Deux Espaces"}, // doubles espaces
		{"KONE/AMAN", "KONE AMAN"},                 // slash (Task 91-ter)
		{"KONE_AMAN", "KONE AMAN"},                 // underscore (Task 91-ter)
		{" Ézéchiel Yann Morel De Brice Zebi ", "EZECHIEL YANN MOREL DE BRICE ZEBI"},
	}
	for _, p := range same {
		if normNameKey(p[0]) != normNameKey(p[1]) {
			t.Errorf("normNameKey(%q) = %q != normNameKey(%q) = %q", p[0], normNameKey(p[0]), p[1], normNameKey(p[1]))
		}
	}
	// Ces deux-là restent DIFFÉRENTS (une lettre diffère vraiment).
	if normNameKey("EMMANUELLA MARIE SHELLA WINNER KPAI") == normNameKey("EMMANUELLE MARIE STELLA WINNER KPAI") {
		t.Errorf("SHELLA et STELLA ne doivent pas être fusionnés")
	}
}

func strPtr(s string) *string { return &s }

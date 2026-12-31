package middleware

import (
	"net/http"
	"strings"

	"sygren-api/models"
)

// ExamBlancScope — examens blancs par CENTRE : périmètre STRICT des deux
// identités connectées PAR CODE (sans compte users — pilule « Examens
// blancs » de l'écran de connexion, entre Admin et Directeur).
//
// Une grande partie des routes GET du backend sont en « lecture ouverte »
// (switch de rôle sans case pour ces rôles techniques). Plutôt que de
// patcher chaque handler, un MIDDLEWARE interdit toute route hors de la
// liste blanche — même pattern que ConseillerScope :
//
//	center_president (code généré d'un président de centre) :
//	  /api/me, /api/me/modules            → profil + nav (profil 404 bénin)
//	  /api/schools, /api/classes          → écoles de SON centre (scope handler)
//	  /api/students                       → élèves de SON centre (scope handler)
//	  /api/sessions, /api/sessions/*      → sessions exam_blanc de SON code
//	                                        (scope handler) ; les écritures
//	                                        restent bloquées par RequireModule
//	  /api/grades, /api/grades/*          → saisie des notes (RequireModule
//	                                        grades:write irréductible + scope
//	                                        handler getSessionForUser)
//	  /api/subjects, /api/grade-scales    → matières + barèmes (lecture)
//	  /api/exam-centers                   → SON centre (scope handler)
//
//	exam_admin (code maître 0011) :
//	  /api/me, /api/me/modules            → profil + nav (profil 404 bénin)
//	  /api/exam-blanc/*                   → gestion des codes des présidents
//	  /api/exam-centers                   → lecture des centres
//
// Tout le reste (résultats, bulletins, palmarès, personnel, PDA,
// utilisateurs…) est REFUSÉ — défaut d'interdiction, jamais l'inverse.
func ExamBlancScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, ok := r.Context().Value(CtxRole).(string)
		if ok && role == models.RoleCenterPresident {
			p := r.URL.Path
			allowed :=
				p == "/api/me" ||
					p == "/api/me/modules" ||
					p == "/api/schools" ||
					p == "/api/classes" ||
					p == "/api/students" ||
					p == "/api/grades" ||
					strings.HasPrefix(p, "/api/grades/") ||
					p == "/api/sessions" ||
					strings.HasPrefix(p, "/api/sessions/") ||
					p == "/api/subjects" ||
					p == "/api/grade-scales" ||
					p == "/api/exam-centers"
			if !allowed {
				JSONError(w, "accès refusé : le président de centre accède uniquement à la saisie des notes d'examen blanc de son centre", http.StatusForbidden)
				return
			}
		} else if ok && role == models.RoleExamAdmin {
			p := r.URL.Path
			allowed :=
				p == "/api/me" ||
					p == "/api/me/modules" ||
					strings.HasPrefix(p, "/api/exam-blanc/") ||
					p == "/api/exam-centers"
			if !allowed {
				JSONError(w, "accès refusé : l'espace « Examens blancs » (code 0011) gère uniquement les centres d'examens et les codes des présidents", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

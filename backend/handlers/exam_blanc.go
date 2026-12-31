package handlers

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"

	"sygren-api/config"
	"sygren-api/database"
	"sygren-api/middleware"
	"sygren-api/models"
	"sygren-api/utils"

	"github.com/go-chi/chi/v5"
)

// === Examens blancs PAR CENTRE — codes d'accès des présidents ===
//
// Flux demandé (« saisie des notes examens blancs ») :
//  1. l'admin / l'admin IEP (ou le titulaire du code maître 0011 via la
//     pilule « Examens blancs ») ouvre l'écran « Centres d'examens » :
//     choisir une session d'examen blanc, la bande déroulante « Nom et
//     prénoms » (présidents désignés parmi les directeurs), le centre ;
//  2. dès que le centre est choisi, un NOUVEAU CODE est généré et affiché
//     à l'écran — il permet à chaque président de centre d'accéder à SON
//     centre (pilule « Examens blancs » de l'écran de connexion) ;
//  3. le code n'est PLUS VALABLE une fois la session terminée (contrôle
//     serveur dynamique : aucune session exam_blanc ouverte du groupe
//     parmi les écoles du centre → login refusé, écritures refusées) ;
//  4. à la fin de la session, chaque directeur retrouve les notes de SES
//     élèves (les notes sont saisies dans les sessions exam_blanc de son
//     école — visibilité normale du module Évaluations).
//
// RBAC :
//   - POST /api/auth/exam-blanc                 : PUBLIC (login par code)
//   - GET  /api/exam-blanc/groups               : admin, inspector, exam_admin
//   - GET  /api/exam-blanc/presidents           : admin, inspector, exam_admin
//   - POST /api/exam-blanc/codes                : admin, inspector, exam_admin
//   - GET  /api/exam-blanc/codes                : admin, inspector, exam_admin
//   - DELETE /api/exam-blanc/codes/{id}         : admin, inspector, exam_admin
//
// Périmètre inspector : les sessions/écoles/centres de SON IEP.
// exam_admin (code maître 0011) et admin : périmètre national.

// MASTER_EXAM_CODE — code d'accès maître de l'écran « Examens blancs »
// (pilule insérée ENTRE Admin et Directeur à l'écran de connexion).
const MASTER_EXAM_CODE = "0011"

// examAdminIdentity — identifiant technique du titulaire du code maître
// (aucun compte users : identité portée par le token seul).
const examAdminIdentity = "exam-admin-0011"

// ctxCenterID — centre d'examen du président connecté par code (vide pour
// tous les autres rôles).
func ctxCenterID(r *http.Request) string {
	if v, ok := r.Context().Value(middleware.CtxCenterID).(string); ok {
		return v
	}
	return ""
}

// ctxExamCode — recharge le code du président DEPUIS LA BASE à chaque
// appel (source de vérité : révocation et statut effectifs immédiatement).
// nil si le rôle n'est pas center_president ou si le code a disparu.
func ctxExamCode(r *http.Request) *models.ExamCenterCode {
	if ctxRole(r) != models.RoleCenterPresident {
		return nil
	}
	var code models.ExamCenterCode
	if err := database.DB.First(&code, "id = ?", ctxUserID(r)).Error; err != nil {
		return nil
	}
	if code.Status != "active" {
		return nil
	}
	return &code
}

// examBlancOpenSessions — mesure de validité du code : 1 si LA session
// Examen Blanc GLOBALE du groupe (année, numéro) est dans sa phase de
// saisie (statut open ou closed — la saisie ferme à la validation) ET que
// le centre y est OUVERT (participation session_exam_centers), 0 sinon —
// « une fois la session terminée ce code n'est plus valable ».
func examBlancOpenSessions(centerID string, year, evalNumber int) int64 {
	var n int64
	database.DB.Model(&models.EvaluationSession{}).
		Where("school_id = '' AND eval_type = ? AND year = ? AND eval_number = ?", "exam_blanc", year, evalNumber).
		Where("status IN ?", []string{"open", "closed"}).
		Where("cancelled_at IS NULL").
		Where("id IN (SELECT session_id FROM session_exam_centers WHERE exam_center_id = ?)", centerID).
		Count(&n)
	return n
}

// centerSchoolIDs — IDs des écoles rattachées au centre d'examen.
func centerSchoolIDs(centerID string) []string {
	var ids []string
	database.DB.Model(&models.School{}).
		Where("exam_center_id = ?", centerID).
		Pluck("id", &ids)
	return ids
}

// ExamBlancLoginRequest — corps du login par code.
type ExamBlancLoginRequest struct {
	Code string `json:"code"`
}

// ExamBlancUser — profil minimal renvoyé au frontend pour les rôles par
// code (mêmes clés essentielles que models.User — compatible type User du
// frontend : id, full_name, role, active, created_at, updated_at).
type ExamBlancUser struct {
	ID        string    `json:"id"`
	FullName  string    `json:"full_name"`
	Role      string    `json:"role"`
	IEPID     *string   `json:"iep_id,omitempty"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ExamBlancLoginResponse — réponse du login par code.
type ExamBlancLoginResponse struct {
	Token        string        `json:"token"`
	User         ExamBlancUser `json:"user"`
	CenterID     string        `json:"center_id,omitempty"`
	CenterName   string        `json:"center_name,omitempty"`
	SessionMonth int           `json:"session_month,omitempty"`
	SessionYear  int           `json:"session_year,omitempty"`
	EvalNumber   int           `json:"eval_number,omitempty"`
	OpenSessions int64         `json:"open_sessions"`
}

// ExamBlancLogin — POST /api/auth/exam-blanc {code} (route publique).
//
//   - code == 0011 → rôle exam_admin : écran de gestion « Centres
//     d'examens » (génération des codes des présidents) ;
//   - code actif d'un président → rôle center_president portant SON centre,
//     SON groupe de session (année + numéro) et SON nom ; refusé si la
//     session est terminée (« une fois la session terminée ce code n'est
//     plus valable »).
func ExamBlancLogin(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ExamBlancLoginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(req.Code)
		if code == "" {
			middleware.JSONError(w, "code d'accès requis", http.StatusBadRequest)
			return
		}

		// === Code maître 0011 → exam_admin ===
		if code == MASTER_EXAM_CODE {
			token, err := utils.GenerateToken(cfg.JWTSecret, examAdminIdentity, models.RoleExamAdmin, "", "")
			if err != nil {
				middleware.JSONError(w, "erreur génération token", http.StatusInternalServerError)
				return
			}
			adminID := examAdminIdentity
			_ = database.DB.Create(&models.AuditLog{
				ActorID:    &adminID,
				ActorRole:  models.RoleExamAdmin,
				Action:     "auth.exam_blanc_login",
				EntityType: "exam_admin",
				EntityID:   &adminID,
				Details:    `{"method":"master_code_0011"}`,
				IP:         getClientIP(r),
				UserAgent:  r.UserAgent(),
			}).Error
			jsonResponse(w, http.StatusOK, ExamBlancLoginResponse{
				Token: token,
				User: ExamBlancUser{
					ID:        examAdminIdentity,
					FullName:  "Administration Examens Blancs",
					Role:      models.RoleExamAdmin,
					Active:    true,
					CreatedAt: time.Now(),
					UpdatedAt: time.Now(),
				},
			})
			return
		}

		// === Code d'un président de centre ===
		var codeRow models.ExamCenterCode
		if err := database.DB.Where("code = ? AND status = ?", code, "active").First(&codeRow).Error; err != nil {
			middleware.JSONError(w, "code d'accès invalide", http.StatusUnauthorized)
			return
		}

		open := examBlancOpenSessions(codeRow.CenterID, codeRow.SessionYear, codeRow.EvalNumber)
		if open == 0 {
			middleware.JSONError(w, "code plus valable : la session d'examen blanc est terminée ou pas encore ouverte", http.StatusForbidden)
			return
		}

		var center models.ExamCenter
		centerName := ""
		if err := database.DB.First(&center, "id = ?", codeRow.CenterID).Error; err == nil {
			centerName = center.Name
		}

		token, err := utils.GenerateToken(cfg.JWTSecret, codeRow.ID, models.RoleCenterPresident, "", codeRow.IEPID)
		if err != nil {
			middleware.JSONError(w, "erreur génération token", http.StatusInternalServerError)
			return
		}

		actorID := codeRow.ID
		_ = database.DB.Create(&models.AuditLog{
			ActorID:    &actorID,
			ActorRole:  models.RoleCenterPresident,
			Action:     "auth.exam_blanc_login",
			EntityType: "exam_center_code",
			EntityID:   &actorID,
			Details:    fmt.Sprintf(`{"center_id":%q,"session_year":%d,"eval_number":%d}`, codeRow.CenterID, codeRow.SessionYear, codeRow.EvalNumber),
			IP:         getClientIP(r),
			UserAgent:  r.UserAgent(),
		}).Error

		jsonResponse(w, http.StatusOK, ExamBlancLoginResponse{
			Token: token,
			User: ExamBlancUser{
				ID:        codeRow.ID,
				FullName:  codeRow.PresidentName,
				Role:      models.RoleCenterPresident,
				IEPID:     &codeRow.IEPID,
				Active:    true,
				CreatedAt: codeRow.CreatedAt,
				UpdatedAt: codeRow.UpdatedAt,
			},
			CenterID:     codeRow.CenterID,
			CenterName:   centerName,
			SessionMonth: codeRow.SessionMonth,
			SessionYear:  codeRow.SessionYear,
			EvalNumber:   codeRow.EvalNumber,
			OpenSessions: open,
		})
	}
}

// examBlancScope — périmètre (admin/exam_admin = tout, inspector = son IEP).
// Renvoie (iepID, ok) : ok=false → 403 déjà écrite.
func examBlancScope(w http.ResponseWriter, r *http.Request) (string, bool) {
	role := ctxRole(r)
	switch role {
	case models.RoleAdmin, models.RoleExamAdmin:
		return "", true
	case models.RoleInspector:
		return ctxIEPID(r), true
	default:
		middleware.JSONError(w, "accès refusé", http.StatusForbidden)
		return "", false
	}
}

// ExamBlancGroupRequest — payload de génération d'un code.
type ExamBlancCodeRequest struct {
	SessionYear   int    `json:"session_year"`
	EvalNumber    int    `json:"eval_number"`
	CenterID      string `json:"center_id"`
	PresidentName string `json:"president_name"`
}

// ExamBlancCodeWithDetails — code enrichi pour l'écran de gestion.
type ExamBlancCodeWithDetails struct {
	models.ExamCenterCode
	CenterName   string `json:"center_name"`
	OpenSessions int64  `json:"open_sessions"`
	// Validité calculée : active + au moins une session ouverte.
	Expired bool `json:"expired"`
}

// ListExamBlancGroups — GET /api/exam-blanc/groups
// Groupes de sessions d'examen blanc disponibles (année + numéro),
// avec le nombre de sessions et le nombre d'entre elles encore ouvertes.
func ListExamBlancGroups(w http.ResponseWriter, r *http.Request) {
	if _, ok := examBlancScope(w, r); !ok {
		return
	}

	// Les sessions Examen Blanc sont GLOBALES (« une seule session concerne
	// tous les centres donc toutes les écoles ») — school_id vide. Les
	// groupes (année + numéro) sont donc visibles de tout le périmètre de
	// gestion ; le périmètre de l'admin IEP s'applique aux CENTRES (via
	// ListExamCenters) et aux écoles de ceux-ci.
	query := database.DB.Model(&models.EvaluationSession{}).
		Where("school_id = '' AND eval_type = ?", "exam_blanc")

	var rows []struct {
		SessionYear int    `json:"session_year"`
		EvalNumber  int    `json:"eval_number"`
		Month       int    `json:"month"`
		Count       int64  `json:"session_count"`
		OpenCount   int64  `json:"open_count"`
		Schools     string `json:"school_names"`
	}
	if err := query.
		Select("evaluation_sessions.year AS session_year, evaluation_sessions.eval_number, MIN(evaluation_sessions.month) AS month, COUNT(*) AS count, SUM(CASE WHEN evaluation_sessions.status IN ('open','closed') AND evaluation_sessions.cancelled_at IS NULL THEN 1 ELSE 0 END) AS open_count, '' AS school_names").
		Group("evaluation_sessions.year, evaluation_sessions.eval_number").
		Order("evaluation_sessions.year DESC, evaluation_sessions.eval_number DESC").
		Scan(&rows).Error; err != nil {
		middleware.JSONError(w, "erreur récupération des sessions d'examen blanc", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"groups": rows,
		"count":  len(rows),
	})
}

// ListExamBlancPresidents — GET /api/exam-blanc/presidents
// Bande déroulante « Nom et prénoms » : les DIRECTEURS actifs du périmètre
// (l'IEP pour l'admin IEP, tous pour le Super Admin et le code maître) —
// le président d'un centre d'examen est désigné parmi eux.
func ListExamBlancPresidents(w http.ResponseWriter, r *http.Request) {
	iepID, ok := examBlancScope(w, r)
	if !ok {
		return
	}

	query := database.DB.Model(&models.User{}).
		Joins("JOIN schools ON schools.id = users.school_id").
		Where("users.role = ? AND users.active = ?", models.RoleDirector, true)
	if iepID != "" {
		query = query.Where("schools.iep_id = ?", iepID)
	}

	var rows []struct {
		ID         string `json:"id"`
		FullName   string `json:"full_name"`
		SchoolName string `json:"school_name"`
	}
	if err := query.
		Select("users.id, users.full_name, schools.name AS school_name").
		Order("users.full_name ASC").
		Scan(&rows).Error; err != nil {
		middleware.JSONError(w, "erreur récupération des présidents", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"presidents": rows,
		"count":      len(rows),
	})
}

// generateExamCode — code numérique à 6 chiffres unique parmi les codes
// actifs (l'index unique partiel sert de filet anti-course critique).
func generateExamCode() (string, error) {
	for attempt := 0; attempt < 10; attempt++ {
		n, err := rand.Int(rand.Reader, big.NewInt(900000))
		if err != nil {
			return "", err
		}
		code := fmt.Sprintf("%06d", 100000+int(n.Int64()))
		var count int64
		database.DB.Model(&models.ExamCenterCode{}).
			Where("code = ? AND status = ?", code, "active").
			Count(&count)
		if count == 0 {
			return code, nil
		}
	}
	return "", fmt.Errorf("impossible de générer un code unique")
}

// CreateExamBlancCode — POST /api/exam-blanc/codes
// Génère le code du président : (session année+numéro, centre, président).
// Garantit que les écoles du centre possèdent leur session exam_blanc du
// groupe (création automatique des manquantes, copie des paramètres de la
// session de référence, exemption automatique des classes non-CM2).
func CreateExamBlancCode(w http.ResponseWriter, r *http.Request) {
	iepID, ok := examBlancScope(w, r)
	if !ok {
		return
	}
	var req ExamBlancCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
		return
	}
	req.PresidentName = strings.TrimSpace(req.PresidentName)
	if req.SessionYear < 2020 || req.EvalNumber < 1 || req.CenterID == "" || req.PresidentName == "" {
		middleware.JSONError(w, "session (année + numéro), centre et nom du président requis", http.StatusBadRequest)
		return
	}

	// Le centre doit exister (et appartenir à l'IEP de l'admin IEP).
	var center models.ExamCenter
	if err := database.DB.First(&center, "id = ?", req.CenterID).Error; err != nil {
		middleware.JSONError(w, "centre d'examen introuvable", http.StatusNotFound)
		return
	}
	if iepID != "" && center.IEPID != iepID {
		middleware.JSONError(w, "accès refusé : ce centre appartient à une autre IEP", http.StatusForbidden)
		return
	}

	// LA session Examen Blanc GLOBALE du groupe (année + numéro) doit
	// exister et être dans sa phase de saisie (« une seule session concerne
	// tous les centres donc toutes les écoles »). Elle est créée par
	// CreateSession (module Évaluations > Sessions).
	var ref models.EvaluationSession
	if err := database.DB.
		Where("school_id = '' AND eval_type = ? AND year = ? AND eval_number = ?",
			"exam_blanc", req.SessionYear, req.EvalNumber).
		First(&ref).Error; err != nil {
		middleware.JSONError(w, fmt.Sprintf("aucune session Examen Blanc N°%d — %d : créez d'abord LA session globale (module Évaluations > Sessions)", req.EvalNumber, req.SessionYear), http.StatusBadRequest)
		return
	}
	switch ref.Status {
	case "open", "closed":
		// phase de saisie — OK
	default:
		middleware.JSONError(w, "session Examen Blanc N°"+fmt.Sprint(req.EvalNumber)+" "+ref.Status+" : le code n'est délivrable que pendant la phase de saisie de la session", http.StatusConflict)
		return
	}

	// OUVERTURE DU CENTRE dans la session (même mécanique que le bouton
	// « Ouvrir le centre » du chef) : participation session_exam_centers
	// (unique par session+centre, ré-ouvrir corrige le nom), nom du président
	// propagé au centre (exam_centers.chef_centre_name — il signe les
	// relevés), ENCLENCHEMENT des écoles du centre (exemption auto des
	// classes non-CM2 — leurs élèves CM2 deviennent saisissables). Le code
	// généré n'ouvre donc pas seulement l'accès : il met le centre en état
	// de saisie pour son président.
	var sec models.SessionExamCenter
	if err := database.DB.First(&sec, "session_id = ? AND exam_center_id = ?",
		ref.ID, center.ID).Error; err != nil {
		sec = models.SessionExamCenter{
			SessionID:      ref.ID,
			ExamCenterID:   center.ID,
			ChefCentreName: req.PresidentName,
			OpenedAt:       time.Now(),
			OpenedBy:       ctxUserID(r),
		}
		if err := database.DB.Create(&sec).Error; err != nil {
			middleware.JSONError(w, "erreur ouverture du centre", http.StatusInternalServerError)
			return
		}
		log.Printf("[EXAM-BLANC] CENTRE OUVERT %s (%s) dans la session globale %s — président %s",
			center.Name, center.ID, ref.ID, req.PresidentName)
	} else {
		sec.ChefCentreName = req.PresidentName
		sec.OpenedBy = ctxUserID(r)
		sec.UpdatedAt = time.Now()
		if err := database.DB.Save(&sec).Error; err != nil {
			middleware.JSONError(w, "erreur mise à jour de l'ouverture", http.StatusInternalServerError)
			return
		}
		log.Printf("[EXAM-BLANC] CENTRE %s (%s) : président mis à jour (%s) — session %s",
			center.Name, center.ID, req.PresidentName, ref.ID)
	}
	if err := database.DB.Model(&models.ExamCenter{}).
		Where("id = ?", center.ID).
		Update("chef_centre_name", req.PresidentName).Error; err != nil {
		middleware.JSONError(w, "erreur enregistrement du président au niveau du centre", http.StatusInternalServerError)
		return
	}
	exempted := int64(0)
	var schools []models.School
	database.DB.Where("exam_center_id = ?", center.ID).Order("name ASC").Find(&schools)
	for _, sc := range schools {
		exempted += exemptNonCm2Classes(ref.ID, sc.ID)
	}

	code, err := generateExamCode()
	if err != nil {
		middleware.JSONError(w, "erreur génération du code", http.StatusInternalServerError)
		return
	}
	createdBy := ctxUserID(r)
	row := models.ExamCenterCode{
		Code:          code,
		CenterID:      center.ID,
		IEPID:         center.IEPID,
		PresidentName: req.PresidentName,
		SessionMonth:  ref.Month,
		SessionYear:   req.SessionYear,
		EvalNumber:    req.EvalNumber,
		Status:        "active",
		CreatedBy:     &createdBy,
	}
	if err := database.DB.Create(&row).Error; err != nil {
		middleware.JSONError(w, "erreur enregistrement du code (réessayez)", http.StatusInternalServerError)
		return
	}

	codeEntity := row.ID
	LogAction(r, "exam_blanc.code_created", "exam_center_code", &codeEntity,
		fmt.Sprintf(`{"center_id":%q,"code_created":true,"center_opened":true,"exempted_classes":%d}`, center.ID, exempted))

	jsonResponse(w, http.StatusCreated, map[string]interface{}{
		"code":            row,
		"center_name":     center.Name,
		"center_opened":   true,
		"schools_count":   len(schools),
		"exempted_classes": exempted,
		"open_sessions":   examBlancOpenSessions(center.ID, req.SessionYear, req.EvalNumber),
	})
}

// ListExamBlancCodes — GET /api/exam-blanc/codes
// Codes générés du périmètre, du plus récent au plus ancien (200 max),
// avec le nom du centre et la validité calculée (session encore ouverte ?).
func ListExamBlancCodes(w http.ResponseWriter, r *http.Request) {
	iepID, ok := examBlancScope(w, r)
	if !ok {
		return
	}

	query := database.DB.Model(&models.ExamCenterCode{})
	if iepID != "" {
		query = query.Where("iep_id = ?", iepID)
	}
	var codes []models.ExamCenterCode
	if err := query.Order("created_at DESC").Limit(200).Find(&codes).Error; err != nil {
		middleware.JSONError(w, "erreur récupération des codes", http.StatusInternalServerError)
		return
	}

	// Noms des centres (1 requête IN — pattern anti-N+1).
	centerNames := make(map[string]string, len(codes))
	centerIDs := make([]string, 0, len(codes))
	seen := make(map[string]bool, len(codes))
	for _, c := range codes {
		if !seen[c.CenterID] {
			seen[c.CenterID] = true
			centerIDs = append(centerIDs, c.CenterID)
		}
	}
	if len(centerIDs) > 0 {
		var centers []models.ExamCenter
		database.DB.Where("id IN ?", centerIDs).Find(&centers)
		for _, c := range centers {
			centerNames[c.ID] = c.Name
		}
	}

	result := make([]ExamBlancCodeWithDetails, 0, len(codes))
	for _, c := range codes {
		open := examBlancOpenSessions(c.CenterID, c.SessionYear, c.EvalNumber)
		result = append(result, ExamBlancCodeWithDetails{
			ExamCenterCode: c,
			CenterName:     centerNames[c.CenterID],
			OpenSessions:   open,
			Expired:        open == 0,
		})
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"codes": result,
		"count": len(result),
	})
}

// RevokeExamBlancCode — DELETE /api/exam-blanc/codes/{id}
// Révocation MANUELLE avant la clôture (perte du code, mauvaise personne…).
// La fin de session invalide le code automatiquement (contrôle dynamique).
func RevokeExamBlancCode(w http.ResponseWriter, r *http.Request) {
	iepID, ok := examBlancScope(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	var code models.ExamCenterCode
	if err := database.DB.First(&code, "id = ?", id).Error; err != nil {
		middleware.JSONError(w, "code introuvable", http.StatusNotFound)
		return
	}
	if iepID != "" && code.IEPID != iepID {
		middleware.JSONError(w, "accès refusé : ce code appartient à une autre IEP", http.StatusForbidden)
		return
	}
	code.Status = "revoked"
	if err := database.DB.Save(&code).Error; err != nil {
		middleware.JSONError(w, "erreur révocation", http.StatusInternalServerError)
		return
	}
	revokedEntity := code.ID
	LogAction(r, "exam_blanc.code_revoked", "exam_center_code", &revokedEntity, `{"revoked":true}`)
	jsonResponse(w, http.StatusOK, map[string]string{"status": "revoked"})
}

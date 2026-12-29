package handlers

import (
        "encoding/json"
        "net/http"

        "sygren-api/database"
        "sygren-api/middleware"
        "sygren-api/models"

        "github.com/go-chi/chi/v5"
)

// === Directors — Gestion des directeurs d'école (comptes utilisateurs + affectation) ===
// Accès :
//   - admin : tous les directeurs (CRUD)
//   - inspector : directeurs des écoles de son IEP (lecture seule)
//
// Un directeur est un User avec role=director et school_id pointant vers
// l'école qu'il dirige (relation 1-1 : un directeur par école).

// DirectorWithDetails — directeur enrichi
type DirectorWithDetails struct {
        models.User
        SchoolName string `json:"school_name,omitempty"`
        IEPName    string `json:"iep_name,omitempty"`
}

// ListDirectors returns directors (role=director) filtered by scope.
func ListDirectors(w http.ResponseWriter, r *http.Request) {
        role := ctxRole(r)
        query := database.DB.Model(&models.User{}).Where("role = ?", models.RoleDirector)

        // Isolation des données (demande utilisateur) :
        //   - director  : ne voit que SON PROPRE compte (l'onglet Directeurs
        //     ne lui expose plus les directeurs des autres écoles) ;
        //   - teacher / parent : accès refusé (v4 — l'adjoint(e) ne consulte
        //     PAS les comptes directeurs, pas même celui de son école) ;
        //   - inspector : directeurs des écoles de SON IEP ;
        //   - admin     : tous les directeurs.
        switch role {
        case "director":
                query = query.Where("id = ?", ctxUserID(r))
        case models.RoleTeacher, models.RoleParent:
                middleware.JSONError(w, "accès refusé : les directeurs d'école ne sont pas accessibles depuis ce compte", http.StatusForbidden)
                return
        case "inspector":
                iepID := ctxIEPID(r)
                if iepID == "" {
                        jsonResponse(w, http.StatusOK, map[string]interface{}{"directors": []interface{}{}, "count": 0})
                        return
                }
                query = query.
                        Joins("JOIN schools ON schools.id = users.school_id").
                        Where("schools.iep_id = ?", iepID)
        }

        var directors []models.User
        if err := query.Order("full_name ASC").Find(&directors).Error; err != nil {
                middleware.JSONError(w, "erreur récupération directeurs", http.StatusInternalServerError)
                return
        }

        result := make([]DirectorWithDetails, 0, len(directors))
        for _, d := range directors {
                var det DirectorWithDetails
                det.User = d
                // Nom de l'école + IEP
                if d.SchoolID != nil {
                        var school models.School
                        if err := database.DB.First(&school, "id = ?", *d.SchoolID).Error; err == nil {
                                det.SchoolName = school.Name
                                var iep models.IEP
                                if err := database.DB.First(&iep, "id = ?", school.IEPID).Error; err == nil {
                                        det.IEPName = iep.Name
                                }
                        }
                }
                result = append(result, det)
        }

        jsonResponse(w, http.StatusOK, map[string]interface{}{
                "directors": result,
                "count":     len(result),
        })
}

// CreateDirectorRequest — payload pour créer un compte directeur
type CreateDirectorRequest struct {
        FullName string  `json:"full_name"`
        Phone    *string `json:"phone,omitempty"`
        Email    *string `json:"email,omitempty"`
        Password string  `json:"password"`
        SchoolID *string `json:"school_id,omitempty"` // école dirigée (optionnel à la création, mais recommandé)
        // Dossier personnel (état nominatif) — optionnel, voir personnel.go
        Personnel *PersonnelDossierInput `json:"personnel,omitempty"`
}

// CreateDirector creates a director account.
func CreateDirector(w http.ResponseWriter, r *http.Request) {
        var req CreateDirectorRequest
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        if req.FullName == "" {
                middleware.JSONError(w, "full_name requis", http.StatusBadRequest)
                return
        }
        // Au moins un identifiant de connexion (téléphone OU email — cahier des charges §4.1)
        if (req.Phone == nil || *req.Phone == "") && (req.Email == nil || *req.Email == "") {
                middleware.JSONError(w, "au moins un email ou téléphone est requis", http.StatusBadRequest)
                return
        }
        // Task 25 — mot de passe STANDARD = numéro de téléphone — v27 :
        // DÉSORMAIS TOUJOURS. Diagnostic 2026-10-13 : des directeurs créés
        // avec un mot de passe personnalisé (champ « password » des écrans de
        // création / auto-inscription) ne pouvaient plus se connecter au
        // standard « code école + téléphone » (108 comptes touchés, dont des
        // directeurs ayant eux-mêmes demandé une réinitialisation dans la
        // foulée). Le téléphone est donc REQUIS (identifiant + mot de passe
        // standard) et le mot de passe à la création lui est TOUJOURS égal —
        // modifiable ensuite via « Modifier votre mot de passe ».
        // (req.Password éventuellement transmis est ignoré — compat API.)
        if req.Phone == nil || *req.Phone == "" {
                middleware.JSONError(w,
                        "téléphone requis : il sert d'identifiant ET de mot de passe standard (modifiable ensuite via « Modifier votre mot de passe »)",
                        http.StatusBadRequest)
                return
        }
        _ = req.Password
        req.Password = *req.Phone

        // Vérifier l'unicité du téléphone/email
        if req.Email != nil && *req.Email != "" {
                var count int64
                database.DB.Model(&models.User{}).Where("email = ?", *req.Email).Count(&count)
                if count > 0 {
                        middleware.JSONError(w, "cet email est déjà utilisé", http.StatusConflict)
                        return
                }
        }
        if req.Phone != nil && *req.Phone != "" {
                var count int64
                database.DB.Model(&models.User{}).Where("phone = ?", *req.Phone).Count(&count)
                if count > 0 {
                        middleware.JSONError(w, "ce numéro de téléphone est déjà utilisé", http.StatusConflict)
                        return
                }
        }

        // Vérifier que l'école existe si school_id fourni (évite directeur orphelin)
        if req.SchoolID != nil && *req.SchoolID != "" {
                var school models.School
                if err := database.DB.First(&school, "id = ?", *req.SchoolID).Error; err != nil {
                        middleware.JSONError(w, "école introuvable — créez l'école avant d'y affecter un directeur", http.StatusBadRequest)
                        return
                }
                // Vérifier qu'aucun autre directeur n'est déjà affecté à cette école
                var existing int64
                database.DB.Model(&models.User{}).
                        Where("role = ? AND school_id = ? AND active = ?", models.RoleDirector, *req.SchoolID, true).
                        Count(&existing)
                if existing > 0 {
                        middleware.JSONError(w, "cette école a déjà un directeur actif — désactivez-le ou modifiez-le avant d'en affecter un nouveau", http.StatusConflict)
                        return
                }
        }

        // Restauration (correctif accès) : si un directeur SUPPRIMÉ
        // (soft-delete) porte déjà ce téléphone/email, on le restaure
        // au lieu d'insérer (la contrainte unique DB le refuserait).
        if restored, ok := restoreSoftDeletedUser(models.RoleDirector, req.FullName, req.Phone, req.Email, req.SchoolID, req.Password, nil); ok {
                if req.Personnel != nil {
                        if err := req.Personnel.applyTo(restored); err != nil {
                                middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                                return
                        }
                        if err := database.DB.Unscoped().Save(restored).Error; err != nil {
                                middleware.JSONError(w, "erreur mise à jour directeur restauré", http.StatusInternalServerError)
                                return
                        }
                }
                restored.Password = ""
                jsonResponse(w, http.StatusCreated, restored)
                return
        }

        director := models.User{
                FullName: req.FullName,
                Phone:    req.Phone,
                Email:    req.Email,
                Role:     models.RoleDirector,
                SchoolID: req.SchoolID,
                Active:   true,
        }
        // Copie en clair de contrôle maintenue (SetPassword — standard
        // téléphone à la création, cf. doctrine Task 25/26)
        if err := director.SetPassword(req.Password); err != nil {
                middleware.JSONError(w, "erreur hashage mot de passe", http.StatusInternalServerError)
                return
        }
        if req.Personnel != nil {
                if err := req.Personnel.applyTo(&director); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
        }
        if err := database.DB.Create(&director).Error; err != nil {
                middleware.JSONError(w, "erreur création directeur", http.StatusInternalServerError)
                return
        }
        director.Password = ""
        jsonResponse(w, http.StatusCreated, director)
}

// UpdateDirector updates a director account.
func UpdateDirector(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        var req struct {
                FullName string  `json:"full_name,omitempty"`
                Phone    *string `json:"phone,omitempty"`
                Email    *string `json:"email,omitempty"`
                Password string  `json:"password,omitempty"`
                SchoolID *string `json:"school_id,omitempty"`
                Active   *bool   `json:"active,omitempty"`
                // === Chef de centre (examens blancs) ===
                // Désignation administrative : centre d'examen dont l'utilisateur est
                // CHEF DE CENTRE ("" = retirer la désignation, absent = inchangé).
                // Un chef de centre ne voit dans les FICHIERS CM2 que les écoles de
                // son centre. Réservé à l'admin / l'Admin IEP.
                ExamCenterID *string `json:"exam_center_id,omitempty"`
                // Dossier personnel (état nominatif) — nil = non touché,
                // non-nil = mise à jour complète (voir personnel.go)
                Personnel *PersonnelDossierInput `json:"personnel,omitempty"`
        }
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                middleware.JSONError(w, "payload invalide", http.StatusBadRequest)
                return
        }
        var director models.User
        if err := database.DB.First(&director, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "directeur introuvable", http.StatusNotFound)
                return
        }

        // v4 — Périmètre de modification selon le rôle (la matrice accorde
        // l'écriture à director ; le handler borne le champ d'action) :
        //   - director : modifie UNIQUEMENT son propre compte ; ni réaffectation
        //     d'école, ni changement de statut (auto-désactivation impossible) ;
        //   - teacher  : JAMAIS — l'adjoint(e) ne modifie pas le compte d'un
        //     directeur (403 inconditionnel, défense en profondeur : la matrice
        //     v4 lui ferme users.directors, mais elle reste modifiable à chaud).
        role := ctxRole(r)
        switch role {
        case "director":
                if id != ctxUserID(r) {
                        middleware.JSONError(w, "accès refusé : un directeur ne peut modifier que son propre compte", http.StatusForbidden)
                        return
                }
        case models.RoleTeacher:
                middleware.JSONError(w, "accès refusé : un adjoint(e) au directeur ne peut pas modifier le compte d'un directeur", http.StatusForbidden)
                return
        }
        if req.Personnel != nil {
                if err := req.Personnel.applyTo(&director); err != nil {
                        middleware.JSONError(w, err.Error(), http.StatusBadRequest)
                        return
                }
        }
        if req.FullName != "" {
                director.FullName = req.FullName
        }
        if req.Phone != nil {
                director.Phone = req.Phone
        }
        if req.Email != nil {
                director.Email = req.Email
        }
        if req.Password != "" {
                // Copie en clair de contrôle maintenue (SetPassword) : un mot
                // de passe défini par l'admin reste visible au contrôle.
                if err := director.SetPassword(req.Password); err != nil {
                        middleware.JSONError(w, "erreur hashage mot de passe", http.StatusInternalServerError)
                        return
                }
        }
        if req.SchoolID != nil && role != "director" && role != "teacher" {
                // Vérifier qu'aucun autre directeur n'est déjà affecté à cette école
                if *req.SchoolID != "" {
                        var existing int64
                        database.DB.Model(&models.User{}).
                                Where("role = ? AND school_id = ? AND id != ? AND active = ?", models.RoleDirector, *req.SchoolID, id, true).
                                Count(&existing)
                        if existing > 0 {
                                middleware.JSONError(w, "cette école a déjà un autre directeur actif", http.StatusConflict)
                                return
                        }
                }
                // Task 53 — CHANGEMENT D'ÉCOLE (le directeur change d'établissement) :
                // si l'école cible diffère de l'école actuelle (y compris un
                // détachement — école vidée), on détache les classes qu'il tient
                // encore et on trace le transfert dans le journal d'audit.
                previousSchoolID := ""
                if director.SchoolID != nil {
                        previousSchoolID = *director.SchoolID
                }
                director.SchoolID = req.SchoolID
                if previousSchoolID != *req.SchoolID {
                        database.DB.Model(&models.Class{}).
                                Where("teacher_id = ?", director.ID).
                                Update("teacher_id", nil)
                        LogAction(r, "user.school_transferred", "user", &director.ID, map[string]interface{}{
                                "from_school": previousSchoolID,
                                "to_school":   *req.SchoolID,
                        })
                }
        }
        if req.Active != nil && role != "director" && role != "teacher" {
                director.Active = *req.Active
        }
        // Chef de centre : désignation ADMINISTRATIVE — uniquement admin /
        // Admin IEP (l'utilisateur ne peut pas se nommer lui-même chef de
        // centre). "" = retrait de la désignation.
        if req.ExamCenterID != nil && role != "director" && role != "teacher" {
                if *req.ExamCenterID != "" {
                        var center models.ExamCenter
                        if err := database.DB.First(&center, "id = ?", *req.ExamCenterID).Error; err != nil {
                                middleware.JSONError(w, "centre d'examen introuvable", http.StatusBadRequest)
                                return
                        }
                }
                director.ExamCenterID = req.ExamCenterID
                LogAction(r, "user.exam_center_designation", "user", &director.ID, map[string]interface{}{
                        "exam_center_id": *req.ExamCenterID,
                })
        }
        if err := database.DB.Save(&director).Error; err != nil {
                middleware.JSONError(w, "erreur mise à jour", http.StatusInternalServerError)
                return
        }
        director.Password = ""
        jsonResponse(w, http.StatusOK, director)
}

// DeleteDirector removes a director account.
func DeleteDirector(w http.ResponseWriter, r *http.Request) {
        id := chi.URLParam(r, "id")
        // v3 — la suppression n'est pas une « modification » : le directeur ne
        // supprime pas son propre compte et l'adjoint(e) ne supprime pas un
        // directeur (réservé à l'Admin IEP et au Super Admin).
        switch ctxRole(r) {
        case "director":
                middleware.JSONError(w, "accès refusé : un directeur ne peut pas supprimer son propre compte — contactez l'Admin IEP", http.StatusForbidden)
                return
        case models.RoleTeacher:
                middleware.JSONError(w, "accès refusé : la suppression d'un directeur est réservée à l'Admin IEP et au Super Admin", http.StatusForbidden)
                return
        }
        if err := database.DB.Delete(&models.User{}, "id = ?", id).Error; err != nil {
                middleware.JSONError(w, "erreur suppression", http.StatusInternalServerError)
                return
        }
        // Audit (Architecture D) — les suppressions n'étaient pas tracées.
        LogAction(r, "user.deleted", "user", &id, map[string]interface{}{
                "role": models.RoleDirector,
        })
        jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

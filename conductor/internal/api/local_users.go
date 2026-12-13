package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

const (
	localSubjectPrefix = "local:"
	loginRateWindow    = 10 * time.Minute
	loginRateMaxFails  = 10
)

var (
	dummyPasswordHashOnce sync.Once
	dummyPasswordHash     []byte
)

func getDummyPasswordHash() []byte {
	dummyPasswordHashOnce.Do(func() {
		hash, err := bcrypt.GenerateFromPassword([]byte("vela-dummy-timing-guard-password"), bcrypt.DefaultCost)
		if err == nil {
			dummyPasswordHash = hash
		}
	})
	return dummyPasswordHash
}

type loginRateLimiter struct {
	mu       sync.Mutex
	failures map[string][]time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{failures: map[string][]time.Time{}}
}

func (l *loginRateLimiter) blocked(username string, now time.Time) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginRateWindow)
	kept := l.pruneLocked(username, cutoff)
	return len(kept) >= loginRateMaxFails
}

func (l *loginRateLimiter) recordFailure(username string, now time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginRateWindow)
	kept := l.pruneLocked(username, cutoff)
	l.failures[username] = append(kept, now)
}

func (l *loginRateLimiter) reset(username string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, username)
}

func (l *loginRateLimiter) pruneLocked(username string, cutoff time.Time) []time.Time {
	items := l.failures[username]
	kept := items[:0]
	for _, ts := range items {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(l.failures, username)
		return nil
	}
	l.failures[username] = kept
	return kept
}

func hashLocalPassword(password string) (string, error) {
	if err := domain.ValidateLocalPassword(password); err != nil {
		return "", apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func verifyLocalPassword(hash string, password string) bool {
	if hash == "" {
		_ = bcrypt.CompareHashAndPassword(getDummyPasswordHash(), []byte(password))
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func BootstrapLocalAdmin(st store.Store, username string, password string) (bool, error) {
	username = strings.TrimSpace(username)
	password = strings.TrimSpace(password)
	if username == "" && password == "" {
		return false, nil
	}
	if username == "" || password == "" {
		return false, fmt.Errorf("both AUTH_BOOTSTRAP_ADMIN_USERNAME and AUTH_BOOTSTRAP_ADMIN_PASSWORD must be set together")
	}
	validUser, err := domain.ValidateLocalUsername(username)
	if err != nil {
		return false, fmt.Errorf("invalid AUTH_BOOTSTRAP_ADMIN_USERNAME: %w", err)
	}
	if err := domain.ValidateLocalPassword(password); err != nil {
		return false, fmt.Errorf("invalid AUTH_BOOTSTRAP_ADMIN_PASSWORD: %w", err)
	}
	if _, err := st.ReadLocalUserByUsername(validUser); err == nil {
		return false, nil
	} else {
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound {
			return false, err
		}
	}
	hash, err := hashLocalPassword(password)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	user := domain.LocalUser{
		ID:                "usr_" + randomID(),
		Username:          validUser,
		DisplayName:       "Administrator",
		Role:              roleAdmin,
		Enabled:           true,
		PasswordHash:      hash,
		CreatedBy:         "bootstrap",
		CreatedAt:         now,
		UpdatedAt:         now,
		PasswordUpdatedAt: &now,
	}
	if err := st.CreateLocalUser(user); err != nil {
		return false, err
	}
	_ = st.SaveAuditEvent(domain.AuditEvent{
		ID:           "aud_" + randomID(),
		Time:         now,
		Action:       "user.bootstrap",
		ActorID:      "bootstrap",
		ActorRole:    roleAdmin,
		ResourceType: "local_user",
		ResourceID:   user.ID,
		Status:       "success",
		Summary:      "bootstrapped initial local administrator account",
		Metadata:     map[string]string{"username": user.Username, "role": user.Role},
	})
	return true, nil
}

func generateEphemeralSessionKey() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "vela-ephemeral-" + randomID() + randomID()
	}
	return hex.EncodeToString(buf)
}

func (s Server) hasEnabledLocalUsers() bool {
	if s.store == nil {
		return false
	}
	users, err := s.store.ListLocalUsers()
	if err != nil {
		return false
	}
	for _, user := range users {
		if user.Enabled {
			return true
		}
	}
	return false
}

func (s Server) hasEnabledLocalAdmin() bool {
	if s.store == nil {
		return false
	}
	users, err := s.store.ListLocalUsers()
	if err != nil {
		return false
	}
	for _, user := range users {
		if user.Enabled && user.Role == roleAdmin {
			return true
		}
	}
	return false
}

func (s Server) localLoginEndpoint(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "AUTH_LOGIN_UNAVAILABLE", "Local account store is unavailable", nil)
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid login payload", nil)
		return
	}
	username := domain.NormalizeLocalUsername(input.Username)
	now := time.Now().UTC()
	if username == "" || input.Password == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS", "invalid username or password", nil)
		return
	}
	if s.loginLimiter.blocked(username, now) {
		writeAPIError(w, http.StatusTooManyRequests, "AUTH_RATE_LIMITED", "too many failed login attempts, try again later", nil)
		return
	}
	user, err := s.store.ReadLocalUserByUsername(username)
	if err != nil || !user.Enabled || !verifyLocalPassword(user.PasswordHash, input.Password) {
		if err != nil {
			_ = verifyLocalPassword("", input.Password)
		}
		s.loginLimiter.recordFailure(username, now)
		s.recordAudit(r, domain.AuditEvent{
			Action:       "auth.login",
			ActorID:      localSubjectPrefix + username,
			ResourceType: "auth_session",
			ResourceID:   username,
			Status:       "failed",
			Summary:      "local account login failed",
		})
		writeAPIError(w, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS", "invalid username or password", nil)
		return
	}
	s.loginLimiter.reset(username)
	principal := authPrincipal{ID: localSubjectPrefix + user.Username, Role: user.Role}
	token, sessionID, expiresAt, err := s.issueSessionToken(principal, now)
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusInternalServerError, "AUTH_SESSION_FAILED", "failed to issue login session", nil, err)
		return
	}
	user.LastLoginAt = &now
	user.UpdatedAt = now
	_ = s.store.UpdateLocalUser(user)
	s.recordAudit(r, domain.AuditEvent{
		Action:       "auth.login",
		ActorID:      principal.ID,
		ActorRole:    principal.Role,
		ResourceType: "auth_session",
		ResourceID:   firstNonEmpty(sessionID, user.ID),
		Status:       "success",
		Summary:      "local account login succeeded",
		Metadata:     map[string]string{"username": user.Username, "role": user.Role},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"expiresAt": expiresAt,
		"user":      user.View(),
	})
}

func (s Server) currentAuthMe(w http.ResponseWriter, r *http.Request) {
	principal := authPrincipalFromRequest(r)
	if principal.Role == roleRunner {
		writeAPIError(w, http.StatusForbidden, "AUTH_FORBIDDEN", "", nil)
		return
	}
	authType := "token"
	if !s.authEnabled() {
		authType = "open"
	} else if strings.HasPrefix(principal.ID, localSubjectPrefix) {
		authType = "local"
	} else if strings.HasPrefix(strings.TrimSpace(bearerToken(r.Header.Get("Authorization"))), "pps_") {
		authType = "oidc"
	}
	resp := map[string]any{
		"id":       principal.ID,
		"role":     principal.Role,
		"authType": authType,
	}
	if authType == "local" && s.store != nil {
		username := strings.TrimPrefix(principal.ID, localSubjectPrefix)
		if user, err := s.store.ReadLocalUserByUsername(username); err == nil {
			resp["userId"] = user.ID
			resp["username"] = user.Username
			resp["displayName"] = user.DisplayName
			resp["mustChangePassword"] = user.MustChangePassword
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s Server) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	principal := authPrincipalFromRequest(r)
	if !strings.HasPrefix(principal.ID, localSubjectPrefix) || s.store == nil {
		writeAPIError(w, http.StatusBadRequest, "AUTH_LOCAL_ACCOUNT_REQUIRED", "only local accounts can change password here", nil)
		return
	}
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid password change request", nil)
		return
	}
	username := strings.TrimPrefix(principal.ID, localSubjectPrefix)
	user, err := s.store.ReadLocalUserByUsername(username)
	if err != nil || !user.Enabled {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS", "account unavailable", nil)
		return
	}
	if !verifyLocalPassword(user.PasswordHash, input.CurrentPassword) {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS", "current password is incorrect", nil)
		return
	}
	newHash, err := hashLocalPassword(input.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := time.Now().UTC()
	user.PasswordHash = newHash
	user.MustChangePassword = false
	user.PasswordUpdatedAt = &now
	user.UpdatedAt = now
	if err := s.store.UpdateLocalUser(user); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_, _ = s.store.RevokeAuthSessionsBySubject(principal.ID, now)
	newToken, _, expiresAt, err := s.issueSessionToken(principal, now)
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusInternalServerError, "AUTH_SESSION_FAILED", "password updated but failed to issue new session", nil, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "auth.password.change",
		ResourceType: "local_user",
		ResourceID:   user.ID,
		Status:       "success",
		Summary:      "local user changed password and revoked prior sessions",
		Metadata:     map[string]string{"username": user.Username},
	})
	view := user.View()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"token":     newToken,
		"expiresAt": expiresAt,
		"user": localUserPasswordChangeView{
			ID:                 view.ID,
			Username:           view.Username,
			DisplayName:        view.DisplayName,
			Role:               view.Role,
			Enabled:            view.Enabled,
			MustChangePassword: view.MustChangePassword,
			CreatedBy:          view.CreatedBy,
			CreatedAt:          view.CreatedAt,
			UpdatedAt:          view.UpdatedAt,
			LastLoginAt:        view.LastLoginAt,
			PasswordUpdatedAt:  view.PasswordUpdatedAt,
		},
	})
}

type localUserPasswordChangeView struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Role               string     `json:"role"`
	Enabled            bool       `json:"enabled"`
	MustChangePassword bool       `json:"mustChangePassword"`
	CreatedBy          string     `json:"createdBy,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	PasswordUpdatedAt  *time.Time `json:"passwordUpdatedAt,omitempty"`
}

func (s Server) listLocalUsers(w http.ResponseWriter, _ *http.Request) {
	users, err := s.store.ListLocalUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	views := make([]domain.LocalUserView, 0, len(users))
	for _, user := range users {
		views = append(views, user.View())
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": views})
}

func (s Server) createLocalUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username           string `json:"username"`
		DisplayName        string `json:"displayName"`
		Role               string `json:"role"`
		Password           string `json:"password"`
		Enabled            *bool  `json:"enabled,omitempty"`
		MustChangePassword bool   `json:"mustChangePassword,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid user payload", nil)
		return
	}
	username, err := domain.ValidateLocalUsername(input.Username)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", err.Error(), nil)
		return
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = username
	}
	if _, err := domain.ValidateLocalDisplayName(displayName); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", err.Error(), nil)
		return
	}
	role, err := domain.ValidateLocalUserRole(input.Role)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", err.Error(), nil)
		return
	}
	hash, err := hashLocalPassword(input.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := time.Now().UTC()
	user := domain.LocalUser{
		ID:                 "usr_" + randomID(),
		Username:           username,
		DisplayName:        displayName,
		Role:               role,
		Enabled:            enabled,
		PasswordHash:       hash,
		MustChangePassword: input.MustChangePassword,
		CreatedBy:          authActor(r),
		CreatedAt:          now,
		UpdatedAt:          now,
		PasswordUpdatedAt:  &now,
	}
	if err := s.store.CreateLocalUser(user); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "user.create",
		ResourceType: "local_user",
		ResourceID:   user.ID,
		Status:       "success",
		Summary:      "created local user " + user.Username,
		Metadata:     map[string]string{"username": user.Username, "role": user.Role},
	})
	writeJSON(w, http.StatusCreated, user.View())
}

func (s Server) ensureNotLastEnabledAdmin(target domain.LocalUser, nextRole string, nextEnabled bool) error {
	if target.Role != roleAdmin || !target.Enabled {
		return nil
	}
	if nextRole == roleAdmin && nextEnabled {
		return nil
	}
	users, err := s.store.ListLocalUsers()
	if err != nil {
		return err
	}
	otherAdmins := 0
	for _, user := range users {
		if user.ID != target.ID && user.Enabled && user.Role == roleAdmin {
			otherAdmins++
		}
	}
	if otherAdmins == 0 {
		return apperr.Conflict("USER_LAST_ADMIN_PROTECTED", "cannot disable, demote, or delete the last enabled local administrator")
	}
	return nil
}

func (s Server) updateLocalUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.ReadLocalUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var input struct {
		DisplayName *string `json:"displayName,omitempty"`
		Role        *string `json:"role,omitempty"`
		Enabled     *bool   `json:"enabled,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid user update payload", nil)
		return
	}
	updated := existing
	if input.DisplayName != nil {
		name, err := domain.ValidateLocalDisplayName(*input.DisplayName)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", err.Error(), nil)
			return
		}
		updated.DisplayName = name
	}
	if input.Role != nil {
		role, err := domain.ValidateLocalUserRole(*input.Role)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", err.Error(), nil)
			return
		}
		updated.Role = role
	}
	if input.Enabled != nil {
		updated.Enabled = *input.Enabled
	}
	if err := s.ensureNotLastEnabledAdmin(existing, updated.Role, updated.Enabled); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	now := time.Now().UTC()
	updated.UpdatedAt = now
	if err := s.store.UpdateLocalUser(updated); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if existing.Role != updated.Role || existing.Enabled != updated.Enabled {
		_, _ = s.store.RevokeAuthSessionsBySubject(localSubjectPrefix+updated.Username, now)
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "user.update",
		ResourceType: "local_user",
		ResourceID:   updated.ID,
		Status:       "success",
		Summary:      "updated local user " + updated.Username,
		Metadata:     map[string]string{"username": updated.Username, "role": updated.Role},
	})
	writeJSON(w, http.StatusOK, updated.View())
}

func (s Server) resetLocalUserPassword(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.ReadLocalUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var input struct {
		NewPassword        string `json:"newPassword"`
		MustChangePassword *bool  `json:"mustChangePassword,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid reset password payload", nil)
		return
	}
	hash, err := hashLocalPassword(input.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := time.Now().UTC()
	existing.PasswordHash = hash
	if input.MustChangePassword != nil {
		existing.MustChangePassword = *input.MustChangePassword
	}
	existing.PasswordUpdatedAt = &now
	existing.UpdatedAt = now
	if err := s.store.UpdateLocalUser(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_, _ = s.store.RevokeAuthSessionsBySubject(localSubjectPrefix+existing.Username, now)
	s.recordAudit(r, domain.AuditEvent{
		Action:       "user.password.reset",
		ResourceType: "local_user",
		ResourceID:   existing.ID,
		Status:       "success",
		Summary:      "reset password for local user " + existing.Username,
		Metadata:     map[string]string{"username": existing.Username},
	})
	writeJSON(w, http.StatusOK, existing.View())
}

func (s Server) deleteLocalUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.ReadLocalUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if authActor(r) == localSubjectPrefix+existing.Username {
		writeAPIError(w, http.StatusConflict, "USER_SELF_DELETE_FORBIDDEN", "cannot delete the currently signed-in account", nil)
		return
	}
	if err := s.ensureNotLastEnabledAdmin(existing, "", false); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err := s.store.DeleteLocalUser(id); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_, _ = s.store.RevokeAuthSessionsBySubject(localSubjectPrefix+existing.Username, time.Now().UTC())
	s.recordAudit(r, domain.AuditEvent{
		Action:       "user.delete",
		ResourceType: "local_user",
		ResourceID:   existing.ID,
		Status:       "success",
		Summary:      "deleted local user " + existing.Username,
		Metadata:     map[string]string{"username": existing.Username},
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": existing.ID})
}

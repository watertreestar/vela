package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var localUsernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)

type LocalUser struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Role               string     `json:"role"`
	Enabled            bool       `json:"enabled"`
	PasswordHash       string     `json:"passwordHash,omitempty"`
	MustChangePassword bool       `json:"mustChangePassword,omitempty"`
	CreatedBy          string     `json:"createdBy,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	PasswordUpdatedAt  *time.Time `json:"passwordUpdatedAt,omitempty"`
}

type LocalUserView struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Role               string     `json:"role"`
	Enabled            bool       `json:"enabled"`
	MustChangePassword bool       `json:"mustChangePassword,omitempty"`
	CreatedBy          string     `json:"createdBy,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	PasswordUpdatedAt  *time.Time `json:"passwordUpdatedAt,omitempty"`
}

func (u LocalUser) View() LocalUserView {
	return LocalUserView{
		ID:                 u.ID,
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		Role:               u.Role,
		Enabled:            u.Enabled,
		MustChangePassword: u.MustChangePassword,
		CreatedBy:          u.CreatedBy,
		CreatedAt:          u.CreatedAt,
		UpdatedAt:          u.UpdatedAt,
		LastLoginAt:        u.LastLoginAt,
		PasswordUpdatedAt:  u.PasswordUpdatedAt,
	}
}

func NormalizeLocalUsername(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func ValidateLocalUsername(raw string) (string, error) {
	username := NormalizeLocalUsername(raw)
	if !localUsernamePattern.MatchString(username) {
		return "", fmt.Errorf("username must be 3 to 64 characters using lowercase letters, digits, ., _, or -")
	}
	return username, nil
}

func ValidateLocalDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := len([]rune(name)); n < 1 || n > 80 {
		return "", fmt.Errorf("displayName must be 1 to 80 characters")
	}
	return name, nil
}

func ValidateLocalPassword(raw string) error {
	if len(raw) < 8 || len(raw) > 72 {
		return fmt.Errorf("password must be 8 to 72 bytes")
	}
	return nil
}

func ValidateLocalUserRole(raw string) (string, error) {
	role := strings.ToLower(strings.TrimSpace(raw))
	switch role {
	case "admin", "operator", "qa", "product", "viewer":
		return role, nil
	default:
		return "", fmt.Errorf("role must be one of admin, operator, qa, product, viewer")
	}
}

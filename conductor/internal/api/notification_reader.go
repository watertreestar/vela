package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"vela/conductor/internal/domain"
)

func opaqueReaderKey(prefix string, parts ...string) string {
	payload, _ := json.Marshal(parts)
	digest := sha256.Sum256(payload)
	return prefix + hex.EncodeToString(digest[:])
}

func decodeNotificationCursor(value string) (*domain.NotificationCursor, error) {
	if value == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, err
	}
	var cursor domain.NotificationCursor
	if err := json.Unmarshal(raw, &cursor); err != nil {
		return nil, err
	}
	if cursor.ID == "" || cursor.CreatedAt.IsZero() {
		return nil, errors.New("invalid notification cursor")
	}
	return &cursor, nil
}

func encodeNotificationCursor(n domain.Notification) string {
	raw, _ := json.Marshal(domain.NotificationCursor{CreatedAt: n.CreatedAt, ID: n.ID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func oidcReaderKey(issuer, subject string) string {
	return opaqueReaderKey("oidc:", issuer, subject)
}

func notificationReader(r *http.Request) domain.NotificationReader {
	p := authPrincipalFromRequest(r)
	key := p.ReaderKey
	if key == "" {
		switch {
		case p.ID == "system":
			key = "system"
		case strings.HasPrefix(p.ID, localSubjectPrefix):
			key = opaqueReaderKey("local:", p.ID)
		case p.ID == p.Role && isUserRole(p.Role):
			key = "token:" + p.Role
		}
	}
	return domain.NotificationReader{Key: key, Role: p.Role}
}

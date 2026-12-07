package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

const LocalUsersDDL = `
create table if not exists local_users (
  id text primary key,
  username text unique not null,
  role text not null,
  enabled boolean not null default true,
  payload jsonb not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index if not exists local_users_role_enabled_idx on local_users(role, enabled);
`

type LocalUserStore interface {
	ListLocalUsers() ([]domain.LocalUser, error)
	ReadLocalUser(id string) (domain.LocalUser, error)
	ReadLocalUserByUsername(username string) (domain.LocalUser, error)
	CreateLocalUser(user domain.LocalUser) error
	UpdateLocalUser(user domain.LocalUser) error
	DeleteLocalUser(id string) error
	RevokeAuthSessionsBySubject(subject string, revokedAt time.Time) (int, error)
}

func (s *JSONStore) localUsersFile() string {
	return filepath.Join(s.dataDir, "local_users.json")
}

func (s *JSONStore) readLocalUsersLocked() ([]domain.LocalUser, error) {
	payload, err := os.ReadFile(s.localUsersFile())
	if errors.Is(err, os.ErrNotExist) {
		return []domain.LocalUser{}, nil
	}
	if err != nil {
		return nil, err
	}
	var users []domain.LocalUser
	if err := json.Unmarshal(payload, &users); err != nil {
		return nil, err
	}
	return users, nil
}

func (s *JSONStore) writeLocalUsersLocked(users []domain.LocalUser) error {
	sort.Slice(users, func(i, j int) bool {
		if users[i].CreatedAt.Equal(users[j].CreatedAt) {
			return users[i].Username < users[j].Username
		}
		return users[i].CreatedAt.Before(users[j].CreatedAt)
	})
	return writeJSONAtomic(s.localUsersFile(), users)
}

func (s *JSONStore) ListLocalUsers() ([]domain.LocalUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return nil, err
	}
	out := make([]domain.LocalUser, len(users))
	copy(out, users)
	return out, nil
}

func (s *JSONStore) ReadLocalUser(id string) (domain.LocalUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return domain.LocalUser{}, err
	}
	for _, user := range users {
		if user.ID == id {
			return user, nil
		}
	}
	return domain.LocalUser{}, apperr.NotFound("local_user", id)
}

func (s *JSONStore) ReadLocalUserByUsername(username string) (domain.LocalUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	normalized := domain.NormalizeLocalUsername(username)
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return domain.LocalUser{}, err
	}
	for _, user := range users {
		if domain.NormalizeLocalUsername(user.Username) == normalized {
			return user, nil
		}
	}
	return domain.LocalUser{}, apperr.NotFound("local_user", normalized)
}

func (s *JSONStore) CreateLocalUser(user domain.LocalUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return err
	}
	user.Username = domain.NormalizeLocalUsername(user.Username)
	for _, existing := range users {
		if existing.ID == user.ID || domain.NormalizeLocalUsername(existing.Username) == user.Username {
			return apperr.Conflict("USER_ALREADY_EXISTS", "username already exists")
		}
	}
	users = append(users, user)
	return s.writeLocalUsersLocked(users)
}

func (s *JSONStore) UpdateLocalUser(user domain.LocalUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return err
	}
	user.Username = domain.NormalizeLocalUsername(user.Username)
	for index := range users {
		if users[index].ID == user.ID {
			users[index] = user
			return s.writeLocalUsersLocked(users)
		}
	}
	return apperr.NotFound("local_user", user.ID)
}

func (s *JSONStore) DeleteLocalUser(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readLocalUsersLocked()
	if err != nil {
		return err
	}
	for index := range users {
		if users[index].ID == id {
			users = append(users[:index], users[index+1:]...)
			return s.writeLocalUsersLocked(users)
		}
	}
	return apperr.NotFound("local_user", id)
}

func (s *JSONStore) RevokeAuthSessionsBySubject(subject string, revokedAt time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions, err := s.readAuthSessionsLocked()
	if err != nil {
		return 0, err
	}
	count := 0
	for index := range sessions {
		if sessions[index].Subject == subject && sessions[index].RevokedAt == nil {
			ts := revokedAt.UTC()
			sessions[index].RevokedAt = &ts
			count++
		}
	}
	if count == 0 {
		return 0, nil
	}
	if err := s.writeAuthSessionsLocked(sessions); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *PostgresStore) ListLocalUsers() ([]domain.LocalUser, error) {
	rows, err := s.db.Query(`select payload from local_users order by created_at asc, username asc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []domain.LocalUser{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var user domain.LocalUser
		if err := json.Unmarshal(raw, &user); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *PostgresStore) ReadLocalUser(id string) (domain.LocalUser, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from local_users where id = $1`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.LocalUser{}, apperr.NotFound("local_user", id)
		}
		return domain.LocalUser{}, err
	}
	var user domain.LocalUser
	if err := json.Unmarshal(raw, &user); err != nil {
		return domain.LocalUser{}, err
	}
	return user, nil
}

func (s *PostgresStore) ReadLocalUserByUsername(username string) (domain.LocalUser, error) {
	normalized := domain.NormalizeLocalUsername(username)
	var raw []byte
	if err := s.db.QueryRow(`select payload from local_users where username = $1`, normalized).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.LocalUser{}, apperr.NotFound("local_user", normalized)
		}
		return domain.LocalUser{}, err
	}
	var user domain.LocalUser
	if err := json.Unmarshal(raw, &user); err != nil {
		return domain.LocalUser{}, err
	}
	return user, nil
}

func (s *PostgresStore) CreateLocalUser(user domain.LocalUser) error {
	user.Username = domain.NormalizeLocalUsername(user.Username)
	payload, err := json.Marshal(user)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`insert into local_users (id, username, role, enabled, payload, created_at, updated_at) values ($1, $2, $3, $4, $5::jsonb, $6, $7)`,
		user.ID, user.Username, user.Role, user.Enabled, string(payload), user.CreatedAt, user.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperr.Conflict("USER_ALREADY_EXISTS", "username already exists")
		}
		return err
	}
	return nil
}

func (s *PostgresStore) UpdateLocalUser(user domain.LocalUser) error {
	user.Username = domain.NormalizeLocalUsername(user.Username)
	payload, err := json.Marshal(user)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`update local_users set role = $2, enabled = $3, payload = $4::jsonb, updated_at = $5 where id = $1`,
		user.ID, user.Role, user.Enabled, string(payload), user.UpdatedAt,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return apperr.NotFound("local_user", user.ID)
	}
	return nil
}

func (s *PostgresStore) DeleteLocalUser(id string) error {
	res, err := s.db.Exec(`delete from local_users where id = $1`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return apperr.NotFound("local_user", id)
	}
	return nil
}

func (s *PostgresStore) RevokeAuthSessionsBySubject(subject string, revokedAt time.Time) (int, error) {
	rows, err := s.db.Query(`select id, payload from auth_sessions where subject = $1 and revoked_at is null`, subject)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type rowItem struct {
		id  string
		raw []byte
	}
	pending := []rowItem{}
	for rows.Next() {
		var item rowItem
		if err := rows.Scan(&item.id, &item.raw); err != nil {
			return 0, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	count := 0
	ts := revokedAt.UTC()
	for _, item := range pending {
		var session domain.AuthSession
		if err := json.Unmarshal(item.raw, &session); err != nil {
			continue
		}
		session.RevokedAt = &ts
		updated, err := json.Marshal(session)
		if err != nil {
			return count, err
		}
		if _, err := s.db.Exec(`update auth_sessions set revoked_at = $2, payload = $3::jsonb where id = $1`, item.id, ts, string(updated)); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

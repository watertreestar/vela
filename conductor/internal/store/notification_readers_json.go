package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// A compacted state intentionally contains no personal timestamp. The epoch is
// only an API compatibility sentinel (readAt != nil), never a retention clock.
var compactedNotificationReadAt = time.Unix(0, 0).UTC()

type notificationReadState struct {
	ReadAt    *time.Time `json:"readAt,omitempty"`
	Compacted bool       `json:"compacted,omitempty"`
}

type notificationReaderStates map[string]map[string]notificationReadState

func (s *JSONStore) notificationReaderStatesPath() string {
	return filepath.Join(s.dataDir, "notification_reader_states.json")
}

func (s *JSONStore) readNotificationReaderStatesLocked() (notificationReaderStates, error) {
	raw, err := os.ReadFile(s.notificationReaderStatesPath())
	if errors.Is(err, os.ErrNotExist) {
		return notificationReaderStates{}, nil
	}
	if err != nil {
		return nil, err
	}
	var states notificationReaderStates
	if err := json.Unmarshal(raw, &states); err != nil {
		return nil, err
	}
	if states == nil {
		return nil, errors.New("invalid notification reader state")
	}
	for _, readers := range states {
		for _, state := range readers {
			if (state.ReadAt == nil) != state.Compacted {
				return nil, errors.New("invalid notification read timestamp/tombstone")
			}
		}
	}
	return states, nil
}

func notificationForReader(n domain.Notification, reader domain.NotificationReader, states notificationReaderStates) domain.Notification {
	// Old global readAt remains the baseline even for an unknown future reader.
	if n.ReadAt == nil {
		state := states[n.ID][reader.Key]
		if state.Compacted {
			stamp := compactedNotificationReadAt
			n.ReadAt = &stamp
		} else {
			n.ReadAt = state.ReadAt
		}
	}
	return n
}

func sortNotifications(notifications []domain.Notification) {
	sort.Slice(notifications, func(i, j int) bool {
		if notifications[i].CreatedAt.Equal(notifications[j].CreatedAt) {
			return notifications[i].ID > notifications[j].ID
		}
		return notifications[i].CreatedAt.After(notifications[j].CreatedAt)
	})
}

func (s *JSONStore) ListNotifications(filter domain.NotificationFilter) ([]domain.Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered, err := s.filterNotificationsLocked(filter)
	if err != nil {
		return nil, err
	}
	sortNotifications(filtered)
	return limitNotifications(filtered, filter.Limit), nil
}

func (s *JSONStore) CountNotifications(filter domain.NotificationFilter) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered, err := s.filterNotificationsLocked(filter)
	return int64(len(filtered)), err
}

func (s *JSONStore) filterNotificationsLocked(filter domain.NotificationFilter) ([]domain.Notification, error) {
	notifications, err := s.readNotificationsLocked()
	if err != nil {
		return nil, err
	}
	var states notificationReaderStates
	if filter.Reader != nil {
		states, err = s.readNotificationReaderStatesLocked()
		if err != nil {
			return nil, err
		}
	}
	filtered := make([]domain.Notification, 0)
	for _, n := range notifications {
		if filter.Reader != nil {
			if !filter.Reader.CanSee(n.Type) {
				continue
			}
			n = notificationForReader(n, *filter.Reader, states)
		}
		if notificationMatches(n, filter) {
			filtered = append(filtered, n)
		}
	}
	return filtered, nil
}

func (s *JSONStore) NotificationStorageStats() (domain.NotificationStorageStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := domain.NotificationStorageStats{}
	notifications, err := s.readNotificationsLocked()
	if err != nil {
		return stats, err
	}
	stats.Notifications = int64(len(notifications))
	states, err := s.readNotificationReaderStatesLocked()
	if err != nil {
		return stats, err
	}
	for _, readers := range states {
		for _, state := range readers {
			if state.Compacted {
				stats.Tombstones++
			} else {
				stats.Details++
			}
		}
	}
	for _, path := range []string{s.notificationsFile, s.notificationReaderStatesPath()} {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return stats, err
		}
		stats.Bytes += info.Size()
	}
	return stats, nil
}

func (s *JSONStore) MarkNotificationRead(id string, reader domain.NotificationReader) (domain.Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	notifications, err := s.readNotificationsLocked()
	if err != nil {
		return domain.Notification{}, err
	}
	for _, n := range notifications {
		if n.ID != id || !reader.CanSee(n.Type) {
			continue
		}
		states, err := s.readNotificationReaderStatesLocked()
		if err != nil {
			return domain.Notification{}, err
		}
		n = notificationForReader(n, reader, states)
		if n.ReadAt == nil {
			now := nowUTC()
			n.ReadAt = &now
			if states[id] == nil {
				states[id] = map[string]notificationReadState{}
			}
			states[id][reader.Key] = notificationReadState{ReadAt: &now}
			if err := writeJSONAtomicWithOps(s.notificationReaderStatesPath(), states, s.notificationReaderAtomicOps); err != nil {
				return domain.Notification{}, err
			}
		}
		return n, nil
	}
	return domain.Notification{}, apperr.NotFound("notification", id)
}

func (s *JSONStore) MarkAllNotificationsRead(reader domain.NotificationReader) ([]domain.Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	notifications, err := s.readNotificationsLocked()
	if err != nil {
		return nil, err
	}
	states, err := s.readNotificationReaderStatesLocked()
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	changed := make([]domain.Notification, 0)
	for _, n := range notifications {
		if !reader.CanSee(n.Type) {
			continue
		}
		n = notificationForReader(n, reader, states)
		if n.ReadAt != nil {
			continue
		}
		if states[n.ID] == nil {
			states[n.ID] = map[string]notificationReadState{}
		}
		states[n.ID][reader.Key] = notificationReadState{ReadAt: &now}
		n.ReadAt = &now
		changed = append(changed, n)
	}
	if len(changed) > 0 {
		if err := writeJSONAtomicWithOps(s.notificationReaderStatesPath(), states, s.notificationReaderAtomicOps); err != nil {
			return nil, err
		}
	}
	sortNotifications(changed)
	return changed, nil
}

func (s *JSONStore) PruneReadNotificationsBefore(before time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	states, err := s.readNotificationReaderStatesLocked()
	if err != nil {
		return 0, err
	}
	compacted := 0
	for _, readers := range states {
		for key, state := range readers {
			if state.ReadAt != nil && !state.ReadAt.After(before) {
				readers[key] = notificationReadState{Compacted: true}
				compacted++
			}
		}
	}
	if compacted > 0 {
		if err := writeJSONAtomicWithOps(s.notificationReaderStatesPath(), states, s.notificationReaderAtomicOps); err != nil {
			return 0, err
		}
	}
	return compacted, nil
}

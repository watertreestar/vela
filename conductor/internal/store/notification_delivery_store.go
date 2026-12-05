package store

import (
	"encoding/json"
	"errors"
	"os"
	"sort"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (s *JSONStore) CreateNotificationDelivery(delivery domain.NotificationDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	deliveries, err := s.readNotificationDeliveriesLocked()
	if err != nil {
		return err
	}
	deliveries = append(deliveries, delivery)
	return writeJSONAtomic(s.notificationDeliveriesFile, deliveries)
}

func (s *JSONStore) ReadNotificationDelivery(id string) (domain.NotificationDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deliveries, err := s.readNotificationDeliveriesLocked()
	if err != nil {
		return domain.NotificationDelivery{}, err
	}
	for _, delivery := range deliveries {
		if delivery.ID == id {
			return delivery, nil
		}
	}
	return domain.NotificationDelivery{}, apperr.NotFound("notification delivery", id)
}

func (s *JSONStore) UpdateNotificationDelivery(delivery domain.NotificationDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	deliveries, err := s.readNotificationDeliveriesLocked()
	if err != nil {
		return err
	}
	for index := range deliveries {
		if deliveries[index].ID == delivery.ID {
			deliveries[index] = delivery
			return writeJSONAtomic(s.notificationDeliveriesFile, deliveries)
		}
	}
	return apperr.NotFound("notification delivery", delivery.ID)
}

func (s *JSONStore) ListNotificationDeliveries(filter domain.NotificationDeliveryFilter) ([]domain.NotificationDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deliveries, err := s.readNotificationDeliveriesLocked()
	if err != nil {
		return nil, err
	}
	filtered := make([]domain.NotificationDelivery, 0, len(deliveries))
	for _, delivery := range deliveries {
		if (filter.NotificationID != "" && delivery.NotificationID != filter.NotificationID) || (filter.BuildID != "" && delivery.BuildID != filter.BuildID) || (filter.RouteID != "" && delivery.RouteID != filter.RouteID) || (filter.Status != "" && delivery.Status != filter.Status) {
			continue
		}
		filtered = append(filtered, delivery)
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].CreatedAt.After(filtered[j].CreatedAt) })
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

func (s *JSONStore) readNotificationDeliveriesLocked() ([]domain.NotificationDelivery, error) {
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return nil, err
	}
	content, err := os.ReadFile(s.notificationDeliveriesFile)
	if errors.Is(err, os.ErrNotExist) {
		return []domain.NotificationDelivery{}, nil
	}
	if err != nil {
		return nil, err
	}
	var deliveries []domain.NotificationDelivery
	if err := json.Unmarshal(content, &deliveries); err != nil {
		return nil, err
	}
	return deliveries, nil
}

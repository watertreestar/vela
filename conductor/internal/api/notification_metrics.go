package api

import (
	"fmt"
	"strings"
)

// Metrics use the existing scrape boundary and never include reader labels.
func (s Server) notificationMetrics() string {
	stats, err := s.store.NotificationStorageStats()
	if err != nil {
		return "# TYPE packaging_notification_inventory_available gauge\npackaging_notification_inventory_available 0\n"
	}
	b := &strings.Builder{}
	_, _ = fmt.Fprintln(b, "# TYPE packaging_notification_inventory_available gauge\npackaging_notification_inventory_available 1")
	for _, metric := range []struct {
		name, help string
		value      int64
	}{
		{"packaging_notifications_total", "Durable notification bodies, including legacy global read baselines.", stats.Notifications},
		{"packaging_notification_read_details_total", "Personal read timestamps awaiting retention compaction.", stats.Details},
		{"packaging_notification_read_tombstones_total", "Durable personal read tombstones; never deleted while bodies remain.", stats.Tombstones},
		{"packaging_notification_storage_bytes", "Notification and reader-state storage bytes, including PostgreSQL indexes.", stats.Bytes},
	} {
		writeMetricHelp(b, metric.name, metric.help)
		writeMetricType(b, metric.name, "gauge")
		_, _ = fmt.Fprintf(b, "%s %d\n", metric.name, metric.value)
	}
	return b.String()
}

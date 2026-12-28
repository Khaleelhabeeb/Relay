package store

import "context"

// EventActivity contains only the fields shown or compared by the live CLI.
type EventActivity struct {
	ID, Provider, EventType, Application  string
	Routing, Confirmation, Delivery       string
	Dismissed                             bool
	ReceivedMS, NextAttemptMS, DurationMS int64
	Attempts, Duplicates                  int
}

// RecentActivity reads a consistent snapshot, joining only the current owner's
// delivery and its latest attempt. Retention may have removed attempt timings.
func (s *Store) RecentActivity(ctx context.Context, limit int) ([]EventActivity, error) {
	rows, err := s.r.QueryContext(ctx, `
		SELECT e.id, e.provider, e.event_type, coalesce(e.application_id, ''),
		       e.routing_status, e.confirmation, coalesce(d.status, ''),
		       e.dismissed_at IS NOT NULL, e.received_at, coalesce(d.next_attempt_at, 0),
		       coalesce(a.duration_ms, -1), coalesce(d.attempt_count, 0), e.duplicate_count
		FROM events e
		LEFT JOIN deliveries d ON d.event_id = e.id AND d.application_id = e.application_id
		LEFT JOIN delivery_attempts a ON a.delivery_id = d.id AND a.attempt_no = d.attempt_count
		ORDER BY e.received_at DESC, e.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []EventActivity
	for rows.Next() {
		var e EventActivity
		if err := rows.Scan(&e.ID, &e.Provider, &e.EventType, &e.Application,
			&e.Routing, &e.Confirmation, &e.Delivery, &e.Dismissed, &e.ReceivedMS,
			&e.NextAttemptMS, &e.DurationMS, &e.Attempts, &e.Duplicates); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

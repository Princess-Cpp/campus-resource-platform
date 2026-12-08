// Package outbox delivers the optional mail copy of an existing inbox event.
// Claims are short SQL statements. No room or application lock spans SMTP.
package outbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

type Event struct{ ID, Recipient, BusinessID, Kind string }
type Queue struct {
	DB                         *sql.DB
	Now                        func() time.Time
	table, recipient, business string
}

func Bookings(db *sql.DB, now func() time.Time) Queue {
	return Queue{db, now, "m1_outbox", "user_id", "booking_id"}
}
func Applications(db *sql.DB, now func() time.Time) Queue {
	return Queue{db, now, "m2_outbox", "recipient_id", "application_id"}
}

var (
	ErrUnconfigured     = errors.New("channel not configured")
	ErrSuppressed       = errors.New("notice obsolete or recipient no longer authorized")
	ErrInvalidRecipient = errors.New("invalid recipient")
)

const due = "((status IN ('PENDING','UNCONFIGURED') AND (next_attempt IS NULL OR next_attempt<=?)) OR (status='SENDING' AND lease_until<=?))"

// Dispatch processes a bounded batch. A retry keeps the original event identity.
// An acknowledgement from an expired worker cannot overwrite a newer claim.
func (q Queue) Dispatch(ctx context.Context, send func(context.Context, Event) error) error {
	now := q.Now().UTC()
	rows, err := q.DB.QueryContext(ctx, "SELECT event_id,"+q.recipient+","+q.business+",kind,attempts FROM "+q.table+" WHERE "+due+" ORDER BY COALESCE(next_attempt,created_at),event_id LIMIT 50", now, now)
	if err != nil {
		return err
	}
	type entry struct {
		Event
		attempts int
	}
	var items []entry
	for rows.Next() {
		var v entry
		if err = rows.Scan(&v.ID, &v.Recipient, &v.BusinessID, &v.Kind, &v.attempts); err != nil {
			rows.Close()
			return err
		}
		items = append(items, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range items {
		tokenBytes := make([]byte, 16)
		if _, err = rand.Read(tokenBytes); err != nil {
			return err
		}
		token := hex.EncodeToString(tokenBytes)
		now = q.Now().UTC()
		res, err := q.DB.ExecContext(ctx, "UPDATE "+q.table+" SET status='SENDING',lease_token=?,lease_until=?,attempts=attempts+1 WHERE event_id=? AND attempts=? AND "+due, token, now.Add(30*time.Second), v.ID, v.attempts, now, now)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		var delivered, next any
		state, attempts := "FAILED", v.attempts+1
		if attempts <= 5 {
			call, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = send(call, v.Event)
			cancel()
			now = q.Now().UTC()
			switch {
			case err == nil:
				state = "DELIVERED"
				delivered = now
			case errors.Is(err, ErrSuppressed):
				state = "SUPPRESSED"
				attempts--
			case errors.Is(err, ErrUnconfigured):
				state = "UNCONFIGURED"
				attempts--
				next = now.Add(time.Minute)
			case errors.Is(err, ErrInvalidRecipient):
			case attempts < 5:
				state = "PENDING"
				next = now.Add(time.Minute * time.Duration(1<<(attempts-1)))
			}
		} else {
			attempts = 5
		}
		_, err = q.DB.ExecContext(ctx, "UPDATE "+q.table+" SET status=?,attempts=?,next_attempt=?,delivered_at=?,lease_token='',lease_until=NULL WHERE event_id=? AND lease_token=? AND status='SENDING'", state, attempts, next, delivered, v.ID, token)
		if err != nil {
			return err
		}
	}
	return nil
}

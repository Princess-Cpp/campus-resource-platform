package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/classroom"
	"campus-resource-platform/backend/internal/common/outbox"
	"campus-resource-platform/backend/internal/identity"
	"campus-resource-platform/backend/internal/maintenance"
	maintenancedev "campus-resource-platform/backend/internal/maintenance/dev"
)

// Keep the existing local SMTP and .test allowlist. Inbox visibility does not
// depend on a working mail channel. Each queue runs outside the business ticks.
func startBusinessNotifications(ctx context.Context, store *identity.Store, bookings *booking.Service, applications *classroom.Service) error {
	mail, err := maintenancedev.LoadNotificationMail(os.Getenv("M3_DEV_SMTP_ADDR"), os.Getenv("M3_DEV_NOTIFICATION_RECIPIENTS"))
	if err != nil {
		return err
	}
	run := func(module string, queue outbox.Queue, valid func(context.Context, identity.Principal, outbox.Event) (bool, error)) {
		send := func(ctx context.Context, v outbox.Event) error {
			p, err := store.Principal(ctx, v.Recipient)
			if errors.Is(err, sql.ErrNoRows) {
				return outbox.ErrSuppressed
			}
			if err != nil {
				return err
			}
			ok, err := valid(ctx, p, v)
			if err != nil {
				return err
			}
			if !ok {
				return outbox.ErrSuppressed
			}
			if mail == nil {
				return outbox.ErrUnconfigured
			}
			err = mail.Send(ctx, v.Recipient, module+":"+v.Kind+":"+v.ID)
			if errors.Is(err, maintenance.ErrNotificationUnconfigured) {
				return outbox.ErrUnconfigured
			}
			if errors.Is(err, maintenance.ErrNotificationRecipientInvalid) {
				return outbox.ErrInvalidRecipient
			}
			return err
		}
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for {
				if err := queue.Dispatch(ctx, send); err != nil && ctx.Err() == nil {
					log.Printf("%s notification queue will retry", module)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	run("M1", outbox.Bookings(bookings.DB, bookings.Now), func(ctx context.Context, p identity.Principal, v outbox.Event) (bool, error) {
		return bookings.NotificationCurrent(ctx, v.BusinessID, p.ID, v.Kind)
	})
	if applications != nil {
		run("M2", outbox.Applications(applications.DB, applications.Now), func(ctx context.Context, p identity.Principal, v outbox.Event) (bool, error) {
			return applications.NotificationCurrent(ctx, classroomActor(p), v.ID)
		})
	}
	return nil
}

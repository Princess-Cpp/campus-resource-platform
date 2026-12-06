package main

import (
	"context"
	"database/sql"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/classroom"
	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/internal/dev"
	"campus-resource-platform/backend/internal/identity"
)

type classroomDirectory struct {
	identity *identity.Store
	catalog  catalog.Store
}

func (d *classroomDirectory) Authenticate(ctx context.Context, token string) (classroom.Actor, error) {
	session, err := d.identity.Authenticate(ctx, token)
	if err != nil {
		return classroom.Actor{}, err
	}
	return classroomActor(session.Principal), nil
}

func (d *classroomDirectory) Actors(ctx context.Context) ([]classroom.Actor, error) {
	principals, err := d.identity.Principals(ctx)
	if err != nil {
		return nil, err
	}
	actors := make([]classroom.Actor, 0, len(principals))
	for _, principal := range principals {
		actors = append(actors, classroomActor(principal))
	}
	return actors, nil
}

func (d *classroomDirectory) Rooms(ctx context.Context) ([]classroom.Room, error) {
	spaces, err := d.catalog.Rooms(ctx, nil)
	if err != nil {
		return nil, err
	}
	rooms := make([]classroom.Room, 0, len(spaces))
	for _, r := range spaces {
		rooms = append(rooms, classroom.Room{ID: r.ID, Name: r.Name, Area: r.Area, Department: r.Department,
			Capacity: r.Capacity, Active: r.Status == catalog.Active, OpenHour: r.OpenHour, CloseHour: r.CloseHour})
	}
	return rooms, nil
}

type m1Catalog struct{ catalog.Store }

func (c m1Catalog) Rooms(ctx context.Context, tx *sql.Tx) ([]booking.Room, error) {
	spaces, err := c.Store.Rooms(ctx, tx)
	if err != nil {
		return nil, err
	}
	rooms := make([]booking.Room, 0, len(spaces))
	for _, r := range spaces {
		seats := make([]booking.Seat, 0, len(r.Seats))
		for _, seat := range r.Seats {
			seats = append(seats, booking.Seat{ID: seat.ID, Label: seat.Label, Outlet: seat.Outlet, Active: seat.Active})
		}
		rooms = append(rooms, booking.Room{ID: r.ID, Name: r.Name, Area: r.Area, Department: r.Department,
			Status: string(r.Status), Active: r.Status == catalog.Active,
			OpenHour: r.OpenHour, CloseHour: r.CloseHour, Seats: seats})
	}
	return rooms, nil
}

func classroomActor(principal identity.Principal) classroom.Actor {
	return classroom.Actor{
		ID:          principal.ID,
		Department:  principal.Department,
		Permissions: principal.Permissions,
		Areas:       principal.Areas,
		ContactRefs: principal.ContactRefs,
	}
}

func bookingAuthenticate(store *identity.Store, fixture *dev.Fixture) booking.Authenticate {
	return func(ctx context.Context, token string) (booking.Actor, error) {
		session, err := store.Authenticate(ctx, token)
		if err == nil {
			role := ""
			if len(session.Principal.Roles) > 0 {
				role = session.Principal.Roles[0]
			}
			return booking.Actor{
				ID:          session.Principal.ID,
				Department:  session.Principal.Department,
				Role:        role,
				Areas:       session.Principal.Areas,
				Permissions: session.Principal.Permissions,
			}, nil
		}
		service, serviceErr := fixture.Auth(ctx, token)
		if serviceErr != nil || service.Service == "" {
			return booking.Actor{}, err
		}
		return service, nil
	}
}

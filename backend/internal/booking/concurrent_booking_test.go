package booking_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/booking"
)

func TestConcurrentRoomBookings(t *testing.T) {
	for _, tc := range []struct {
		name       string
		secondSeat string
		wantBooked int
	}{
		{"same_seat", "seat-101-01", 1},
		{"different_seats", "seat-101-02", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setupHide(t)
			start := h.now.Add(2 * time.Hour) // 10:00 in the room's time zone
			var wg sync.WaitGroup
			ready := make(chan struct{})
			var codes [2]int
			var bodies [2][]byte
			for i, seat := range []string{"seat-101-01", tc.secondSeat} {
				token := []string{"student-demo", "student2"}[i]
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-ready
					codes[i], bodies[i] = h.call("POST", "/m1/bookings", token, token, booking.BookRequest{
						RoomID: "room-101", SeatID: seat, StartAt: start, EndAt: start.Add(time.Hour),
					})
				}()
			}
			close(ready)
			wg.Wait()
			var booked int
			for i, code := range codes {
				if code == http.StatusOK {
					booked++
					continue
				}
				var reply struct{ Error struct{ Code string } }
				if code != http.StatusConflict || json.Unmarshal(bodies[i], &reply) != nil || reply.Error.Code != "RESOURCE_CONFLICT" {
					t.Fatalf("request %d returned %d: %s", i, code, bodies[i])
				}
			}
			var persisted int
			if err := h.db.QueryRow("SELECT COUNT(*) FROM m1_bookings WHERE room_id=? AND start_at=? AND status='RESERVED'", "room-101", start).Scan(&persisted); err != nil {
				t.Fatal(err)
			}
			if booked != tc.wantBooked || persisted != tc.wantBooked {
				t.Fatalf("successful=%d reserved=%d want=%d", booked, persisted, tc.wantBooked)
			}
		})
	}
}

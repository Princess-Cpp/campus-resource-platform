package booking

import (
 "context"
 "database/sql"
 "time"
)
func (s *Service)cancelRoomBookings(ctx context.Context,tx *sql.Tx,room,reason,trace string, at time.Time)error{
 rows,err:=tx.QueryContext(ctx,"SELECT "+bookingCols+" FROM m1_bookings WHERE room_id=? AND status IN ('RESERVED','CHECKED_IN') AND end_at>? FOR UPDATE",room,at);if err!=nil{return err}
 list:=[]Booking{};for rows.Next(){b,e:=scanBooking(rows);if e!=nil{rows.Close();return e};list=append(list,b)};err=rows.Err();rows.Close();if err!=nil{return err}
 for _,b:=range list{b.Status="CANCELLED";b.Reason=reason;if err=s.cancelTx(ctx,tx,b,false,trace);err!=nil{return err}};return nil
}
func (s *Service)cancelTx(ctx context.Context,tx *sql.Tx,b Booking,violation bool,trace string)error{
 if _,err:=tx.ExecContext(ctx,"UPDATE m1_bookings SET status=?,reason=? WHERE id=?",b.Status,b.Reason,b.ID);err!=nil{return err}
 if _,err:=tx.ExecContext(ctx,"UPDATE m1_sources SET active=0,version=version+1,released_at=? WHERE module='M1' AND business_id=?",s.Now().UTC(),b.ID);err!=nil{return err}
 if violation{if _,err:=tx.ExecContext(ctx,"INSERT IGNORE INTO m1_violations VALUES (?,?,?)",b.ID,b.UserID,s.Now().UTC());err!=nil{return err}}
 if err:=s.notify(ctx,tx,b,"CANCELLED");err!=nil{return err};return s.audit(ctx,tx,"scheduler",b.Reason,b.ID,"M1",trace)
}
// Tick is a deterministic, restart-safe callback for M2's eventual shared runner.
// Room locks serialize it with booking, check-in and resource operations.
func (s *Service)Tick(ctx context.Context)error{
 rows,err:=s.DB.QueryContext(ctx,"SELECT DISTINCT room_id FROM m1_bookings WHERE status IN ('RESERVED','CHECKED_IN')");if err!=nil{return err};rooms:=[]string{};for rows.Next(){var room string;if err=rows.Scan(&room);err!=nil{rows.Close();return err};rooms=append(rooms,room)};err=rows.Err();rows.Close();if err!=nil{return err}
 for _,room:=range rooms{if err=s.tickRoom(ctx,room);err!=nil{return err}};return nil
}
func (s *Service)tickRoom(ctx context.Context,room string)error{
 tx,err:=s.tx(ctx);if err!=nil{return err};defer tx.Rollback();if err=WithRoomLock(ctx,tx,room);err!=nil{return err}
 rows,err:=tx.QueryContext(ctx,"SELECT "+bookingCols+" FROM m1_bookings WHERE room_id=? AND status IN ('RESERVED','CHECKED_IN') FOR UPDATE",room);if err!=nil{return err};list:=[]Booking{};for rows.Next(){b,e:=scanBooking(rows);if e!=nil{rows.Close();return e};list=append(list,b)};err=rows.Err();rows.Close();if err!=nil{return err};now:=s.Now().UTC()
 for _,b:=range list{
  if b.Status=="RESERVED"&&!now.Before(b.StartAt.Add(15*time.Minute)){b.Status="CANCELLED";b.Reason="NO_SHOW";if err=s.cancelTx(ctx,tx,b,true,"tick");err!=nil{return err};continue}
  if b.Status=="CHECKED_IN"&&!now.Before(b.EndAt){_,err=tx.ExecContext(ctx,"UPDATE m1_bookings SET status='FINISHED' WHERE id=?",b.ID);if err!=nil{return err};_,err=tx.ExecContext(ctx,"UPDATE m1_sources SET active=0,released_at=? WHERE module='M1' AND business_id=?",now,b.ID);if err!=nil{return err};if err=s.audit(ctx,tx,"scheduler","FINISHED",b.ID,"M1","tick");err!=nil{return err};continue}
  if b.Status=="RESERVED"{
   if !now.Before(b.StartAt.Add(-15*time.Minute))&&now.Before(b.StartAt){if err=s.notify(ctx,tx,b,"PRE_REMINDER");err!=nil{return err}}
   if !now.Before(b.StartAt.Add(10*time.Minute)){if err=s.notify(ctx,tx,b,"LATE_REMINDER");err!=nil{return err}}
  }
 };return tx.Commit()
}

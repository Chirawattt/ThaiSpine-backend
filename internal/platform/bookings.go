package platform

import (
	"context"
	"time"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform/ids"
)

// Bangkok: เวลาของร้าน (ไทยไม่มีเวลาออมแสง จึงไม่ต้องพึ่งฐานข้อมูล timezone)
var Bangkok = time.FixedZone("ICT", 7*3600)

// Today = วันทำการวันนี้ YYYY-MM-DD
func Today() string { return time.Now().In(Bangkok).Format(time.DateOnly) }

// CheckBookings เรียกหลังแก้ชั้น/ห้อง/เตียง/บริการ/หมอ ใน transaction เดียวกัน: คิวล่วงหน้าต้องยังใช้ได้
// shortcut: ไม่กันกรณีจองเข้ามาพร้อมกับตอนปิด (ร้านเดียว โอกาสต่ำมาก)
func CheckBookings(ctx context.Context, q *dbgen.Queries, store ids.ID) error {
	broken, err := q.HasBrokenBooking(ctx, dbgen.HasBrokenBookingParams{StoreID: store, Today: Today()})
	if err != nil {
		return err
	}
	if broken {
		return Conflict("ยังมีคิวล่วงหน้าที่ใช้อยู่ ย้ายหรือยกเลิกคิวก่อน")
	}
	working, err := q.HasInactiveStaffAtWork(ctx, dbgen.HasInactiveStaffAtWorkParams{StoreID: store, Today: Today()})
	if err == nil && working {
		return Conflict("หมอกำลังเข้างานอยู่ เลิกงานที่หน้าเข้างานก่อน")
	}
	return err
}

package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"thaispine/internal/platform"
)

type wageDay struct {
	StaffID    string `json:"staffId"`
	Date       string `json:"date"`
	Commission int64  `json:"commission"`
	Topup      int64  `json:"topup"`
	RequestFee int64  `json:"requestFee"`
	Payable    int64  `json:"payable"`
	Paid       int64  `json:"paid"`
	Attended   bool   `json:"attended"`
}

type wages struct {
	Days   []wageDay `json:"days"`
	Clears []struct {
		ID     string `json:"id"`
		Total  int64  `json:"total"`
		Voided bool   `json:"voided"`
	} `json:"clears"`
	Open []struct {
		StaffID string `json:"staffId"`
		OrderNo string `json:"orderNo"`
	} `json:"open"`
}

// wageShop: ฝน เป็นประเภทประกัน 400 ค่ารีเควส 50; นวดไทย 60 นาที ค่ามือ 120
type wageShop struct {
	*shop
	fon, svc, today string
}

func newWageShop(t *testing.T) *wageShop {
	s := newShop(t)
	s.do(204, "POST", "/cashier/open", m{"counted": 0})
	w := &wageShop{shop: s, fon: s.id("staff", "nickname", "ฝน"), svc: s.id("services", "name", "นวดไทย"), today: time.Now().In(platform.Bangkok).Format(time.DateOnly)}
	s.exec("UPDATE staff_types SET guarantee = 40000, request_fee = 5000 WHERE id = (SELECT type_id FROM staff WHERE nickname = 'ฝน')")
	s.exec("UPDATE service_variants SET commission = 12000 WHERE service_id = $1 AND duration_min = 60", w.svc)
	return w
}

func (w *wageShop) clockIn(staff string) { w.do(204, "POST", "/attendance", m{"staffId": staff}) }

// job จองคิววันนี้ให้ ฝน (ต้องเข้างานแล้ว)
func (w *wageShop) job(start int) order {
	return w.book(w.today, w.item("นวดไทย", start, "ฝน", ""))
}

func (w *wageShop) status(o order, status string) {
	w.do(204, "POST", "/orders/"+o.ID+"/status", m{"status": status, "cancelReason": "x"})
}

func (w *wageShop) wages() (out wages) {
	w.t.Helper()
	must(w.t, json.Unmarshal([]byte(w.do(200, "GET", "/wages", nil)), &out))
	return out
}

// day = แถวค่ามือของ ฝน วันนี้ (ไม่มี = ค่าว่าง)
func (w *wageShop) day() wageDay {
	w.t.Helper()
	for _, d := range w.wages().Days {
		if d.StaffID == w.fon && d.Date == w.today {
			return d
		}
	}
	return wageDay{}
}

func (w *wageShop) expect(commission, topup, requestFee, payable, paid int64) {
	w.t.Helper()
	d := w.day()
	got := [5]int64{d.Commission, d.Topup, d.RequestFee, d.Payable, d.Paid}
	if want := [5]int64{commission, topup, requestFee, payable, paid}; got != want {
		w.t.Fatalf("ค่ามือ/เติมประกัน/รีเควส/ต้องจ่าย/จ่ายแล้ว = %v want %v", got, want)
	}
}

func (w *wageShop) clearBody(total int64) m {
	return m{"until": w.today, "staff": []m{{"staffId": w.fon, "total": total}}}
}

func TestWagesCounting(t *testing.T) {
	w := newWageShop(t)
	w.clockIn(w.fon)
	w.expect(0, 40000, 0, 40000, 0) // เข้างานอย่างเดียวได้ประกัน
	w.do(204, "DELETE", "/attendance/"+w.fon, nil)
	w.clockIn(w.fon)
	w.expect(0, 40000, 0, 40000, 0) // เข้าสองรอบได้ครั้งเดียว

	// จองเฉย ๆ ยังไม่นับ แต่บอกไว้
	booked := w.job(600)
	w.expect(0, 40000, 0, 40000, 0)
	if open := w.wages().Open; len(open) != 1 || open[0].StaffID != w.fon || open[0].OrderNo != booked.OrderNo {
		t.Fatalf("open = %+v", open)
	}
	// เริ่มบริการก็นับ ไม่ต้องกดจบ
	w.status(booked, "in_service")
	w.expect(12000, 28000, 0, 40000, 0)
	// จ่ายครบโดยไม่เคยกดเริ่มก็นับ
	paid := w.job(720)
	w.do(200, "POST", "/orders/"+paid.ID+"/payments", pay(40000, 0, cash(40000)))
	w.expect(24000, 16000, 0, 40000, 0)
	// ลูกค้าขอหมอ: ค่ารีเควสไม่ช่วยให้ถึงประกัน
	item := w.item("นวดไทย", 840, "ฝน", "")
	item["isRequest"] = true
	asked := w.book(w.today, item)
	w.status(asked, "in_service")
	w.expect(36000, 4000, 5000, 45000, 0)

	// แก้อัตรา/ประกัน/ประเภททีหลัง ของเดิมไม่เปลี่ยน; คืนเงินแล้วจ่ายใหม่ก็ไม่เปลี่ยน
	w.exec("UPDATE service_variants SET commission = 99900")
	w.exec("UPDATE staff_types SET guarantee = 90000, request_fee = 90000")
	w.do(204, "DELETE", "/attendance/"+w.fon, nil)
	w.clockIn(w.fon)
	w.do(200, "POST", "/orders/"+paid.ID+"/refund", back(40000))
	w.expect(24000, 16000, 5000, 45000, 0) // ใบที่คืนเงินและยังไม่เริ่ม ไม่นับ
	w.do(200, "POST", "/orders/"+paid.ID+"/payments", pay(40000, 0, cash(40000)))
	w.expect(36000, 4000, 5000, 45000, 0)

	// ยกเลิกงานที่เริ่มแล้ว = ไม่นับ
	w.status(asked, "cancelled")
	w.expect(24000, 16000, 0, 40000, 0)
}

func TestWagesClear(t *testing.T) {
	w := newWageShop(t)
	w.clockIn(w.fon)
	first := w.job(600)
	w.status(first, "in_service")
	w.job(660) // จองค้าง ไม่ห้ามเคลียร์

	w.do(409, "POST", "/wages/clear", w.clearBody(1))
	w.do(400, "POST", "/wages/clear", m{"until": w.tomorrow, "staff": []m{{"staffId": w.fon, "total": 40000}}})
	before := w.cashier().drawer()
	if codes := w.race("POST", "/api/v1/wages/clear", w.clearBody(40000)); codes[204] != 1 || codes[409] != 7 {
		t.Fatal(codes)
	}
	if got := w.cashier().drawer(); got != before {
		t.Fatal("เคลียร์ค่ามือต้องไม่แตะลิ้นชัก", got)
	}
	w.expect(12000, 28000, 0, 40000, 40000)

	// งานเพิ่มหลังเคลียร์: จ่ายแค่ส่วนที่เกินประกัน (480 - 400)
	for _, start := range []int{720, 780, 840} {
		w.status(w.job(start), "in_service")
	}
	w.expect(48000, 0, 0, 48000, 40000)
	w.do(204, "POST", "/wages/clear", w.clearBody(8000))
	w.expect(48000, 0, 0, 48000, 48000)

	// ยกเลิกงานหลังเคลียร์ → ติดลบ ไม่มีอะไรให้จ่าย
	w.status(first, "cancelled")
	w.expect(36000, 4000, 0, 40000, 48000)
	w.do(400, "POST", "/wages/clear", w.clearBody(-8000))

	clears := w.wages().Clears
	if len(clears) != 2 || clears[0].Total != 40000 || clears[1].Total != 8000 {
		t.Fatalf("clears = %+v", clears)
	}
	w.do(204, "POST", "/wages/clears/"+clears[0].ID+"/void", nil)
	w.do(409, "POST", "/wages/clears/"+clears[0].ID+"/void", nil)
	w.do(404, "POST", "/wages/clears/999/void", nil)
	w.expect(36000, 4000, 0, 40000, 8000)

	// ลบผู้ใช้ที่เคยเคลียร์แล้ว รอบยังต้องอยู่ให้เห็น (ไม่งั้นยกเลิกไม่ได้)
	id := w.create("/users", newUser("boss", "manager", "0800000007"))
	boss := w.env.client()
	boss.do(200, "POST", "/auth/login", creds("boss", "boss-password"))
	boss.do(204, "POST", "/wages/clear", w.clearBody(32000))
	w.do(204, "DELETE", "/users/"+id, nil)
	if got := w.wages().Clears; len(got) != 3 || got[2].Total != 32000 {
		t.Fatalf("clears = %+v", got)
	}
}

func TestWagesAttendanceAndAccess(t *testing.T) {
	w := newWageShop(t)
	cancel := func(status int) {
		w.t.Helper()
		w.do(status, "POST", "/wages/cancel-attendance", m{"staffId": w.fon, "date": w.today})
	}
	cancel(409) // ไม่มีการเข้างาน
	w.clockIn(w.fon)
	o := w.job(600)
	w.status(o, "in_service")
	cancel(409) // มีงานแล้ว
	w.status(o, "cancelled")
	w.do(204, "POST", "/wages/clear", w.clearBody(40000))
	cancel(409) // เคลียร์แล้ว
	w.do(204, "POST", "/wages/clears/"+w.wages().Clears[0].ID+"/void", nil)
	cancel(204)
	if len(w.wages().Days) != 0 {
		t.Fatalf("days = %+v", w.wages().Days)
	}

	// ต้องระบุหมอก่อนเริ่มบริการ; จ่ายโดยไม่มีหมอได้ แต่ขึ้นเตือน
	none := w.book(w.today, w.item("นวดไทย", 900, "", ""))
	contains(t, w.do(409, "POST", "/orders/"+none.ID+"/status", m{"status": "in_service"}), "ระบุหมอ")
	w.do(200, "POST", "/orders/"+none.ID+"/payments", pay(40000, 0, cash(40000)))
	if open := w.wages().Open; len(open) != 1 || open[0].StaffID != "" || open[0].OrderNo != none.OrderNo {
		t.Fatalf("open = %+v", open)
	}

	// หมอพักงานที่ยังค้างจ่ายต้องเห็น และลบไม่ได้
	w.clockIn(w.fon)
	w.do(204, "POST", "/wages/clear", w.clearBody(40000))
	w.exec("UPDATE staff SET active = false WHERE id = $1", w.fon)
	w.exec("DELETE FROM attendance")
	w.exec("DELETE FROM order_items")
	contains(t, w.do(409, "DELETE", "/staff/"+w.fon, nil), "ย้ายไปพักงานแทน")
	w.expect(0, 0, 0, 0, 40000)

	// พนักงานไม่มีสิทธิ์
	w.create("/users", newUser("desk", "staff", "0800000009"))
	desk := w.env.client()
	desk.do(200, "POST", "/auth/login", creds("desk", "desk-password"))
	desk.do(403, "GET", "/wages", nil)
	desk.do(403, "POST", "/wages/clear", w.clearBody(1))
	desk.do(403, "POST", "/wages/clears/1/void", nil)
	desk.do(403, "POST", "/wages/cancel-attendance", m{"staffId": w.fon, "date": w.today})
}

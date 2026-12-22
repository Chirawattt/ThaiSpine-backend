package server_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"thaispine/internal/platform"
)

// race ยิงคำขอเดียวกันพร้อมกัน แล้วนับสถานะที่ได้
func (s *shop) race(method, path string, body any) map[int]int {
	s.t.Helper()
	raw, _ := json.Marshal(body)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.http.Post(s.url+path, "application/json", strings.NewReader(string(raw)))
			if err != nil {
				return
			}
			res.Body.Close()
			mu.Lock()
			codes[res.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	return codes
}

type shift struct {
	No            string `json:"no"`
	Counted       int64  `json:"counted"`
	CloseExpected *int64 `json:"closeExpected"`
	Entries       []struct {
		Kind     string `json:"kind"`
		Category string `json:"category"`
		Amount   int64  `json:"amount"`
		Note     string `json:"note"`
	} `json:"entries"`
}

type cashier struct {
	Shift     *shift `json:"shift"`
	LastClose int64  `json:"lastClose"`
}

func (s *shop) cashier() (out cashier) {
	s.t.Helper()
	must(s.t, json.Unmarshal([]byte(s.do(200, "GET", "/cashier", nil)), &out))
	return out
}

func (c cashier) drawer() int64 {
	total := c.Shift.Counted
	for _, e := range c.Shift.Entries {
		total += e.Amount
	}
	return total
}

func cash(amount int64) m { return m{"method": "cash", "amount": amount} }

func pay(remaining, tip int64, payments ...m) m {
	return m{"remaining": remaining, "tip": tip, "payments": payments, "note": ""}
}

func TestCashier(t *testing.T) {
	s := newShop(t)
	contains(t, s.do(200, "GET", "/cashier", nil), `"shift":null`, `"lastClose":0`)
	contains(t, s.do(409, "POST", "/cashier/entries", m{"kind": "in", "category": "นำเงินเข้า", "amount": 100}), "NO_OPEN_SHIFT")
	contains(t, s.do(409, "POST", "/cashier/close", m{"no": "x", "counted": 0, "expected": 0}), "NO_OPEN_SHIFT")
	s.do(400, "POST", "/cashier/open", m{"counted": -1})

	if codes := s.race("POST", "/api/v1/cashier/open", m{"counted": 100000, "note": "เช้า"}); codes[204] != 1 || codes[409] != 7 {
		t.Fatal(codes)
	}
	day := time.Now().In(platform.Bangkok).Format("20060102")
	c := s.cashier()
	if c.Shift.No != day+"-1" || c.drawer() != 100000 {
		t.Fatalf("%+v", c.Shift)
	}

	s.do(204, "POST", "/cashier/entries", m{"kind": "in", "category": "นำเงินเข้า", "amount": 5000, "note": "เติมเงินทอน"})
	contains(t, s.do(409, "POST", "/cashier/entries", m{"kind": "out", "category": "ค่าไฟ", "amount": 200000}), "เงินในลิ้นชัก")
	s.do(204, "POST", "/cashier/entries", m{"kind": "out", "category": "ค่าไฟ", "amount": 2000})
	s.do(400, "POST", "/cashier/entries", m{"kind": "tip", "category": "x", "amount": 1})
	s.do(400, "POST", "/cashier/entries", m{"kind": "in", "category": " ", "amount": 1})
	s.do(400, "POST", "/cashier/entries", m{"kind": "in", "category": "x", "amount": 0})
	if got := s.cashier().drawer(); got != 103000 {
		t.Fatal(got)
	}

	// หน้าจอที่ข้อมูลเก่า ปิดกะผิดใบหรือผิดยอดไม่ได้
	contains(t, s.do(409, "POST", "/cashier/close", m{"no": day + "-9", "counted": 103000, "expected": 103000}), "ปิดไปแล้ว")
	contains(t, s.do(409, "POST", "/cashier/close", m{"no": day + "-1", "counted": 103000, "expected": 100000}), "ยอดในลิ้นชักเปลี่ยน")
	s.do(204, "POST", "/cashier/close", m{"no": day + "-1", "counted": 102000, "expected": 103000, "note": "ขาด"})
	contains(t, s.do(200, "GET", "/cashier/shifts", nil), `"no":"`+day+`-1"`, `"closeExpected":103000`, `"closeCounted":102000`, `"closeNote":"ขาด"`)
	c = s.cashier()
	if c.Shift != nil || c.LastClose != 102000 {
		t.Fatalf("%+v", c)
	}
	s.do(204, "POST", "/cashier/open", m{"counted": 0})
	if no := s.cashier().Shift.No; no != day+"-2" {
		t.Fatal(no)
	}
}

func TestPayments(t *testing.T) {
	s := newShop(t)
	first := s.item("นวดไทย", 600, "ฝน", "A1")
	first["addons"] = []m{{"addonId": s.id("addons", "name", "ยาหม่อง"), "optionId": s.id("addon_options", "name", "ยาหม่อง")}}
	o := s.book(s.tomorrow, first)
	path := "/orders/" + o.ID + "/payments"
	contains(t, s.do(409, "POST", path, pay(43000, 0, cash(43000))), "NO_OPEN_SHIFT")
	s.do(204, "POST", "/cashier/open", m{"counted": 100000})

	bank := s.create("/pay-channels", m{"method": "transfer", "bank": "กสิกรไทย", "accountNo": "1234567890", "name": "", "active": true, "logo": ""})
	visa := s.create("/pay-channels", m{"method": "card", "name": "Test Card", "active": true, "logo": ""})
	closed := s.create("/pay-channels", m{"method": "ewallet", "name": "Test Wallet", "active": false, "logo": ""})
	s.do(200, "PUT", "/settings", m{"paymentTime": "actual", "boardView": "staff", "requireGender": false, "requireAgencyRef": false, "requireCardType": true})

	for name, bad := range map[string]m{
		"เกินยอด":            pay(43000, 0, cash(43001)),
		"ทิปตอนจ่ายบางส่วน":  pay(43000, 100, cash(1000)),
		"ติดลบ":              pay(43000, 0, cash(-1), cash(43001)),
		"ทิปติดลบ":           pay(43000, -100, cash(42900)),
		"ไม่มียอด":           pay(43000, 0),
		"ช่องทางไม่รู้จัก":   pay(43000, 0, m{"method": "coupon", "amount": 43000}),
		"ช่องทางย่อยผิดชนิด": pay(43000, 0, m{"method": "cash", "amount": 43000, "channelId": bank}),
		"ช่องทางปิดอยู่":     pay(43000, 0, m{"method": "ewallet", "amount": 43000, "channelId": closed}),
		"ไม่เลือกบัตร":       pay(43000, 0, m{"method": "card", "amount": 43000}),
		"ยอดมหาศาล":          pay(43000, 0, cash(1<<62), cash(1<<62), cash(1<<62), cash(1<<62), cash(43000)),
	} {
		if res, out := s.send("POST", "/api/v1"+path, bad); res.StatusCode != 400 && res.StatusCode != 409 {
			t.Fatal(name, res.StatusCode, out)
		}
	}
	contains(t, s.do(409, "POST", path, pay(1000, 0, cash(1000))), "ยอดของออเดอร์เปลี่ยน")

	// จ่ายบางส่วนพร้อมกัน 8 คำขอ (กดซ้ำ/สองเครื่อง) เข้าแค่ครั้งเดียว
	if codes := s.race("POST", "/api/v1"+path, pay(43000, 0, cash(10000))); codes[200] != 1 || codes[409] != 7 {
		t.Fatal(codes)
	}
	list := s.do(200, "GET", "/orders", nil)
	// จองของพรุ่งนี้แต่จ่ายวันนี้: ใบเสร็จต้องใช้วันที่รับเงิน
	contains(t, list, `"method":"cash"`, `"amount":10000`, `"date":"`+time.Now().In(platform.Bangkok).Format(time.DateOnly)+`","at":`)
	if strings.Contains(list, "receiptNo") {
		t.Fatal("ยังจ่ายไม่ครบ ต้องไม่มีเลขใบเสร็จ")
	}
	contains(t, s.do(409, "PUT", o.item()+"/addons", m{"addons": []m{}}), "รับเงินแล้ว")
	contains(t, s.do(409, "POST", "/orders/"+o.ID+"/status", m{"status": "cancelled", "cancelReason": "x"}), "รับเงินแล้ว")
	contains(t, s.do(409, "POST", "/orders/"+o.ID+"/status", m{"status": "no_show"}), "รับเงินแล้ว")

	// จ่ายครบแบบแบ่งสองช่องทาง + ทิป
	body := pay(33000, 2000, cash(5000), m{"method": "transfer", "amount": 30000, "channelId": bank})
	body["note"] = "โอนแล้ว"
	year := strconv.Itoa(time.Now().In(platform.Bangkok).Year() + 543)[2:]
	contains(t, s.do(200, "POST", path, body), `"receiptNo":"R`+year+`00000001"`, `"tip":2000`, `"payNote":"โอนแล้ว"`, `"channelId":"`+bank+`"`)
	contains(t, s.do(409, "POST", path, pay(0, 0, cash(1))), "ชำระครบ")
	c := s.cashier()
	// 100000 + 10000 + 5000 - 2000 (ทิปออกจากลิ้นชัก)
	if c.drawer() != 113000 {
		t.Fatalf("%d %+v", c.drawer(), c.Shift.Entries)
	}
	last := c.Shift.Entries[len(c.Shift.Entries)-1]
	if last.Kind != "tip" || last.Category != "ทิปหมอ" || last.Amount != -2000 || last.Note != "ทิป #"+o.OrderNo {
		t.Fatalf("%+v", last)
	}

	// ใบเสร็จเรียงต่อกัน; บัตรที่เลือกชนิดแล้ว และทิปผ่านบัตรก็ออกจากลิ้นชัก
	o2 := s.book(s.tomorrow, s.item("นวดไทย", 720, "ฝน", "A1"))
	contains(t, s.do(200, "POST", "/orders/"+o2.ID+"/payments", pay(40000, 5000, m{"method": "card", "amount": 45000, "channelId": visa})), `"receiptNo":"R`+year+`00000002"`)
	if got := s.cashier().drawer(); got != 108000 {
		t.Fatal(got)
	}
	contains(t, s.do(409, "DELETE", "/pay-channels/"+visa, nil), "มีการรับเงิน")

	cancelled := s.book(s.tomorrow, s.item("นวดไทย", 840, "", ""))
	s.do(204, "POST", "/orders/"+cancelled.ID+"/status", m{"status": "cancelled", "cancelReason": "x"})
	contains(t, s.do(409, "POST", "/orders/"+cancelled.ID+"/payments", pay(40000, 0, cash(40000))), "ยกเลิก")
}

func TestCommissionSnapshot(t *testing.T) {
	s := newShop(t)
	s.do(204, "POST", "/cashier/open", m{"counted": 0})
	svc := s.id("services", "name", "นวดไทย")
	fon, kaew := s.id("staff", "nickname", "ฝน"), s.id("staff", "nickname", "แก้ว")
	s.do(204, "PUT", "/commission", m{"mode": "staff", "rates": m{svc + "|60|" + fon: 15000, svc + "|60|" + kaew: 17000}})
	o := s.book(s.tomorrow, s.item("นวดไทย", 600, "ฝน", "A1"))
	s.do(200, "POST", "/orders/"+o.ID+"/payments", pay(40000, 0, cash(40000)))
	commission := func() string { return s.scalar("SELECT commission::text FROM order_items WHERE order_id = $1", o.ID) }
	if commission() != "15000" {
		t.Fatal(commission())
	}
	// แก้อัตราทีหลังไม่ย้อนกระทบ; ย้ายเวลาเฉย ๆ ไม่คิดใหม่; เปลี่ยนหมอคิดตามหมอใหม่
	s.do(204, "PUT", "/commission", m{"mode": "staff", "rates": m{svc + "|60|" + fon: 1, svc + "|60|" + kaew: 17000}})
	move := func(staff string, start int) {
		s.do(204, "PUT", o.item(), m{"start": start, "staffId": staff, "bedId": s.id("beds", "name", "A1")})
	}
	move(fon, 660)
	if commission() != "15000" {
		t.Fatal(commission())
	}
	move(kaew, 660)
	if commission() != "17000" {
		t.Fatal(commission())
	}
}

// ร้านตั้งให้ลงเวลาชำระตามคิว: คิวเมื่อวาน 10.00 ที่เพิ่งจ่าย ลงวันเวลาของคิว
func TestPaymentTimeByBooking(t *testing.T) {
	s := newShop(t)
	s.do(204, "POST", "/cashier/open", m{"counted": 0})
	s.do(200, "PUT", "/settings", m{"paymentTime": "booking", "boardView": "staff", "requireGender": false, "requireAgencyRef": false, "requireCardType": false})
	today := time.Now().In(platform.Bangkok)
	o := s.book(today.Format(time.DateOnly), s.item("นวดไทย", 600, "", ""))
	s.exec("UPDATE orders SET business_date = business_date - 1 WHERE id = $1", o.ID)
	s.exec("UPDATE order_items SET business_date = business_date - 1 WHERE order_id = $1", o.ID)
	yesterday := today.AddDate(0, 0, -1).Format(time.DateOnly)
	contains(t, s.do(200, "POST", "/orders/"+o.ID+"/payments", pay(40000, 0, cash(40000))), `"date":"`+yesterday+`","at":600`)
}

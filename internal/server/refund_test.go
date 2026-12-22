package server_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"thaispine/internal/platform"
)

type refunded struct {
	Tip       int64  `json:"tip"`
	ReceiptNo string `json:"receiptNo"`
	Payments  []struct {
		Method string `json:"method"`
		Amount int64  `json:"amount"`
	} `json:"payments"`
	Refunds []struct {
		ReceiptNo string `json:"receiptNo"`
		Amount    int64  `json:"amount"`
		Reason    string `json:"reason"`
		Date      string `json:"date"`
	} `json:"refunds"`
}

func (r refunded) net() (sum int64) {
	for _, p := range r.Payments {
		sum += p.Amount
	}
	return sum
}

func parse(t *testing.T, raw string) (r refunded) {
	t.Helper()
	must(t, json.Unmarshal([]byte(raw), &r))
	return r
}

func back(paid int64) m { return m{"paid": paid, "reason": "บันทึกผิด"} }

func TestRefund(t *testing.T) {
	s := newShop(t)
	s.do(204, "POST", "/cashier/open", m{"counted": 100000})
	bank := s.create("/pay-channels", m{"method": "transfer", "bank": "กสิกรไทย", "accountNo": "1234567890", "name": "", "active": true, "logo": ""})
	item := s.item("นวดไทย", 600, "ฝน", "A1")
	o := s.book(s.tomorrow, item)
	pays, refund := "/orders/"+o.ID+"/payments", "/orders/"+o.ID+"/refund"
	contains(t, s.do(409, "POST", refund, back(0)), "ยังไม่ได้รับเงิน")
	s.do(200, "POST", pays, pay(40000, 2000, cash(12000), m{"method": "transfer", "amount": 30000, "channelId": bank}))
	// ช่องทางที่ปิดไปแล้วยังต้องคืนได้
	s.exec("UPDATE pay_channels SET active = false WHERE id = $1", bank)

	s.create("/users", newUser("nok", "staff", "0800000002"))
	staff := s.env.client()
	staff.do(200, "POST", "/auth/login", creds("nok", "nok-password"))
	staff.do(403, "POST", refund, back(42000))
	s.do(400, "POST", refund, m{"paid": 42000, "reason": "  "})
	contains(t, s.do(409, "POST", refund, back(40000)), "ยอดของออเดอร์เปลี่ยน")

	// กดพร้อมกัน 8 ครั้ง คืนครั้งเดียว
	if codes := s.race("POST", "/api/v1"+refund, back(42000)); codes[200] != 1 || codes[409] != 7 {
		t.Fatal(codes)
	}
	year := strconv.Itoa(time.Now().In(platform.Bangkok).Year() + 543)[2:]
	list := []refunded{}
	must(t, json.Unmarshal([]byte(s.do(200, "GET", "/orders", nil)), &list))
	got := list[0]
	if got.net() != 0 || got.Tip != 0 || got.ReceiptNo != "" || len(got.Payments) != 4 || len(got.Refunds) != 1 {
		t.Fatalf("%+v", got)
	}
	if r := got.Refunds[0]; r.ReceiptNo != "R"+year+"00000001" || r.Amount != 42000 || r.Reason != "บันทึกผิด" || r.Date != time.Now().In(platform.Bangkok).Format(time.DateOnly) {
		t.Fatalf("%+v", r)
	}
	c := s.cashier()
	// เงินสดออกจากลิ้นชัก ทิปกลับเข้า
	e := c.Shift.Entries
	out, tip := e[len(e)-2], e[len(e)-1]
	if c.drawer() != 100000 || out.Kind != "refund" || out.Category != "คืนเงิน" || out.Amount != -12000 || out.Note != "#"+o.OrderNo ||
		tip.Kind != "tip" || tip.Amount != 2000 || tip.Note != "คืนทิป #"+o.OrderNo {
		t.Fatalf("%d %+v", c.drawer(), e)
	}

	// รับใหม่ได้เลขใบเสร็จถัดไป แล้วคืนอีกรอบต้องกลับแค่แถวใหม่
	contains(t, s.do(200, "POST", pays, pay(40000, 0, cash(40000))), `"receiptNo":"R`+year+`00000002"`)
	got = parse(t, s.do(200, "POST", refund, back(40000)))
	if got.net() != 0 || len(got.Payments) != 6 || len(got.Refunds) != 2 || got.Refunds[1].ReceiptNo != "R"+year+"00000002" {
		t.Fatalf("%+v", got)
	}
	if d := s.cashier().drawer(); d != 100000 {
		t.Fatal(d)
	}

	// คืนแล้วยกเลิกได้ และเตียง/หมอว่างให้จองใหม่
	s.do(204, "POST", "/orders/"+o.ID+"/status", m{"status": "cancelled", "cancelReason": "ลูกค้ายกเลิก"})
	s.book(s.tomorrow, item)
}

// คืนเงินที่รับในกะก่อน: เงินออกจากลิ้นชักกะปัจจุบัน กะที่ปิดแล้วไม่ถูกแก้
func TestRefundLaterShift(t *testing.T) {
	s := newShop(t)
	s.do(204, "POST", "/cashier/open", m{"counted": 0})
	o := s.book(s.tomorrow, s.item("นวดไทย", 600, "", ""))
	refund := "/orders/" + o.ID + "/refund"
	s.do(200, "POST", "/orders/"+o.ID+"/payments", pay(40000, 0, cash(10000)))
	s.do(204, "POST", "/cashier/close", m{"no": s.cashier().Shift.No, "counted": 10000, "expected": 10000})
	before := s.do(200, "GET", "/cashier/shifts", nil)
	contains(t, s.do(409, "POST", refund, back(10000)), "NO_OPEN_SHIFT")

	s.do(204, "POST", "/cashier/open", m{"counted": 5000})
	contains(t, s.do(409, "POST", refund, back(10000)), "เงินในลิ้นชักไม่พอ")
	s.do(204, "POST", "/cashier/entries", m{"kind": "in", "category": "นำเงินเข้า", "amount": 5000})
	s.do(200, "POST", refund, back(10000))
	if d := s.cashier().drawer(); d != 0 {
		t.Fatal(d)
	}
	if after := s.do(200, "GET", "/cashier/shifts", nil); after != before {
		t.Fatal(after)
	}
	// คืนแล้วแก้บริการเสริมได้อีก
	s.do(204, "PUT", o.item()+"/addons", m{"addons": []m{}})

	// บิลยอด 0 มีใบเสร็จ ต้องยกเลิกใบเสร็จได้
	s.exec("UPDATE order_items SET price = 0 WHERE order_id = $1", o.ID)
	contains(t, s.do(200, "POST", "/orders/"+o.ID+"/payments", pay(0, 0)), `"receiptNo":"R`)
	if got := parse(t, s.do(200, "POST", refund, back(0))); got.ReceiptNo != "" || got.Refunds[len(got.Refunds)-1].ReceiptNo == "" {
		t.Fatalf("%+v", got)
	}
}

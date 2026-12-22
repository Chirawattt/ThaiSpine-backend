package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"thaispine/internal/platform"
	"thaispine/internal/store"
)

// shop = ร้านที่ใส่ชุดตัวอย่างแล้ว พร้อมทางลัดหา id ด้วยชื่อ
type shop struct {
	*client
	tomorrow string
}

func newShop(t *testing.T) *shop {
	e := setup(t)
	must(t, store.SeedSample(context.Background(), e.app))
	return &shop{e.owner(), time.Now().In(platform.Bangkok).AddDate(0, 0, 1).Format(time.DateOnly)}
}

func (s *shop) id(table, column, value string) string {
	s.t.Helper()
	return s.scalar("SELECT id::text FROM "+table+" WHERE "+column+" = $1", value)
}

func (s *shop) item(service string, start int, staff, bed string) m {
	s.t.Helper()
	out := m{"serviceId": s.id("services", "name", service), "duration": 60, "start": start, "staffId": nil, "bedId": nil, "isRequest": false}
	if staff != "" {
		out["staffId"] = s.id("staff", "nickname", staff)
	}
	if bed != "" {
		out["bedId"] = s.id("beds", "name", bed)
	}
	return out
}

func (s *shop) booking(date string, items ...m) m {
	s.t.Helper()
	return m{"date": date, "channelId": s.id("channels", "kind", "walkin"), "guests": []m{{"name": "Walk-in", "items": items}}}
}

type order struct {
	ID      string `json:"id"`
	OrderNo string `json:"orderNo"`
	Status  string `json:"status"`
	Guests  []struct {
		Items []struct {
			ID        string  `json:"id"`
			Price     int64   `json:"price"`
			Start     int     `json:"start"`
			StaffID   *string `json:"staffId"`
			BedID     *string `json:"bedId"`
			IsRequest bool    `json:"isRequest"`
		} `json:"items"`
	} `json:"guests"`
}

func (s *shop) book(date string, items ...m) order {
	s.t.Helper()
	var o order
	must(s.t, json.Unmarshal([]byte(s.do(200, "POST", "/orders", s.booking(date, items...))), &o))
	return o
}

func (o order) item() string { return "/orders/" + o.ID + "/items/" + o.Guests[0].Items[0].ID }

func TestOrders(t *testing.T) {
	s := newShop(t)
	first := s.item("นวดไทย", 600, "ฝน", "A1")
	first["price"] = 1 // ราคามาจากฐานข้อมูลเท่านั้น
	first["addons"] = []m{{"addonId": s.id("addons", "name", "ยาหม่อง"), "optionId": s.id("addon_options", "name", "ยาหม่อง")}}
	o := s.book(s.tomorrow, first)
	prefix := strings.ReplaceAll(s.tomorrow[2:], "-", "")
	if o.OrderNo != prefix+"-001" || o.Status != "booked" || o.Guests[0].Items[0].Price != 40000 {
		t.Fatalf("%+v", o)
	}
	if o2 := s.book(s.tomorrow, s.item("นวดไทย", 660, "ฝน", "A1")); o2.OrderNo != prefix+"-002" {
		t.Fatal(o2.OrderNo)
	}
	list := s.do(200, "GET", "/orders", nil)
	contains(t, list, `"payments":[]`, `"tip":0`, `"name":"ยาหม่อง"`, `"price":3000`, `"date":"`+s.tomorrow+`"`, `"start":600`)
	if out := s.do(200, "GET", "/orders?from=2999-01-01", nil); strings.TrimSpace(out) != "[]" {
		t.Fatal(out)
	}

	// หมอ/เตียงชนกัน — ทั้งกับออเดอร์อื่นและในใบเดียวกัน; ยังไม่ระบุไม่ชน
	contains(t, s.do(409, "POST", "/orders", s.booking(s.tomorrow, s.item("นวดไทย", 630, "ฝน", "B1"))), "หมอฝนมีคิวอื่น")
	contains(t, s.do(409, "POST", "/orders", s.booking(s.tomorrow, s.item("นวดไทย", 630, "แก้ว", "A1"))), "เตียง A1 ไม่ว่าง")
	s.do(409, "POST", "/orders", s.booking(s.tomorrow, s.item("นวดไทย", 900, "นก", ""), s.item("นวดไทย", 930, "นก", "")))
	s.book(s.tomorrow, s.item("นวดไทย", 600, "", ""), s.item("นวดไทย", 600, "", ""))

	today := time.Now().In(platform.Bangkok).Format(time.DateOnly)
	for name, bad := range map[string]m{
		"อดีต":                s.booking("2020-01-01", s.item("นวดไทย", 600, "", "")),
		"ก่อนร้านเปิด":        s.booking(today, s.item("นวดไทย", 585, "", "")),
		"เกินเที่ยงคืน":       s.booking(today, s.item("นวดไทย", 1410, "", "")),
		"ไม่ลง 15 นาที":       s.booking(today, s.item("นวดไทย", 605, "", "")),
		"ไม่มีบริการ":         {"date": today, "channelId": s.id("channels", "kind", "walkin"), "guests": []m{{"name": "a", "items": []m{}}}},
		"ไม่มีช่วงเวลานี้":    s.booking(today, m{"serviceId": s.id("services", "name", "นวดไทย"), "duration": 45, "start": 600}),
		"เตียงผิดชนิด":        s.booking(today, s.item("นวดไทย", 600, "", "F1")),
		"หมอพักงาน":           s.booking(today, s.item("นวดไทย", 600, "เมย์", "")),
		"บริการเสริมผิดกลุ่ม": s.booking(today, m{"serviceId": s.id("services", "name", "นวดเท้า"), "duration": 60, "start": 600, "addons": first["addons"]}),
	} {
		if res, out := s.send("POST", "/api/v1/orders", bad); res.StatusCode != 400 && res.StatusCode != 409 {
			t.Fatal(name, res.StatusCode, out)
		}
	}

	// ร้านบังคับรหัสอ้างอิงเอเจนซี่
	s.do(200, "PUT", "/settings", m{"paymentTime": "actual", "boardView": "staff", "requireGender": false, "requireAgencyRef": true, "requireCardType": false})
	agency := s.booking(s.tomorrow, s.item("นวดไทย", 1320, "", ""))
	agency["channelId"] = s.id("channels", "name", "Klook")
	contains(t, s.do(400, "POST", "/orders", agency), "รหัสอ้างอิง")
	agency["agencyRef"] = "KL-1"
	contains(t, s.do(200, "POST", "/orders", agency), `"agencyRef":"KL-1"`)

	// จองพร้อมกันได้สำเร็จอันเดียว
	body, _ := json.Marshal(s.booking(s.tomorrow, s.item("นวดไทย", 1200, "นก", "")))
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.http.Post(s.url+"/api/v1/orders", "application/json", strings.NewReader(string(body)))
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
	if codes[200] != 1 || codes[409] != 7 {
		t.Fatal(codes)
	}
}

func TestOrderStatusMoveAddons(t *testing.T) {
	s := newShop(t)
	o := s.book(s.tomorrow, s.item("นวดไทย", 600, "ฝน", "A1"))
	other := s.book(s.tomorrow, s.item("นวดไทย", 720, "แก้ว", "A2"))
	move := func(status, start int, staff, bed string) string {
		t.Helper()
		body := s.item("นวดไทย", start, staff, bed)
		delete(body, "isRequest")
		return s.do(status, "PUT", o.item(), body)
	}
	move(204, 660, "ฝน", "A1") // ทับช่วงเดิมของตัวเองได้
	contains(t, move(409, 690, "แก้ว", "A1"), "หมอแก้วมีคิวอื่น")
	contains(t, move(409, 690, "ฝน", "A2"), "เตียง A2 ไม่ว่าง")
	contains(t, move(409, 660, "ฝน", "F1"), "ใช้เก้าอี้ F1 ไม่ได้")
	contains(t, move(409, 660, "เมย์", "A1"), "พักงาน")
	move(400, 1410, "ฝน", "A1")
	move(204, 900, "", "")

	// "ลูกค้าขอ" หลุดเมื่อเปลี่ยนหมอ
	s.exec("UPDATE order_items SET is_request = true")
	move(204, 900, "นก", "A1")
	if got := s.scalar("SELECT is_request::text FROM order_items WHERE order_id = $1", o.ID); got != "false" {
		t.Fatal(got)
	}

	// บริการเสริม: ของเดิมคงราคา ณ ตอนเลือก แม้แก้ราคาในตั้งค่าแล้ว
	addon := m{"addonId": s.id("addons", "name", "ยาหม่อง"), "optionId": s.id("addon_options", "name", "ยาหม่อง")}
	s.do(204, "PUT", o.item()+"/addons", m{"addons": []m{addon}})
	s.exec("UPDATE addon_options SET price = 9900")
	s.do(204, "PUT", o.item()+"/addons", m{"addons": []m{addon}})
	contains(t, s.do(200, "GET", "/orders", nil), `"price":3000`)
	s.do(204, "PUT", o.item()+"/addons", m{"addons": []m{}})
	s.do(404, "PUT", "/orders/"+o.ID+"/items/999/addons", m{"addons": []m{}})

	status := "/orders/" + o.ID + "/status"
	s.do(409, "POST", status, m{"status": "completed"}) // ต้องเริ่มบริการก่อน
	s.do(204, "POST", status, m{"status": "in_service"})
	s.do(409, "POST", status, m{"status": "no_show"})
	s.do(204, "POST", status, m{"status": "completed"})
	s.do(409, "POST", status, m{"status": "cancelled", "cancelReason": "x"})
	s.do(400, "POST", status, m{"status": "booked"})
	s.do(404, "POST", "/orders/999/status", m{"status": "in_service"})

	// ยกเลิกแล้วช่องว่างให้คนอื่นจองได้ และย้าย/แก้ต่อไม่ได้
	cancel := "/orders/" + other.ID + "/status"
	s.do(400, "POST", cancel, m{"status": "cancelled"})
	s.do(204, "POST", cancel, m{"status": "cancelled", "cancelReason": "จองซ้ำ"})
	contains(t, s.do(200, "GET", "/orders", nil), `"cancelReason":"จองซ้ำ"`)
	s.book(s.tomorrow, s.item("นวดไทย", 720, "แก้ว", "A2"))
	s.do(409, "PUT", other.item(), s.item("นวดไทย", 1000, "", ""))
	s.do(409, "PUT", other.item()+"/addons", m{"addons": []m{}})

	// คิววันก่อนย้ายไม่ได้
	s.exec("UPDATE orders SET business_date = '2020-01-01' WHERE id = $1", o.ID)
	move(409, 600, "ฝน", "A1")
}

func TestAttendance(t *testing.T) {
	s := newShop(t)
	fon, kaew, may := s.id("staff", "nickname", "ฝน"), s.id("staff", "nickname", "แก้ว"), s.id("staff", "nickname", "เมย์")
	queue := func(ids ...string) {
		t.Helper()
		want := `{"ids":[`
		for i, id := range ids {
			if i > 0 {
				want += ","
			}
			want += `"` + id + `"`
		}
		if got := strings.TrimSpace(s.do(200, "GET", "/attendance", nil)); got != want+"]}" {
			t.Fatal(got, ids)
		}
	}
	queue()
	s.do(204, "POST", "/attendance", m{"staffId": fon})
	s.do(204, "POST", "/attendance", m{"staffId": kaew})
	s.do(204, "POST", "/attendance", m{"staffId": fon}) // กดซ้ำไม่เปลี่ยนคิว
	queue(fon, kaew)
	s.do(409, "POST", "/attendance", m{"staffId": may})
	s.do(409, "POST", "/attendance", m{"staffId": "999"})
	s.do(204, "PUT", "/attendance", m{"ids": []string{kaew, fon}})
	queue(kaew, fon)

	// วันนี้ย้ายคิวให้หมอที่ยังไม่เข้างานไม่ได้
	today := time.Now().In(platform.Bangkok).Format(time.DateOnly)
	o := s.book(today, s.item("นวดไทย", 600, "", ""))
	contains(t, s.do(409, "PUT", o.item(), s.item("นวดไทย", 600, "นก", "")), "ยังไม่เข้างาน")
	s.do(204, "PUT", o.item(), s.item("นวดไทย", 600, "ฝน", ""))

	s.do(204, "DELETE", "/attendance/"+kaew, nil)
	queue(fon)
	s.do(204, "POST", "/attendance", m{"staffId": kaew})
	queue(fon, kaew)
	// เก็บประวัติเริ่ม/เลิกไว้
	if got := s.scalar("SELECT concat_ws(' ', count(*), count(ended_at)) FROM attendance"); got != "3 1" {
		t.Fatal(got)
	}
}

// ของที่ออเดอร์อ้างอยู่ ลบ/ปิดไม่ได้
func TestInUse(t *testing.T) {
	s := newShop(t)
	klook := s.id("channels", "name", "Klook")
	body := s.booking(s.tomorrow, s.item("นวดไทย", 600, "ฝน", "A1"))
	body["channelId"] = klook
	var o order
	must(t, json.Unmarshal([]byte(s.do(200, "POST", "/orders", body)), &o))

	svc, fon, bed := s.id("services", "name", "นวดไทย"), s.id("staff", "nickname", "ฝน"), s.id("beds", "name", "A1")
	room, floor := s.id("rooms", "code", "A"), s.id("floors", "name", "ชั้น 1")
	get := func(path, id string) m {
		t.Helper()
		var list []m
		must(t, json.Unmarshal([]byte(s.do(200, "GET", path, nil)), &list))
		for _, x := range list {
			if x["id"] == id {
				return x
			}
		}
		t.Fatal("ไม่พบ", path, id)
		return nil
	}
	contains(t, s.do(409, "DELETE", "/channels/"+klook, nil), "มีออเดอร์")
	contains(t, s.do(409, "DELETE", "/services/"+svc, nil), "มีออเดอร์")
	contains(t, s.do(409, "DELETE", "/staff/"+fon, nil), "ลบไม่ได้")
	contains(t, s.do(409, "DELETE", "/beds/"+bed, nil), "มีออเดอร์")

	service := get("/services", svc)
	service["variants"] = []m{variant(90, 55000, 18000)}
	contains(t, s.do(409, "PUT", "/services/"+svc, service), "มีออเดอร์")

	for path, patch := range map[string]m{
		"/beds/" + bed:     {"active": false},
		"/rooms/" + room:   {"active": false},
		"/floors/" + floor: {"active": false},
		"/staff/" + fon:    {"active": false},
		"/services/" + svc: {"bedKinds": []string{"chair"}},
	} {
		parts := strings.Split(path, "/")
		v := get("/"+parts[1], parts[2])
		for k, x := range patch {
			v[k] = x
		}
		contains(t, s.do(409, "PUT", path, v), "คิวล่วงหน้า")
	}
	b := get("/beds", bed)
	b["kind"] = "chair"
	contains(t, s.do(409, "PUT", "/beds/"+bed, b), "คิวล่วงหน้า")
	staff := get("/staff", fon)
	staff["serviceIds"] = []string{s.id("services", "name", "นวดเท้า")}
	contains(t, s.do(409, "PUT", "/staff/"+fon, staff), "คิวล่วงหน้า")

	// ยกเลิกแล้วปิดได้
	s.do(204, "POST", "/orders/"+o.ID+"/status", m{"status": "cancelled", "cancelReason": "x"})
	b["kind"], b["active"] = "bed", false
	s.do(200, "PUT", "/beds/"+bed, b)

	// กำลังเข้างานอยู่ ปิดหรือลบหมอไม่ได้; มีประวัติเข้างานแล้วลบไม่ได้
	kaew := s.id("staff", "nickname", "แก้ว")
	s.do(204, "POST", "/attendance", m{"staffId": kaew})
	k := get("/staff", kaew)
	k["active"] = false
	contains(t, s.do(409, "PUT", "/staff/"+kaew, k), "เข้างาน")
	s.do(204, "DELETE", "/attendance/"+kaew, nil)
	s.do(200, "PUT", "/staff/"+kaew, k)
	s.do(409, "DELETE", "/staff/"+kaew, nil)
}

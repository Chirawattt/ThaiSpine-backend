package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"thaispine/internal/dbgen"
	"thaispine/internal/identity"
	"thaispine/internal/platform"
	"thaispine/internal/server"
	"thaispine/internal/store"
)

const ownerPassword, ownerPIN = "owner-test-pass", "1111"

type env struct {
	t   *testing.T
	url string
	app *platform.App
}

type client struct {
	*env
	http *http.Client
}

// setup ล้างฐานข้อมูล test แล้วสร้างร้านกับเจ้าของ
func setup(t *testing.T) *env {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ไม่ได้ตั้ง TEST_DATABASE_URL")
	}
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(dsn)
	must(t, err)
	// ฐานข้อมูลจะถูกล้าง จึงรับเฉพาะชื่อที่ลงท้าย _test
	if !strings.HasSuffix(cfg.Database, "_test") {
		t.Fatalf("TEST_DATABASE_URL ต้องชี้ฐานข้อมูลที่ชื่อลงท้าย _test (ได้ %q)", cfg.Database)
	}
	admin := cfg.Copy()
	admin.Database = "postgres"
	conn, err := pgx.ConnectConfig(ctx, admin)
	must(t, err)
	var exists bool
	must(t, conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", cfg.Database).Scan(&exists))
	if !exists {
		_, err = conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{cfg.Database}.Sanitize())
		must(t, err)
	}
	conn.Close(ctx)
	conn, err = pgx.ConnectConfig(ctx, cfg)
	must(t, err)
	_, err = conn.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public")
	must(t, err)
	conn.Close(ctx)

	pool, err := platform.Open(ctx, dsn)
	must(t, err)
	t.Cleanup(pool.Close)
	app := platform.New(pool, false)
	must(t, app.Tx(ctx, func(q *dbgen.Queries) error {
		id, err := store.CreateDefault(ctx, q)
		if err != nil {
			return err
		}
		return identity.CreateOwner(ctx, q, id, dbgen.ListUsersRow{UserID: "owner", FirstName: "O", LastName: "W", Email: "owner@example.com", Phone: "0800000001"}, ownerPassword, ownerPIN)
	}))
	srv := httptest.NewServer(server.New(app))
	t.Cleanup(srv.Close)
	return &env{t, srv.URL, app}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e, &http.Client{Jar: jar}}
}

func (c *client) send(method, path string, body any, headers ...string) (*http.Response, string) {
	var r io.Reader
	if s, ok := body.(string); ok {
		r = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.url+path, r)
	must(c.t, err)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	must(c.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// do เรียก API แล้วตรวจ status; path ไม่ต้องใส่ /api/v1
func (c *client) do(status int, method, path string, body any) string {
	c.t.Helper()
	res, out := c.send(method, "/api/v1"+path, body)
	if res.StatusCode != status {
		c.t.Fatalf("%s %s: status %d want %d: %s", method, path, res.StatusCode, status, out)
	}
	return out
}

// create = POST แล้วคืน id
func (c *client) create(path string, body any) string {
	c.t.Helper()
	var v struct{ ID string }
	must(c.t, json.Unmarshal([]byte(c.do(200, "POST", path, body)), &v))
	return v.ID
}

type m = map[string]any

func creds(identifier, password string) m { return m{"identifier": identifier, "password": password} }

func (e *env) owner() *client {
	c := e.client()
	c.do(200, "POST", "/auth/login", creds("owner", ownerPassword))
	return c
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	_, err := e.app.Pool.Exec(context.Background(), sql, args...)
	must(e.t, err)
}

func (e *env) scalar(sql string, args ...any) (out string) {
	e.t.Helper()
	must(e.t, e.app.Pool.QueryRow(context.Background(), sql, args...).Scan(&out))
	return out
}

func contains(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Fatalf("ไม่พบ %q ใน %s", p, s)
		}
	}
}

func newUser(userID, role, phone string) m {
	return m{"userId": userID, "firstName": "A", "lastName": "B", "email": userID + "@example.com", "phone": phone,
		"role": role, "active": true, "password": userID + "-password", "pin": "2222"}
}

func TestAuth(t *testing.T) {
	e := setup(t)
	c := e.client()
	if res, _ := c.send("GET", "/healthz", nil); res.StatusCode != 200 {
		t.Fatal("healthz", res.StatusCode)
	}
	c.do(401, "GET", "/me", nil)
	c.do(401, "POST", "/auth/login", creds("owner", "wrong"))
	c.do(401, "POST", "/auth/login", creds("nobody", "wrong"))
	for _, ident := range []string{"OWNER", "owner@example.com", "080-000-0001"} {
		e.client().do(200, "POST", "/auth/login", creds(ident, ownerPassword))
	}

	res, out := c.send("POST", "/api/v1/auth/login", creds("owner", ownerPassword))
	contains(t, out, `"userId":"owner"`, `"passwordSet":true`)
	if ck := res.Cookies()[0]; ck.MaxAge != 0 || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie ไม่จดจำ: %+v", ck)
	}
	res, _ = e.client().send("POST", "/api/v1/auth/login", m{"identifier": "owner", "password": ownerPassword, "remember": true})
	if res.Cookies()[0].MaxAge != 30*24*3600 {
		t.Fatal("จดจำฉันต้องอยู่ 30 วัน")
	}
	c.do(200, "GET", "/me", nil)
	c.do(204, "POST", "/auth/logout", nil)
	c.do(401, "GET", "/me", nil)

	c = e.owner()
	e.exec("UPDATE sessions SET expires_at = now() - interval '1 second'")
	c.do(401, "GET", "/me", nil)

	// ผิด 5 ครั้งล็อก แม้รหัสถูกก็เข้าไม่ได้
	for range 5 {
		c.do(401, "POST", "/auth/login", creds("owner", "wrong"))
	}
	c.do(429, "POST", "/auth/login", creds("owner", ownerPassword))
	e.exec("UPDATE users SET password_locked_until = now() - interval '1 second'")
	c.do(200, "POST", "/auth/login", creds("owner", ownerPassword))

	// คำขอข้ามเว็บถูกปฏิเสธ
	res, _ = c.send("POST", "/api/v1/auth/logout", nil, "Sec-Fetch-Site", "cross-site")
	if res.StatusCode != 403 {
		t.Fatal("cross-site ต้อง 403 ได้", res.StatusCode)
	}

	must(t, identity.ResetPassword(context.Background(), e.app, "owner", "brand-new-password"))
	c.do(401, "GET", "/me", nil)
	c.do(200, "POST", "/auth/login", creds("owner", "brand-new-password"))
}

func TestUsersAndPIN(t *testing.T) {
	e := setup(t)
	owner := e.owner()
	staffID := owner.create("/users", newUser("nok", "staff", "0800000002"))
	mgrID := owner.create("/users", newUser("nam", "manager", "0800000003"))

	contains(t, owner.do(409, "POST", "/users", newUser("NOK", "staff", "0800000009")), "User ID นี้มีคนใช้แล้ว")
	owner.do(400, "POST", "/users", newUser("0812345678", "staff", "0800000009"))
	for _, patch := range []m{{"password": "short"}, {"pin": "123"}, {"pin": ""}, {"role": "boss"}} {
		u := newUser("zed", "staff", "0800000009")
		for k, v := range patch {
			u[k] = v
		}
		owner.do(400, "POST", "/users", u)
	}

	nok := e.client()
	nok.do(200, "POST", "/auth/login", creds("nok", "nok-password"))
	nok.do(200, "GET", "/users", nil)
	nok.do(200, "GET", "/floors", nil)
	nok.do(403, "POST", "/floors", m{"name": "x", "active": true})
	nok.do(403, "PUT", "/settings", m{})
	nok.do(403, "POST", "/users", newUser("zed", "owner", "0800000009"))
	nok.do(403, "PUT", "/users/"+mgrID+"/password", m{"password": "hijacked-password"})
	nok.do(204, "PUT", "/users/"+staffID+"/password", m{"password": "nok-new-password"})
	nok.do(200, "GET", "/me", nil) // เครื่องที่เปลี่ยนรหัสไม่หลุด

	ownerID := "1"
	self := m{"userId": "owner", "firstName": "O", "lastName": "W", "email": "owner@example.com", "phone": "0800000001", "role": "manager", "active": true}
	contains(t, owner.do(409, "PUT", "/users/"+ownerID, self), "เจ้าของ")
	self["role"], self["active"] = "owner", false
	owner.do(409, "PUT", "/users/"+ownerID, self)
	owner.do(409, "DELETE", "/users/"+ownerID, nil)

	// สลับด้วย PIN: ได้สิทธิ์ของคนใหม่ cookie เก่าใช้ไม่ได้ และไม่ต่ออายุเครื่อง
	terminal := e.owner()
	expiry := e.scalar("SELECT max(expires_at)::text FROM sessions WHERE user_id = 1")
	terminal.do(401, "POST", "/auth/pin", m{"userId": "nam", "pin": "9999"})
	contains(t, terminal.do(200, "POST", "/auth/pin", m{"userId": "nam", "pin": "2222"}), `"userId":"nam"`)
	contains(t, terminal.do(200, "GET", "/me", nil), `"role":"manager"`)
	terminal.do(403, "POST", "/users", newUser("zed", "staff", "0800000009"))
	if got := e.scalar("SELECT expires_at::text FROM sessions WHERE user_id = $1", mgrID); got != expiry {
		t.Fatalf("อายุ session เปลี่ยน: %s != %s", got, expiry)
	}
	e.client().do(401, "POST", "/auth/pin", m{"userId": "nam", "pin": "2222"})

	// ยิงพร้อมกันต้องได้ลองไม่เกิน 5 ครั้ง
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := terminal.http.Post(e.url+"/api/v1/auth/pin", "application/json", strings.NewReader(`{"userId":"owner","pin":"0000"}`))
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
	if codes[401] != 5 || codes[429] != 7 {
		t.Fatalf("PIN lockout: %v", codes)
	}
	terminal.do(429, "POST", "/auth/pin", m{"userId": "owner", "pin": ownerPIN})

	// พักงาน = หลุดทันที
	owner.do(200, "PUT", "/users/"+staffID, m{"userId": "nok", "firstName": "A", "lastName": "B", "email": "nok@example.com", "phone": "0800000002", "role": "staff", "active": false})
	nok.do(401, "GET", "/me", nil)
	nok.do(401, "POST", "/auth/login", creds("nok", "nok-new-password"))
	owner.do(204, "DELETE", "/users/"+staffID, nil)
	owner.do(404, "DELETE", "/users/"+staffID, nil)

	if n := e.scalar("SELECT count(*)::text FROM audit_log WHERE entity = 'user' AND actor_user_id = 1"); n == "0" {
		t.Fatal("ไม่มี audit")
	}
	if n := e.scalar(`SELECT count(*)::text FROM audit_log WHERE diff::text ILIKE '%-password%' OR diff::text ILIKE '%"pin"%'`); n != "0" {
		t.Fatal("audit มีรหัสหลุด")
	}
}

func TestSettings(t *testing.T) {
	e := setup(t)
	c := e.owner()
	var shop map[string]any
	must(t, json.Unmarshal([]byte(c.do(200, "GET", "/shop", nil)), &shop))
	info, hours := shop["info"].(m), shop["hours"].([]any)
	if info["code"] != "0001" || len(hours) != 7 {
		t.Fatal(shop)
	}
	info["name"], info["code"] = "ร้านใหม่", "9999"
	hours[0] = m{"open": false, "from": 600, "to": 600}
	contains(t, c.do(200, "PUT", "/shop", shop), `"code":"0001"`)
	contains(t, c.do(200, "GET", "/shop", nil), `"name":"ร้านใหม่"`, `{"open":false,"from":600,"to":600}`)
	hours[1] = m{"open": true, "from": 600, "to": 600}
	c.do(400, "PUT", "/shop", shop)
	shop["hours"] = hours[:6]
	c.do(400, "PUT", "/shop", shop)

	s := m{"paymentTime": "booking", "boardView": "bed", "requireGender": true, "requireAgencyRef": true, "requireCardType": false}
	c.do(200, "PUT", "/settings", s)
	contains(t, c.do(200, "GET", "/settings", nil), `"paymentTime":"booking"`, `"requireGender":true`)
	s["boardView"] = "x"
	c.do(400, "PUT", "/settings", s)

	var r m
	must(t, json.Unmarshal([]byte(c.do(200, "GET", "/receipt", nil)), &r))
	r["kind"] = "taxInvoice"
	c.do(400, "PUT", "/receipt", r)
	r["taxId"], r["logo"] = "1234567890123", "data:image/png;base64,AAAA"
	c.do(200, "PUT", "/receipt", r)
	contains(t, c.do(200, "GET", "/receipt", nil), "1234567890123", "data:image/png")
	r["logo"] = "https://evil.example/x.png"
	c.do(400, "PUT", "/receipt", r)
	if d := e.scalar("SELECT diff::text FROM audit_log WHERE entity = 'receipt'"); strings.Contains(d, "base64") {
		t.Fatal("audit เก็บรูป")
	}
}

func TestRooms(t *testing.T) {
	e := setup(t)
	c := e.owner()
	floor := c.create("/floors", m{"name": " ชั้น 1 ", "active": true})
	contains(t, c.do(200, "GET", "/floors", nil), `"name":"ชั้น 1"`)
	contains(t, c.do(409, "POST", "/floors", m{"name": "ชั้น 1", "active": true}), "มีชั้นชื่อนี้แล้ว")

	roomBody := m{"floorId": floor, "name": "ห้อง A", "code": "A", "color": "#2563eb", "private": false, "active": true}
	room := c.create("/rooms", roomBody)
	contains(t, c.do(409, "POST", "/rooms", m{"floorId": "999", "name": "B", "code": "B", "color": "", "active": true}), "เลือกชั้น")
	bed := c.create("/beds", m{"roomId": room, "name": "A1", "code": "A1", "kind": "bed", "active": true})
	c.do(400, "POST", "/beds", m{"roomId": room, "name": "A2", "code": "A2", "kind": "sofa", "active": true})

	contains(t, c.do(409, "DELETE", "/floors/"+floor, nil), "ยังมีห้อง")
	contains(t, c.do(409, "DELETE", "/rooms/"+room, nil), "ยังมีเตียง")
	roomBody["private"] = true
	c.do(200, "PUT", "/rooms/"+room, roomBody)
	contains(t, c.do(200, "GET", "/rooms", nil), `"private":true`, `"floorId":"`+floor+`"`)
	c.do(404, "PUT", "/rooms/999", roomBody)
	c.do(204, "DELETE", "/beds/"+bed, nil)
	c.do(204, "DELETE", "/rooms/"+room, nil)
	c.do(204, "DELETE", "/floors/"+floor, nil)
}

func variant(duration, price, commission int) m {
	return m{"duration": duration, "price": price, "cost": 0, "commission": commission}
}

func TestServicesStaffCommission(t *testing.T) {
	e := setup(t)
	c := e.owner()
	g1 := c.create("/service-groups", m{"name": "Massage", "active": true})
	g2 := c.create("/service-groups", m{"name": "Foot", "active": true})
	contains(t, c.do(409, "POST", "/service-groups", m{"name": "massage", "active": true}), "มีกลุ่มชื่อนี้แล้ว")
	c.do(204, "PUT", "/service-groups/order", m{"ids": []string{g2, g1}})
	if out := c.do(200, "GET", "/service-groups", nil); strings.Index(out, "Foot") > strings.Index(out, "Massage") {
		t.Fatal("เรียงกลุ่มไม่ได้", out)
	}

	svc := m{"groupId": g1, "name": "นวดไทย", "bedKinds": []string{"bed"}, "active": true,
		"variants": []m{variant(60, 40000, 12000), variant(90, 55000, 18000)}}
	sid := c.create("/services", svc)
	contains(t, c.do(200, "GET", "/services", nil), `"short":"นวดไทย"`, `"duration":90`)
	for _, bad := range []m{variant(50, 100, 0), variant(495, 100, 0), variant(60, 0, 0), variant(60, 100, 200)} {
		b := m{"groupId": g1, "name": "x", "bedKinds": []string{"bed"}, "variants": []m{bad}}
		c.do(400, "POST", "/services", b)
	}
	c.do(400, "POST", "/services", m{"groupId": g1, "name": "x", "bedKinds": []string{"bed"}, "variants": []m{variant(60, 1, 0), variant(60, 2, 0)}})
	contains(t, c.do(409, "POST", "/services", m{"groupId": "999", "name": "x", "bedKinds": []string{"bed"}, "variants": []m{variant(60, 1, 0)}}), "เลือกกลุ่ม")
	contains(t, c.do(409, "DELETE", "/service-groups/"+g1, nil), "ยังมีบริการ")

	// หมอ: ประเภทกับหมอใช้เลขคนละตัวเสมอ
	typ := c.create("/staff-types", m{"name": "ประจำ", "requestFee": 0, "guarantee": 40000})
	staffBody := m{"nickname": "ฝน", "typeId": typ, "workDays": []int{6, 0, 0}, "active": true}
	all := c.create("/staff", staffBody)
	if all == typ {
		t.Fatal("id ประเภทกับหมอชนกัน")
	}
	some := c.create("/staff", m{"nickname": "แก้ว", "typeId": typ, "workDays": []int{1}, "serviceIds": []string{sid}, "active": true})
	out := c.do(200, "GET", "/staff", nil)
	contains(t, out, `"workDays":[0,6]`, `"serviceIds":["`+sid+`"]`)
	if strings.Count(out, "serviceIds") != 1 {
		t.Fatal("ทำได้ทุกบริการต้องไม่มี serviceIds", out)
	}
	contains(t, c.do(409, "POST", "/staff", staffBody), "ชื่อเล่น")
	c.do(400, "POST", "/staff", m{"nickname": "x", "typeId": typ, "workDays": []int{7}})
	contains(t, c.do(409, "POST", "/staff", m{"nickname": "x", "typeId": typ, "workDays": []int{1}, "serviceIds": []string{"999"}}), "ไม่พบบริการ")
	contains(t, c.do(409, "DELETE", "/staff-types/"+typ, nil), "ยังมีหมอ")

	// ค่ามือ: เก็บทั้งแบบประเภทและรายคน คีย์ที่ไม่มีจริงถูกข้าม
	rates := m{sid + "|60|" + typ: 13000, sid + "|90|" + some: 20000, sid + "|60|999999": 1}
	c.do(204, "PUT", "/commission", m{"mode": "type", "rates": rates, "base": m{sid + "|60": 12500}})
	got := c.do(200, "GET", "/commission", nil)
	contains(t, got, `"mode":"type"`, `"`+sid+`|60|`+typ+`":13000`, `"`+sid+`|90|`+some+`":20000`)
	if strings.Contains(got, "999999") {
		t.Fatal(got)
	}
	contains(t, c.do(200, "GET", "/services", nil), `"commission":12500`)
	c.do(400, "PUT", "/commission", m{"mode": "all"})
	c.do(400, "PUT", "/commission", m{"mode": "all", "rates": m{"bad": 1}})
	contains(t, c.do(200, "GET", "/commission", nil), `:13000`)

	// แก้บริการ: ช่วงที่ยังอยู่ id เดิม ช่วงที่หายถูกลบพร้อมค่ามือของช่วงนั้น
	id60 := e.scalar("SELECT id::text FROM service_variants WHERE duration_min = 60")
	svc["variants"] = []m{variant(60, 45000, 12500), variant(120, 70000, 24000)}
	c.do(200, "PUT", "/services/"+sid, svc)
	if e.scalar("SELECT id::text FROM service_variants WHERE duration_min = 60") != id60 {
		t.Fatal("variant id เปลี่ยน")
	}
	got = c.do(200, "GET", "/commission", nil)
	if strings.Contains(got, "|90|") || !strings.Contains(got, "|60|") {
		t.Fatal(got)
	}

	c.do(204, "DELETE", "/staff/"+some, nil)
	c.do(204, "DELETE", "/services/"+sid, nil)
	c.do(204, "DELETE", "/service-groups/"+g1, nil)
	c.do(204, "DELETE", "/staff/"+all, nil)
	c.do(204, "DELETE", "/staff-types/"+typ, nil)
}

func TestChannels(t *testing.T) {
	e := setup(t)
	c := e.owner()
	contains(t, c.do(200, "GET", "/channels", nil), `"kind":"walkin"`)
	walkin := e.scalar("SELECT id::text FROM channels WHERE kind = 'walkin'")
	c.do(409, "PUT", "/channels/"+walkin, m{"name": "x", "kind": "booking", "active": true})
	c.do(409, "DELETE", "/channels/"+walkin, nil)
	c.do(400, "POST", "/channels", m{"name": "w2", "kind": "walkin", "active": true})

	klook := m{"name": "Klook", "kind": "agency", "active": true, "commission": 15.5, "payDay": 5}
	id := c.create("/channels", klook)
	contains(t, c.do(200, "GET", "/channels", nil), `"commission":15.5`, `"payDay":5`)
	contains(t, c.do(409, "POST", "/channels", m{"name": "klook", "kind": "booking", "active": true}), "มีช่องทางชื่อนี้แล้ว")
	c.do(400, "POST", "/channels", m{"name": "x", "kind": "agency", "commission": 101})
	c.do(400, "POST", "/channels", m{"name": "x", "kind": "agency", "payDay": 32})
	klook["kind"] = "booking"
	c.do(409, "PUT", "/channels/"+id, klook)
	c.do(204, "DELETE", "/channels/"+id, nil)

	bank := m{"method": "transfer", "name": "", "active": true, "bank": "กสิกรไทย", "accountNo": "123-4-56789-0"}
	contains(t, c.do(200, "POST", "/pay-channels", bank), `"name":"กสิกรไทย"`)
	bank["accountNo"] = "1234567890"
	contains(t, c.do(409, "POST", "/pay-channels", bank), "มีบัญชีเลขที่นี้แล้ว")
	bank["accountNo"] = "123"
	c.do(400, "POST", "/pay-channels", bank)
	visa := m{"method": "card", "name": "Visa", "active": true}
	vid := c.create("/pay-channels", visa)
	c.do(409, "POST", "/pay-channels", visa)
	visa["method"] = "ewallet"
	c.do(409, "PUT", "/pay-channels/"+vid, visa)
	c.do(204, "DELETE", "/pay-channels/"+vid, nil)
}

func TestAddons(t *testing.T) {
	e := setup(t)
	c := e.owner()
	group := c.create("/service-groups", m{"name": "Massage", "active": true})
	body := m{"name": "ยาหม่อง", "groupIds": []string{group}, "active": true,
		"options": []m{{"id": "ao1712", "name": "เล็ก", "price": 3000, "commission": 0}, {"id": "ao1713", "name": "ใหญ่", "price": 5000, "commission": 500}}}
	id := c.create("/addons", body)
	small := e.scalar("SELECT id::text FROM addon_options WHERE name = 'เล็ก'")
	contains(t, c.do(200, "GET", "/addons", nil), `"groupIds":["`+group+`"]`, `"id":"`+small+`"`)

	c.do(400, "POST", "/addons", m{"name": "x", "groupIds": []string{}, "options": []m{{"name": "a", "price": 1}}})
	c.do(400, "POST", "/addons", m{"name": "x", "groupIds": []string{group}, "options": []m{}})
	c.do(400, "POST", "/addons", m{"name": "x", "groupIds": []string{group}, "options": []m{{"name": "a", "price": -1}}})
	contains(t, c.do(409, "POST", "/addons", m{"name": "x", "groupIds": []string{"999"}, "options": []m{{"name": "a", "price": 1}}}), "ไม่พบกลุ่มบริการ")

	// แก้: ตัวเลือกเดิมใช้ id เดิม ที่ไม่ส่งมาถูกลบ
	body["options"] = []m{{"id": small, "name": "เล็กพิเศษ", "price": 3500, "commission": 0}}
	out := c.do(200, "PUT", "/addons/"+id, body)
	contains(t, out, `"id":"`+small+`"`)
	if got := e.scalar("SELECT string_agg(id::text || ':' || name, ',') FROM addon_options"); got != small+":เล็กพิเศษ" {
		t.Fatal(got)
	}
	// ลบกลุ่ม = บริการเสริมหลุดจากกลุ่มนั้น
	c.do(204, "DELETE", "/service-groups/"+group, nil)
	contains(t, c.do(200, "GET", "/addons", nil), `"groupIds":[]`)
	c.do(204, "DELETE", "/addons/"+id, nil)
}

func TestCustomers(t *testing.T) {
	e := setup(t)
	owner := e.owner()
	owner.create("/users", newUser("nok", "staff", "0800000002"))
	nok := e.client()
	nok.do(200, "POST", "/auth/login", creds("nok", "nok-password"))

	thai := owner.create("/nationalities", m{"name": "ไทย", "active": true})
	nok.do(403, "POST", "/nationalities", m{"name": "จีน", "active": true})
	contains(t, owner.do(409, "POST", "/nationalities", m{"name": "ไทย", "active": true}), "มีชื่อนี้แล้ว")
	owner.create("/occupations", m{"name": "เกษียณ", "active": true})

	// พนักงานทั่วไปสร้างลูกค้าได้
	body := m{"nickname": "มาลี", "phone": "082-345-6789", "nationality": "ไทย", "occupation": "เกษียณ", "birthday": "1988-03-05", "notes": []m{{"text": "ความดันสูง"}}}
	out := nok.do(200, "POST", "/customers", body)
	contains(t, out, `"memberCode":"`, `0001"`, `"nationality":"ไทย"`, `"birthday":"1988-03-05"`, `"text":"ความดันสูง"`, `"createdAt":"`)
	if strings.Contains(out, `"gender"`) || strings.Contains(out, `"email"`) {
		t.Fatal("ช่องว่างต้องไม่ส่งกลับ", out)
	}
	var made struct{ ID string }
	must(t, json.Unmarshal([]byte(out), &made))
	contains(t, nok.do(409, "POST", "/customers", m{"nickname": "อื่น", "phone": "0823456789"}), "เบอร์นี้")
	contains(t, nok.do(200, "POST", "/customers", m{"nickname": "ไม่มีเบอร์"}), `0002"`, `"notes":[]`)
	nok.do(200, "POST", "/customers", m{"nickname": "ไม่มีเบอร์ 2"})
	for _, bad := range []m{{"nickname": ""}, {"nickname": "x", "phone": "12"}, {"nickname": "x", "email": "x"}, {"nickname": "x", "birthday": "5/3/1988"}, {"nickname": "x", "gender": "z"}} {
		nok.do(400, "POST", "/customers", bad)
	}
	contains(t, nok.do(409, "POST", "/customers", m{"nickname": "x", "nationality": "ดาวอังคาร"}), "ไม่พบสัญชาติ")

	nok.do(204, "POST", "/customers/"+made.ID+"/notes", m{"text": "แพ้น้ำมันงา"})
	nok.do(404, "POST", "/customers/999/notes", m{"text": "x"})
	nok.do(400, "POST", "/customers/"+made.ID+"/notes", m{"text": " "})
	body["nickname"], body["gender"] = "คุณมาลี", "female"
	contains(t, nok.do(200, "PUT", "/customers/"+made.ID, body), `"nickname":"คุณมาลี"`, `0001"`, "แพ้น้ำมันงา", "ความดันสูง")
	res, _ := nok.send("DELETE", "/api/v1/customers/"+made.ID, nil)
	if res.StatusCode != 405 {
		t.Fatal("ลูกค้าลบไม่ได้", res.StatusCode)
	}

	// เปลี่ยนชื่อสัญชาติ ลูกค้าเปลี่ยนตาม; ลบที่มีคนใช้ไม่ได้
	owner.do(200, "PUT", "/nationalities/"+thai, m{"name": "Thai", "active": false})
	contains(t, owner.do(200, "GET", "/customers", nil), `"nationality":"Thai"`)
	contains(t, owner.do(409, "DELETE", "/nationalities/"+thai, nil), "มีลูกค้า")
}

func TestSeedSample(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	must(t, store.SeedSample(ctx, e.app))
	c := e.owner()
	contains(t, c.do(200, "GET", "/services", nil), "นวดไทย", `"duration":120`, "นวดประคบสมุนไพร")
	contains(t, c.do(200, "GET", "/staff", nil), "ฝน", "เมย์")
	contains(t, c.do(200, "GET", "/beds", nil), `"name":"F3"`)
	contains(t, c.do(200, "GET", "/addons", nil), "ยาหม่อง")
	contains(t, c.do(200, "GET", "/channels", nil), "Klook")
	contains(t, c.do(200, "GET", "/pay-channels", nil), "TrueMoney")
	contains(t, c.do(200, "GET", "/occupations", nil), "ข้าราชการ")
	got := e.scalar("SELECT concat_ws(' ', (SELECT count(*) FROM rooms), (SELECT count(*) FROM beds), (SELECT count(*) FROM services), (SELECT count(*) FROM service_variants), (SELECT count(*) FROM staff), (SELECT count(*) FROM channels))")
	if got != "4 9 5 11 8 10" {
		t.Fatal(got)
	}
	// หน้าจอเรียงตาม id จึงต้องได้ลำดับตามชุดตัวอย่าง
	order := e.scalar("SELECT concat_ws(' ', (SELECT string_agg(code, '' ORDER BY id) FROM rooms), (SELECT string_agg(name, '' ORDER BY id) FROM beds), (SELECT string_agg(nickname, ',' ORDER BY id) FROM staff))")
	if want := "ABFC A1A2B1B2C1C2F1F2F3 ฝน,แก้ว,นก,ต่าย,เอ๋,จอย,ปุ้ย,เมย์"; order != want {
		t.Fatal(order)
	}
	if store.SeedSample(ctx, e.app) == nil {
		t.Fatal("มีข้อมูลแล้วต้องไม่ใส่ซ้ำ")
	}
}

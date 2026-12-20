# แผนเฟส 0 — backend (Go)

> 20/12/2026 · **รออนุมัติ ยังไม่เขียนโค้ด** · อ้างอิง `../../ThaiSpine-frontend/docs/architecture.md` (เรียกว่า "arch")
> ขอบเขต: โครงโปรเจกต์, ล็อกอิน + PIN, ตั้งค่า, ข้อมูลหลัก (ห้อง/เตียง, บริการ, หมอ, ช่องทาง)

## 0. ต้องตอบก่อนเขียนโค้ด

| # | คำถาม | ที่เสนอ |
|---|---|---|
| 1 | ล็อกอินใช้ session cookie แทน JWT + refresh token (arch §3.6) ได้ไหม | ได้ — token สุ่มใน cookie httpOnly, เก็บ hash ในตาราง `sessions`, โค้ดน้อยกว่า, เพิกถอนได้ทันที, SSE เฟส 1 ใช้ได้เลย |
| 2 | สลับผู้ใช้ด้วย PIN ทำแบบไหน | แตะชื่อตัวเองแล้วกด PIN (PIN ซ้ำกันได้) — แบบกด PIN อย่างเดียวต้องบังคับไม่ซ้ำ และข้อความ "PIN ถูกใช้แล้ว" จะบอกใบ้ PIN คนอื่น |
| 3 | สมัครสมาชิก / ลืมรหัสผ่าน | ไม่ทำทั้งคู่ — เจ้าของเพิ่มผู้ใช้และรีเซ็ตรหัสให้; เจ้าของคนแรก (หรือเจ้าของลืมรหัส) ใช้คำสั่งในเครื่อง; OTP อีเมลค่อยทำทีหลัง |
| 4 | จบเฟส 0 ต่อหน้าบ้านแค่ไหน | ต่อเฉพาะล็อกอิน + หน้าสิทธิ์เข้าใช้ (ดูข้อ 6) |

คำถามร้าน (คืนเงิน/คืนสิทธิ์แพ็กเกจ, ค่ามือคิดจากราคาก่อนลดและล็อกเมื่อไร, แก้ราคา/ส่วนลด/ทิปรายหมอ) **ไม่บล็อกเฟส 0** — ต้องตอบก่อนเฟส 1–2

## 1. เทคโนโลยี (ที่ต่างจาก arch)

- ใช้ตาม arch: Go 1.25, PostgreSQL 16, `pgx` + `sqlc`, `goose`, `bcrypt`, `log/slog`
- `net/http` มาตรฐานแทน `chi` (รองรับ method + path แล้ว และมี `CrossOriginProtection` กัน CSRF)
- ตรวจข้อมูลด้วยโค้ดตรง ๆ แทน `validator`; ไม่ใช้ `jwt` (ถ้าข้อ 1 ตกลง)
- test กับ Postgres ใน docker compose แทน `testcontainers-go`
- ยังไม่ทำ OpenAPI codegen — ให้ JSON ตรงกับ `types.ts` (camelCase, id เป็น string, เงินเป็นสตางค์)
- โฟลเดอร์ตาม arch §3.2 เฉพาะโมดูลที่ใช้: `cmd/api`, `internal/{platform,identity,store,catalog,resource,staff}`, `db/{migrations,queries}` · ชั้น service มีเฉพาะที่ต้องใช้ transaction

## 2. หน้าจอตอนนี้ กับ arch ไม่ตรงกันตรงไหน

backend **ยึดตามหน้าจอ** (คอลัมน์ที่ arch มีแต่หน้าจอยังไม่ใช้ ค่อยเพิ่มด้วย migration)

| เรื่อง | arch | หน้าจอ → ที่จะทำ |
|---|---|---|
| ผู้ใช้ | `users` + `store_members`, มี `username` | ผู้ใช้แบนมี `userId`, `role` → ตาราง `users` เดียว (ร้านเดียว) ยังมี `store_id`; บังคับชื่อ อีเมล เบอร์ |
| สิทธิ์ | ตารางละเอียด §3.6 | หน้าจอมี 3 ข้อหยาบ → เฟส 0 บังคับตาม 3 ข้อ (ตรงกับ §3.6 ส่วนที่เกี่ยว) |
| ชั้น/ห้อง | `zones` ไม่มีสถานะ, `short_code` | `floors` มี `active`; ห้องมี `code`, `color`, `private` |
| บริการ | ชื่อ `jsonb`, `service_beds`, รูป, คำเตือน, combo/4 มือ, เวลาเตรียม, ราคาเอเจนซี่ | `name`, `short`, `nameEn`, `bedKinds` (ชนิดเตียง ไม่ใช่รายเตียง); ที่เหลือยังไม่มี |
| ค่ามือ | `commission_rules` แยก scope ต่อ variant, บาท/% | ค่าตั้งต้นอยู่บน variant + โหมดเดียวทั้งร้าน (ทุกคน/ประเภท/รายคน) + ตารางค่าเฉพาะ เป็นบาทอย่างเดียว |
| ความถนัดหมอ | `services.all_staff` + `staff_skills` | `Staff.serviceIds` ไม่มี = ทำได้ทุกอย่าง → `staff.all_services` + `staff_skills` |
| เข้างาน/คิว | ตาราง `attendance` | `Staff.working/queuePos` → ย้ายไปเฟส 1 |
| วันในสัปดาห์ | bitmask | `Staff.workDays` 0 = จันทร์ แต่ `Shop.hours` 0 = อาทิตย์ → เก็บตามหน้าจอทั้งคู่ และมี test คุม (เฟส 1 เทียบใน SQL: `workDays` = `isodow-1`, `store_hours` = `dow`) |
| ลบข้อมูล | `status` + `archived_at` | `active` + ลบได้เมื่อไม่มีใครอ้างอิง (FK `RESTRICT`) |
| ช่องทางจอง | `require_ref` รายช่องทาง | สวิตช์เดียวทั้งร้าน `requireAgencyRef`, เอเจนซี่มี `commission`, `payDay`; Walk-in มีได้อันเดียว ดูจาก `kind` (หน้าจอยังอ้าง id `'walkin'` ต้องแก้ตอนต่อ) |
| ช่องทางรับเงิน | `payment_methods` มี agency, `fee_pct` | 4 วิธีตายตัว + ช่องทางย่อย `PayChannel` (บัตร/บัญชี/วอลเล็ต) |
| ตั้งค่า | `payment_time_mode` ฯลฯ, VAT | `paymentTime`, `boardView`, `requireGender`, `requireAgencyRef`, `requireCardType` + ตั้งค่าใบเสร็จแยก; VAT ยังไม่มีในหน้าจอ |

ต่างในเฟส 1–3 (จดไว้ ตัดสินตอนวางแผนเฟสนั้น):

- ออเดอร์: ไม่มี `item_assignments` (หมอ/เตียงอยู่บน item ตรง ๆ จึงยังไม่มี 4 มือ); สินค้า/ขายแพ็กเกจ/ขายวอเชอร์/การตัดสิทธิ์เป็นช่องแยกใน `Order` (`products`, `packageSale`, `voucherSale`, `redemptions`) แทน `order_items.item_type` + `payments.source`; ส่วนลดเป็น object เดียว; ไม่มี `version`, service charge, VAT
- จ่ายเงิน/แคชเชียร์: มีเวลาเดียว (`at`) ไม่แยก `paid_at`/`recorded_at`, ไม่เก็บเงินรับ/ทอน; หมวดเงินสดเป็นข้อความ ไม่มี `category_id`
- ลูกค้า: สัญชาติ/อาชีพเก็บเป็นชื่อ (ควรเป็น id); แพ็กเกจมีแค่ยอดคงเหลือ ไม่มี `wallet_ledger`
- ค่ามือ: รอบเคลียร์เก็บคีย์ `หมอ|วัน` ไม่มีตาราง `wage_days`; โปรโมชั่นไม่มีเงื่อนไขวัน/เวลา/บริการ

## 3. ตารางเฟส 0

| ตาราง | คอลัมน์หลัก |
|---|---|
| `stores` | code, ข้อมูลร้าน (`StoreInfo`), `settings jsonb`, `receipt jsonb`, `commission_mode` |
| `store_hours` | weekday (0 = อาทิตย์), is_open, from_min, to_min (24:00 = 1440) |
| `users` | user_id, email, phone (ทั้งสามไม่ซ้ำ), ชื่อ, role, active, photo, password_hash, pin_hash, ตัวนับ/เวลาล็อกเมื่อกรอกผิด |
| `sessions` | token_hash, user_id, remember, expires_at |
| `audit_log` | ตาม arch §5.14 |
| `floors`, `rooms`, `beds` | ตาม `types.ts` |
| `service_groups`, `services` | ตาม `types.ts` + `sort` |
| `service_variants` | duration_min, price, cost, commission · ไม่ซ้ำ (service, duration) · หน้าจอไม่ส่ง id ของ variant → server จับคู่ด้วย `duration_min`: ตรง = แก้ (id เดิม), ใหม่ = เพิ่ม, หาย = ลบ (เฟส 1 FK `RESTRICT` กันลบที่มีออเดอร์) |
| `staff_types`, `staff`, `staff_skills` | `work_days smallint[]`, `all_services` |
| `commission_rates` | variant_id, staff_type_id **หรือ** staff_id, amount |
| `channels`, `pay_channels` | ตาม `types.ts` |

ทุกตารางธุรกิจมี `store_id`, `created_at/by`, `updated_at/by` · รูป/โลโก้เก็บเป็น data URL ≤ 300 KB ใน DB (`shortcut:` ย้ายไปที่เก็บไฟล์เมื่อมีรูปเยอะ)

**นอกเฟส 0:** บริการเสริม (เฟส 1 ต้องใช้ตอนจอง), เหตุผลยกเลิก (1), สัญชาติ/อาชีพ (2), สินค้า/โปรโมชั่น (3), วอเชอร์ (4), แพ็กเกจ (2)

## 4. Endpoint (`/api/v1`)

อ่าน = ล็อกอินแล้วทุกคน · แก้ตั้งค่า/ข้อมูลหลัก = owner, manager · แก้ผู้ใช้ = owner (รหัส/PIN ตัวเองแก้เองได้)

```
POST /auth/login {identifier,password,remember}   POST /auth/logout
POST /auth/pin {userId,pin}        GET /me        GET /healthz (ไม่ต้องล็อกอิน)

GET|POST /users      PUT|DELETE /users/{id}      PUT /users/{id}/password | /pin
  (POST /users รับ password + pin มาในคำขอเดียว — ฟอร์มบังคับตั้งทั้งคู่; PUT ใช้ตอนรีเซ็ต)
GET|PUT  /shop (ข้อมูลร้าน + เวลาเปิดปิด)   /settings   /receipt
GET|POST /floors /rooms /beds                    PUT|DELETE /…/{id}
GET|POST /service-groups /services (มี variants ในตัว)   PUT|DELETE /…/{id}
PUT      /service-groups/order   /services/order
GET|POST /staff-types /staff                     PUT|DELETE /…/{id}
GET|PUT  /commission  (mode, rates, ค่าตั้งต้นของ variant)
  (JSON ใช้คีย์ `บริการ|นาที|ประเภทหรือหมอ` ตามหน้าจอ; server แปลงเป็น variant_id เอง)
GET|POST /channels /pay-channels                 PUT|DELETE /…/{id}
```

error: `{"error":{"code":"…","message":"ข้อความไทย"}}`

**กติกาความปลอดภัยและธุรกิจ**
- cookie `HttpOnly`, `SameSite=Lax`, `Secure` เปิดผ่าน env · จดจำฉัน = 30 วัน, ไม่จดจำ = หมดเมื่อปิดเบราว์เซอร์ (และไม่เกิน 12 ชม.)
- รหัสผ่าน ≥ 8 ตัว, PIN 4 หลัก, ผิด 5 ครั้งล็อก 5 นาที (นับแยกกัน)
- PIN ใช้ได้เฉพาะเครื่องที่ล็อกอินอยู่แล้ว; สลับแล้ว session เดิมถูกลบ และไม่ต่ออายุเครื่อง
- พักงานหรือเปลี่ยนรหัสผ่าน → session ของคนนั้นถูกลบ
- ย้ายกติกาจาก `lib/user.ts` และ `save*/delete*` ใน `store.tsx` มาตรวจที่ server: ชื่อ/รหัสห้ามซ้ำ, ต้องมีเจ้าของที่ใช้งาน ≥ 1 (ล็อกแถวใน transaction), ลบ/พักตัวเองไม่ได้, กลุ่ม/ชั้น/ห้อง/ประเภทที่ยังมีของข้างในลบไม่ได้, Walk-in แก้/ลบไม่ได้, บัญชีโอน 10–15 หลัก ฯลฯ
- เพิ่มกติกาใหม่: User ID ห้ามเป็นตัวเลขล้วนหรือมี `@` (กันชนกับเบอร์/อีเมลคนอื่นตอนล็อกอิน)
- กติกาที่ต้องดูคิวล่วงหน้า (เช่น ปิดเตียงที่มีจอง) ทำในเฟส 1

## 5. ลำดับงาน

แต่ละขั้นเสร็จเมื่อ test ของขั้นนั้นผ่าน (`go test ./...`)

| # | งาน | ตรวจด้วย |
|---|---|---|
| 0 | เปิด Docker Desktop, เช็กว่า `sqlc` รันบน Windows เครื่องนี้ได้ (ไม่ได้ → ใช้ image `sqlc/sqlc`), `git init` | `docker version` เห็น server |
| 1 | โครง: `go.mod`, `compose.yaml` (postgres:16 ผูก 127.0.0.1), config จาก env, migration ฝังใน binary รันตอนเปิด, รูปแบบ error, `/healthz`, ตัวช่วย test | healthz = 200 |
| 2 | `users` + `sessions` + login/logout/me + ล็อกเมื่อผิด + สิทธิ์ตาม role + `audit_log` + คำสั่ง `create-owner` (สร้างร้าน, Walk-in, เจ้าของ) | HTTP test: ผิด/ถูก/ล็อก/หมดอายุ/สิทธิ์ |
| 3 | จัดการผู้ใช้ + ตั้งรหัส/PIN + สลับด้วย PIN | กติกาเจ้าของคนสุดท้าย, PIN ผิดซ้ำ |
| 4 | ข้อมูลร้าน, ตั้งค่า, ใบเสร็จ | อ่าน-เขียนกลับตรงกัน |
| 5 | ชั้น/ห้อง/เตียง | ซ้ำ/ลบที่มีลูก |
| 6 | กลุ่มบริการ/บริการ/ช่วงเวลา-ราคา + เรียงลำดับ | แก้/เพิ่ม/ลบช่วงเวลา: ช่วงที่ยังอยู่ id เดิม |
| 7 | ประเภทหมอ/หมอ/ความถนัด/ค่ามือ | `all_services`, สลับโหมดค่ามือแล้วค่าไม่หาย |
| 8 | ช่องทางจอง/รับเงิน | กติกา Walk-in, เอเจนซี่, บัญชีโอน |
| 9 | (ถ้าข้อ 4 ตกลง) หน้าบ้าน: proxy `/api` ใน `vite.config.ts`, ล็อกอิน + หน้าสิทธิ์เข้าใช้ใช้ API, เพิ่มกติกา User ID ใหม่ใน `lib/user.ts` | ลองในเบราว์เซอร์, `npm run build` |

## 6. ทำไมยังไม่ต่อข้อมูลหลักกับหน้าบ้าน

ออเดอร์จำลองอ้าง id จำลอง (`thai`, `s1`, `A1`, `walkin`) ถ้าข้อมูลหลักมาจาก API ก่อนออเดอร์ ตารางคิว/ประวัติ/รายงานจะพัง → ต่อพร้อมออเดอร์ในเฟส 1 · ล็อกอินกับผู้ใช้ไม่มีออเดอร์อ้างถึง จึงต่อได้ (ต้องต่อคู่กัน ไม่งั้นผู้ใช้ที่เพิ่มในหน้าจอจะล็อกอินไม่ได้)

## 7. รันและทดสอบในเครื่อง

ที่ตรวจแล้วในเครื่องนี้: Go 1.25.1 ✔ · Docker + Compose 2.39 ✔ (engine ยังไม่เปิด) · PostgreSQL/psql, sqlc, goose, make ✘ · พอร์ต 8080 ถูก Apache (`httpd.exe`) ใช้อยู่ → API ใช้ **8081**

คำสั่งใช้ได้หลังจบขั้นที่ 2 (เปิด Docker Desktop ก่อน):

```powershell
docker compose up -d db
$env:DATABASE_URL = "postgres://thaispine:thaispine@localhost:5432/thaispine?sslmode=disable"
go run ./cmd/api create-owner   # ถามรหัสผ่าน ไม่เก็บลงไฟล์
go run ./cmd/api                # http://localhost:8081
```

ทดสอบ (ใช้ฐานข้อมูลแยก ตัว test สร้างเอง):

```powershell
$env:TEST_DATABASE_URL = "postgres://thaispine:thaispine@localhost:5432/thaispine_test?sslmode=disable"
go test -p 1 ./...
```

รหัส `thaispine` ใน compose ใช้เฉพาะเครื่อง dev · การติดตั้งจริง (เครื่องที่ร้านหรือ VPS, HTTPS, สำรองข้อมูล) ตาม arch §8 ตัดสินใจก่อนใช้งานจริง

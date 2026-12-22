# ThaiSpine — Backend (Go)

เฟส 0: ล็อกอิน/PIN, ผู้ใช้, ตั้งค่าร้านและใบเสร็จ, ชั้น/ห้อง/เตียง, บริการ, หมอ/ค่ามือ, ช่องทางจองและรับเงิน
เฟส 1: บริการเสริม, ลูกค้า, เข้างาน/ลำดับคิว, จองและตารางคิว, กะแคชเชียร์, รับเงินและใบเสร็จ, คืนเงินทั้งออเดอร์ (เจ้าของ/ผู้จัดการ)
ออกแบบไว้ที่ `../docs/architecture.md` และ `docs/phase-0-plan.md`

ต้องมี Go 1.25 ขึ้นไป และ Docker Desktop (เปิดไว้)

## รันบนเครื่อง

```powershell
docker compose up -d --wait db
```

สร้างไฟล์ `.env` ในโฟลเดอร์นี้ (ไม่ถูก commit) — ตัวแปรที่ตั้งใน shell จะชนะค่าในไฟล์:

```
DATABASE_URL="postgres://thaispine:thaispine@127.0.0.1:5432/thaispine?sslmode=disable"
```

ครั้งแรกเท่านั้น — สร้างร้านกับเจ้าของคนแรก (ถาม User ID, ชื่อ, อีเมล, เบอร์, รหัสผ่าน, PIN):

```powershell
go run ./cmd/api create-owner
```

เปิดเซิร์ฟเวอร์ (`http://127.0.0.1:8081`, migration รันเองตอนเปิด):

```powershell
go run ./cmd/api
```

หน้าเว็บ: ใน `../ThaiSpine-frontend` สั่ง `npm run dev` แล้วเปิด `http://localhost:5173` (vite ส่ง `/api` มาที่ 8081)

ลองใช้ด้วยชุดตัวอย่าง (ห้อง บริการ หมอ ช่องทาง ฯลฯ — ใส่ได้เฉพาะร้านที่ยังไม่มีห้องและบริการ): `go run ./cmd/api seed`

ลืมรหัสผ่าน: `go run ./cmd/api reset-password`

| ตัวแปร | ค่าตั้งต้น | |
|---|---|---|
| `DATABASE_URL` | (ต้องตั้ง) | |
| `ADDR` | `127.0.0.1:8081` | |
| `COOKIE_SECURE` | `false` | ตั้ง `true` เมื่อรันหลัง HTTPS |

รหัสฐานข้อมูลใน `compose.yaml` ใช้พัฒนาเท่านั้น

## ทดสอบ

ฐานข้อมูล test ถูกล้างทุกครั้ง ชื่อต้องลงท้าย `_test` (สร้างให้เอง) ถ้าไม่ตั้งตัวแปรนี้ test จะถูกข้าม

```powershell
$env:TEST_DATABASE_URL = "postgres://thaispine:thaispine@127.0.0.1:5432/thaispine_test?sslmode=disable"
```

```powershell
go test -count=1 -p 1 ./...
```

## แก้ฐานข้อมูลหรือ query

แก้ `db/migrations` (เพิ่มไฟล์ใหม่ ไม่แก้ไฟล์ที่ใช้ไปแล้ว) หรือ `db/queries` แล้ว generate `internal/dbgen` ใหม่:

```powershell
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0
```

```powershell
sqlc generate
```

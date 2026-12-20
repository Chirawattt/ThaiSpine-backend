// Command api: เซิร์ฟเวอร์ ThaiSpine
//
//	api                  เปิดเซิร์ฟเวอร์
//	api create-owner     สร้างเจ้าของ (ครั้งแรกจะสร้างร้านให้ด้วย)
//	api reset-password   ตั้งรหัสผ่านใหม่ (กรณีลืม)
//	api seed             ใส่ชุดตัวอย่าง (ห้อง บริการ หมอ ฯลฯ) ลงร้านที่ยังว่าง
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/term"

	"thaispine/internal/dbgen"
	"thaispine/internal/identity"
	"thaispine/internal/platform"
	"thaispine/internal/server"
	"thaispine/internal/store"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(ctx context.Context) error {
	if err := loadEnv(".env"); err != nil {
		return err
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("ต้องตั้ง DATABASE_URL ใน .env หรือใน shell (ดู README.md)")
	}
	pool, err := platform.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	app := platform.New(pool, os.Getenv("COOKIE_SECURE") == "true")

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		addr := env("ADDR", "127.0.0.1:8081")
		srv := &http.Server{Addr: addr, Handler: server.New(app), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
		fmt.Println("listening on http://" + addr)
		return srv.ListenAndServe()
	case "seed":
		if err := store.SeedSample(ctx, app); err != nil {
			return err
		}
		fmt.Println("ใส่ชุดตัวอย่างแล้ว")
		return nil
	case "create-owner":
		return createOwner(ctx, app)
	case "reset-password":
		login := ask("User ID")
		password, err := askSecret("รหัสผ่านใหม่ (8 ตัวขึ้นไป)")
		if err != nil {
			return err
		}
		if err := identity.ResetPassword(ctx, app, login, password); err != nil {
			return err
		}
		fmt.Println("ตั้งรหัสผ่านใหม่แล้ว")
		return nil
	}
	return fmt.Errorf("ไม่รู้จักคำสั่ง %q", cmd)
}

var stdin = bufio.NewReader(os.Stdin)

func ask(label string) string {
	fmt.Print(label + ": ")
	s, _ := stdin.ReadString('\n')
	return strings.TrimSpace(s)
}

// askSecret ไม่แสดงตัวอักษรบนจอ และพิมพ์สองครั้งกันพิมพ์ผิด
func askSecret(label string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return ask(label), nil
	}
	var values [2]string
	for i, l := range []string{label, label + " อีกครั้ง"} {
		fmt.Print(l + ": ")
		b, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		values[i] = string(b)
	}
	if values[0] != values[1] {
		return "", errors.New("กรอกสองครั้งไม่ตรงกัน")
	}
	return values[0], nil
}

func createOwner(ctx context.Context, app *platform.App) error {
	u := dbgen.ListUsersRow{
		UserID:    ask("User ID (ห้ามเป็นตัวเลขล้วน)"),
		FirstName: ask("ชื่อจริง"),
		LastName:  ask("นามสกุล"),
		Email:     ask("อีเมล"),
		Phone:     ask("เบอร์โทร"),
	}
	password, err := askSecret("รหัสผ่าน (8 ตัวขึ้นไป)")
	if err != nil {
		return err
	}
	pin, err := askSecret("PIN 4 หลัก")
	if err != nil {
		return err
	}
	err = app.Tx(ctx, func(q *dbgen.Queries) error {
		id, err := q.FirstStore(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			id, err = store.CreateDefault(ctx, q)
		}
		if err != nil {
			return err
		}
		return identity.CreateOwner(ctx, q, id, u, password, pin)
	})
	if err == nil {
		fmt.Println("สร้างเจ้าของแล้ว")
	}
	return err
}

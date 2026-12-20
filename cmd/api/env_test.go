package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	body := "\ufeff# comment\r\nT_URL=\"postgres://u:p@h/db?sslmode=disable\"\r\n\r\nT_PLAIN = x=y \r\nT_SET=file\r\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("T_SET", "shell")
	for _, k := range []string{"T_URL", "T_PLAIN"} {
		t.Setenv(k, "") // ให้ test คืนค่าเดิมให้
		os.Unsetenv(k)
	}
	if err := loadEnv(path); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"T_URL": "postgres://u:p@h/db?sslmode=disable", "T_PLAIN": "x=y", "T_SET": "shell"} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q want %q", k, got, want)
		}
	}
	if err := loadEnv(path + ".missing"); err != nil {
		t.Error("ไม่มีไฟล์ต้องไม่ error:", err)
	}
}

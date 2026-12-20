package main

import (
	"errors"
	"io/fs"
	"os"
	"strings"
)

// loadEnv อ่านไฟล์ KEY=VALUE; ตัวแปรที่ตั้งใน shell อยู่แล้วชนะ ไม่มีไฟล์ก็ไม่เป็นไร
func loadEnv(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Notepad บน Windows อาจใส่ BOM ไว้หัวไฟล์
	for line := range strings.SplitSeq(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if _, set := os.LookupEnv(key); !set {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

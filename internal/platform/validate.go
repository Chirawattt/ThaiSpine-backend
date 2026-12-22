package platform

import (
	"regexp"
	"strings"
)

var (
	EmailRe  = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	nonDigit = regexp.MustCompile(`\D`)
)

func Digits(s string) string { return nonDigit.ReplaceAllString(s, "") }

// Required ตัดช่องว่างหัวท้าย แล้วต้องไม่ว่าง
func Required(s *string, msg string) error {
	*s = strings.TrimSpace(*s)
	if *s == "" {
		return Invalid(msg)
	}
	return nil
}

// Image: ว่าง, data URL ของรูป (≤ 300 KB) หรือ path ของไฟล์ในหน้าบ้าน
// shortcut: เก็บรูปใน DB, ย้ายไปที่เก็บไฟล์เมื่อมีรูปเยอะ
func Image(s string) error {
	ok := s == "" || strings.HasPrefix(s, "data:image/") || (strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"))
	if !ok {
		return Invalid("ไฟล์รูปไม่ถูกต้อง")
	}
	if len(s) > 300*1024*4/3+100 {
		return Invalid("รูปต้องมีขนาดไม่เกิน 300 KB")
	}
	return nil
}

// Phone9to10 ว่างได้ ถ้ากรอกต้องมีตัวเลข 9–10 หลัก
func Phone9to10(s string) error {
	if n := len(Digits(s)); strings.TrimSpace(s) != "" && (n < 9 || n > 10) {
		return Invalid("เบอร์โทรต้องเป็นตัวเลข 9–10 หลัก")
	}
	return nil
}

// Money: จำนวนเงิน (สตางค์) ต้องไม่ติดลบและไม่เกินพันล้านบาท
func Money(satang int64) error {
	if satang < 0 || satang > 100_000_000_000 {
		return Invalid("จำนวนเงินไม่ถูกต้อง")
	}
	return nil
}

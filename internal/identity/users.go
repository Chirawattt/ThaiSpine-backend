package identity

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// User = รูปร่างเดียวกับ types.ts (ค่ารหัสไม่ออกจาก server)
type User struct {
	dbgen.ListUsersRow
	PasswordSet bool `json:"passwordSet"`
	PinSet      bool `json:"pinSet"`
}

// ทุกคนต้องมีรหัสผ่านและ PIN ตั้งแต่สร้าง
func toUser(r dbgen.ListUsersRow) User { return User{r, true, true} }

var (
	allDigits = regexp.MustCompile(`^[\d-]+$`)
	space     = regexp.MustCompile(`\s`)
	phoneRe   = regexp.MustCompile(`^0\d{8,9}$`)
	pinRe     = regexp.MustCompile(`^\d{4}$`)
	phoneSep  = strings.NewReplacer(" ", "", "-", "")
)

var saveErrs = platform.Constraints{
	"users_user_id_key": "User ID นี้มีคนใช้แล้ว",
	"users_email_key":   "อีเมลนี้มีคนใช้แล้ว",
	"users_phone_key":   "เบอร์นี้มีคนใช้แล้ว",
}

func cleanUser(u *dbgen.ListUsersRow) error {
	u.UserID = strings.TrimSpace(u.UserID)
	u.Email = strings.TrimSpace(u.Email)
	u.Phone = phoneSep.Replace(u.Phone)
	switch {
	case u.UserID == "":
		return platform.Invalid("กรอก User ID")
	case space.MatchString(u.UserID):
		return platform.Invalid("User ID ห้ามมีช่องว่าง")
	// กันชนกับเบอร์/อีเมลของคนอื่นตอนล็อกอิน
	case allDigits.MatchString(u.UserID) || strings.Contains(u.UserID, "@"):
		return platform.Invalid("User ID ห้ามเป็นตัวเลขล้วนหรือมี @")
	case !platform.EmailRe.MatchString(u.Email):
		return platform.Invalid("รูปแบบอีเมลไม่ถูกต้อง")
	case !phoneRe.MatchString(u.Phone):
		return platform.Invalid("เบอร์โทรต้องเป็นตัวเลข 9–10 หลัก ขึ้นต้นด้วย 0")
	case u.Role != "owner" && u.Role != "manager" && u.Role != "staff":
		return platform.Invalid("เลือกประเภทสิทธิ์")
	}
	if err := platform.Required(&u.FirstName, "กรอกชื่อจริง"); err != nil {
		return err
	}
	if err := platform.Required(&u.LastName, "กรอกนามสกุล"); err != nil {
		return err
	}
	return platform.Image(u.Photo)
}

func hashPassword(p string) (string, error) {
	// bcrypt รับได้ 72 ไบต์ (ภาษาไทยตัวละ 3 ไบต์)
	if utf8.RuneCountInString(p) < 8 || len(p) > 72 {
		return "", platform.Invalid("รหัสผ่านต้องยาว 8–72 ตัว (ภาษาไทยไม่เกิน 24 ตัว)")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func hashPIN(p string) (string, error) {
	if !pinRe.MatchString(p) {
		return "", platform.Invalid("PIN ต้องเป็นตัวเลข 4 หลัก")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func createUser(ctx context.Context, q *dbgen.Queries, store, actor ids.ID, u dbgen.ListUsersRow, password, pin string) (ids.ID, error) {
	if err := cleanUser(&u); err != nil {
		return 0, err
	}
	pw, err := hashPassword(password)
	if err != nil {
		return 0, err
	}
	ph, err := hashPIN(pin)
	if err != nil {
		return 0, err
	}
	return q.CreateUser(ctx, dbgen.CreateUserParams{
		StoreID: store, UserID: u.UserID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Phone: u.Phone,
		Role: u.Role, Active: u.Active, Photo: u.Photo, PasswordHash: pw, PinHash: ph, Actor: actor,
	})
}

func (h service) list(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	rows, err := h.Q.ListUsers(r.Context(), s.StoreID)
	users := make([]User, len(rows))
	for i, row := range rows {
		users[i] = toUser(row)
	}
	return users, err
}

func (h service) create(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	var req struct {
		dbgen.ListUsersRow
		Password string `json:"password"`
		PIN      string `json:"pin"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	var user User
	ctx := r.Context()
	err := h.Write(ctx, s, "user", "create", func(q *dbgen.Queries) (ids.ID, any, error) {
		id, err := createUser(ctx, q, s.StoreID, s.UserID, req.ListUsersRow, req.Password, req.PIN)
		if err != nil {
			return 0, nil, err
		}
		user, err = getUser(ctx, q, id, s.StoreID)
		return id, user, err
	})
	if err != nil {
		return nil, saveErrs.Translate(err)
	}
	return user, nil
}

// keepOwner ล็อกเจ้าของทุกคนก่อนทำ fn แล้วต้องยังเหลือเจ้าของที่ใช้งานอย่างน้อย 1 คน
func keepOwner(ctx context.Context, q *dbgen.Queries, store ids.ID, fn func() error) error {
	if _, err := q.LockOwners(ctx, store); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	n, err := q.CountOwners(ctx, store)
	if err == nil && n == 0 {
		return platform.Conflict("ต้องมีเจ้าของที่ใช้งานอยู่อย่างน้อย 1 คน")
	}
	return err
}

func (h service) update(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	id, err := platform.PathID(r)
	if err != nil {
		return nil, err
	}
	var u dbgen.ListUsersRow
	if err := platform.Decode(r, &u); err != nil {
		return nil, err
	}
	if err := cleanUser(&u); err != nil {
		return nil, err
	}
	u.ID = id
	if id == s.UserID && !u.Active {
		return nil, platform.Conflict("ลบหรือพักงานตัวเองไม่ได้")
	}
	ctx := r.Context()
	err = h.Write(ctx, s, "user", "update", func(q *dbgen.Queries) (ids.ID, any, error) {
		return id, u, keepOwner(ctx, q, s.StoreID, func() error {
			err := platform.Affected(q.UpdateUser(ctx, dbgen.UpdateUserParams{
				ID: id, StoreID: s.StoreID, UserID: u.UserID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email,
				Phone: u.Phone, Role: u.Role, Active: u.Active, Photo: u.Photo, Actor: s.UserID,
			}))
			if err != nil || u.Active {
				return err
			}
			return q.DeleteUserSessions(ctx, dbgen.DeleteUserSessionsParams{UserID: id, KeepHash: []byte{}})
		})
	})
	if err != nil {
		return nil, saveErrs.Translate(err)
	}
	return toUser(u), nil
}

func (h service) remove(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	id, err := platform.PathID(r)
	if err != nil {
		return nil, err
	}
	if id == s.UserID {
		return nil, platform.Conflict("ลบหรือพักงานตัวเองไม่ได้")
	}
	ctx := r.Context()
	return nil, h.Write(ctx, s, "user", "delete", func(q *dbgen.Queries) (ids.ID, any, error) {
		return id, nil, keepOwner(ctx, q, s.StoreID, func() error {
			return platform.Affected(q.DeleteUser(ctx, dbgen.DeleteUserParams{ID: id, StoreID: s.StoreID}))
		})
	})
}

func (h service) secretTarget(r *http.Request, s platform.Session) (ids.ID, error) {
	id, err := platform.PathID(r)
	if err == nil && id != s.UserID && s.Role != "owner" {
		err = platform.ErrForbidden
	}
	return id, err
}

func (h service) setPassword(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	id, err := h.secretTarget(r, s)
	if err != nil {
		return nil, err
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, h.Write(ctx, s, "user", "set_password", func(q *dbgen.Queries) (ids.ID, any, error) {
		err := platform.Affected(q.SetPassword(ctx, dbgen.SetPasswordParams{ID: id, StoreID: s.StoreID, PasswordHash: hash, Actor: s.UserID}))
		if err != nil {
			return 0, nil, err
		}
		// เครื่องอื่นของคนนี้หลุดทั้งหมด (เครื่องที่กำลังใช้อยู่ไม่หลุด)
		return id, nil, q.DeleteUserSessions(ctx, dbgen.DeleteUserSessionsParams{UserID: id, KeepHash: s.TokenHash})
	})
}

func (h service) setPIN(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	id, err := h.secretTarget(r, s)
	if err != nil {
		return nil, err
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	hash, err := hashPIN(req.PIN)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, h.Write(ctx, s, "user", "set_pin", func(q *dbgen.Queries) (ids.ID, any, error) {
		return id, nil, platform.Affected(q.SetPIN(ctx, dbgen.SetPINParams{ID: id, StoreID: s.StoreID, PinHash: hash, Actor: s.UserID}))
	})
}

// CreateOwner ใช้จากคำสั่ง create-owner (เจ้าของคนแรก)
func CreateOwner(ctx context.Context, q *dbgen.Queries, store ids.ID, u dbgen.ListUsersRow, password, pin string) error {
	u.Role, u.Active = "owner", true
	_, err := createUser(ctx, q, store, 0, u, password, pin)
	return saveErrs.Translate(err)
}

// ResetPassword ใช้จากคำสั่ง reset-password (เจ้าของลืมรหัส)
func ResetPassword(ctx context.Context, a *platform.App, login, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return a.Tx(ctx, func(q *dbgen.Queries) error {
		u, err := q.FindUserByLogin(ctx, login)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.SetPassword(ctx, dbgen.SetPasswordParams{ID: u.ID, StoreID: u.StoreID, PasswordHash: hash}); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, dbgen.DeleteUserSessionsParams{UserID: u.ID, KeepHash: []byte{}}); err != nil {
			return err
		}
		return platform.Audit(ctx, q, platform.Session{StoreID: u.StoreID}, "user", u.ID, "reset_password", nil)
	})
}

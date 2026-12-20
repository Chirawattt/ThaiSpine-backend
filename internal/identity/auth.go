// Package identity: ล็อกอิน, PIN, ผู้ใช้
package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

const (
	sessionTTL  = 12 * time.Hour
	rememberTTL = 30 * 24 * time.Hour
)

var (
	errBadLogin = &platform.Error{Status: http.StatusUnauthorized, Code: "BAD_CREDENTIALS", Message: "ไม่พบผู้ใช้ หรือรหัสผ่านไม่ถูกต้อง"}
	errBadPIN   = &platform.Error{Status: http.StatusUnauthorized, Code: "BAD_PIN", Message: "PIN ไม่ถูกต้อง"}
	errLocked   = &platform.Error{Status: http.StatusTooManyRequests, Code: "LOCKED", Message: "กรอกผิดหลายครั้ง ลองใหม่ในอีก 5 นาที"}
	phoneLike   = regexp.MustCompile(`^[\d\s-]+$`)
	// ใช้เทียบตอนไม่พบผู้ใช้ ให้ใช้เวลาเท่ากับตอนพบ
	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("no such user"), bcrypt.DefaultCost)
)

type service struct{ *platform.App }

func Routes(a *platform.App, mux *http.ServeMux) {
	h := service{a}
	a.Handle(mux, "POST /api/v1/auth/login", platform.Public, h.login)
	a.Handle(mux, "POST /api/v1/auth/logout", platform.Public, h.logout)
	a.Handle(mux, "POST /api/v1/auth/pin", platform.LoggedIn, h.switchByPIN)
	a.Handle(mux, "GET /api/v1/me", platform.LoggedIn, h.me)
	a.Handle(mux, "GET /api/v1/users", platform.LoggedIn, h.list)
	a.Handle(mux, "POST /api/v1/users", platform.Owner, h.create)
	a.Handle(mux, "PUT /api/v1/users/{id}", platform.Owner, h.update)
	a.Handle(mux, "DELETE /api/v1/users/{id}", platform.Owner, h.remove)
	// ของตัวเองแก้ได้ ของคนอื่นต้องเป็นเจ้าของ (ตรวจใน handler)
	a.Handle(mux, "PUT /api/v1/users/{id}/password", platform.LoggedIn, h.setPassword)
	a.Handle(mux, "PUT /api/v1/users/{id}/pin", platform.LoggedIn, h.setPIN)
}

// attempt ต้องเรียกใน transaction ที่ล็อกแถวผู้ใช้ไว้ (FOR UPDATE) ไม่งั้นยิงพร้อมกันจะข้ามตัวนับได้
// verdict คือคำตอบให้ผู้ใช้ ส่วน err คือ DB พัง — verdict ไม่ rollback ตัวนับ
func attempt(locked bool, hash, secret string, bad error, fail, clear func() error) (verdict, err error) {
	if locked {
		return errLocked, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(secret)) != nil {
		return bad, fail()
	}
	return nil, clear()
}

func newToken() string {
	b := make([]byte, 32)
	rand.Read(b) // ไม่คืน error ตั้งแต่ Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

func (h service) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: platform.CookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (h service) login(w http.ResponseWriter, r *http.Request, _ platform.Session) (any, error) {
	var req struct {
		Identifier string `json:"identifier"`
		Password   string `json:"password"`
		Remember   bool   `json:"remember"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	ident := strings.TrimSpace(req.Identifier)
	if ident == "" {
		return nil, errBadLogin
	}
	phone := ""
	if phoneLike.MatchString(ident) {
		phone = platform.Digits(ident)
	}
	ttl := sessionTTL
	if req.Remember {
		ttl = rememberTTL
	}
	token := newToken()
	var user User
	var verdict error
	ctx := r.Context()
	err := h.Tx(ctx, func(q *dbgen.Queries) error {
		row, err := q.GetLoginUser(ctx, dbgen.GetLoginUserParams{Identifier: ident, Phone: phone})
		if errors.Is(err, pgx.ErrNoRows) {
			bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password))
			verdict = errBadLogin
			return nil
		}
		if err != nil {
			return err
		}
		verdict, err = attempt(row.Locked, row.PasswordHash, req.Password, errBadLogin,
			func() error { return q.FailPassword(ctx, row.ID) },
			func() error { return q.ClearPasswordFails(ctx, row.ID) })
		if verdict != nil || err != nil {
			return err
		}
		if err := q.DeleteExpiredSessions(ctx); err != nil {
			return err
		}
		if err := q.CreateSession(ctx, dbgen.CreateSessionParams{TokenHash: platform.HashToken(token), UserID: row.ID, Remember: req.Remember, TtlSeconds: int32(ttl.Seconds())}); err != nil {
			return err
		}
		if user, err = getUser(ctx, q, row.ID, row.StoreID); err != nil {
			return err
		}
		return platform.Audit(ctx, q, platform.Session{UserID: row.ID, StoreID: row.StoreID}, "session", row.ID, "login", nil)
	})
	if err != nil {
		return nil, err
	}
	if verdict != nil {
		return nil, verdict
	}
	maxAge := 0 // ไม่จดจำ = cookie หมดเมื่อปิดเบราว์เซอร์
	if req.Remember {
		maxAge = int(ttl.Seconds())
	}
	h.setCookie(w, token, maxAge)
	return user, nil
}

func (h service) logout(w http.ResponseWriter, r *http.Request, _ platform.Session) (any, error) {
	if c, err := r.Cookie(platform.CookieName); err == nil {
		if err := h.Q.DeleteSession(r.Context(), platform.HashToken(c.Value)); err != nil {
			return nil, err
		}
	}
	h.setCookie(w, "", -1)
	return nil, nil
}

// switchByPIN สลับผู้ใช้บนเครื่องที่ล็อกอินอยู่แล้ว โดยไม่ต่ออายุเครื่อง
func (h service) switchByPIN(w http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	var req struct {
		UserID string `json:"userId"`
		PIN    string `json:"pin"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	token := newToken()
	var user User
	var verdict error
	var next dbgen.SwitchSessionRow
	ctx := r.Context()
	err := h.Tx(ctx, func(q *dbgen.Queries) error {
		row, err := q.GetPINUser(ctx, dbgen.GetPINUserParams{StoreID: s.StoreID, Login: strings.TrimSpace(req.UserID)})
		if errors.Is(err, pgx.ErrNoRows) {
			verdict = errBadPIN
			return nil
		}
		if err != nil {
			return err
		}
		verdict, err = attempt(row.Locked, row.PinHash, req.PIN, errBadPIN,
			func() error { return q.FailPIN(ctx, row.ID) },
			func() error { return q.ClearPINFails(ctx, row.ID) })
		if verdict != nil || err != nil {
			return err
		}
		next, err = q.SwitchSession(ctx, dbgen.SwitchSessionParams{TokenHash: platform.HashToken(token), UserID: row.ID, OldHash: s.TokenHash})
		if err != nil {
			return err
		}
		if err := q.DeleteSession(ctx, s.TokenHash); err != nil {
			return err
		}
		if user, err = getUser(ctx, q, row.ID, s.StoreID); err != nil {
			return err
		}
		return platform.Audit(ctx, q, s, "session", row.ID, "pin_switch", nil)
	})
	if err != nil {
		return nil, err
	}
	if verdict != nil {
		return nil, verdict
	}
	maxAge := 0
	if next.Remember {
		maxAge = max(int(next.TtlSeconds), 1)
	}
	h.setCookie(w, token, maxAge)
	return user, nil
}

func (h service) me(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
	return getUser(r.Context(), h.Q, s.UserID, s.StoreID)
}

func getUser(ctx context.Context, q *dbgen.Queries, id, store ids.ID) (User, error) {
	row, err := q.GetUser(ctx, dbgen.GetUserParams{ID: id, StoreID: store})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, platform.ErrNotFound
	}
	return toUser(dbgen.ListUsersRow(row)), err
}

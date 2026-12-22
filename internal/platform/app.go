// Package platform: ของกลาง — session, สิทธิ์, error, audit
package platform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform/ids"
)

type App struct {
	Pool         *pgxpool.Pool
	Q            *dbgen.Queries
	CookieSecure bool
}

const CookieName = "thaispine_session"

func New(pool *pgxpool.Pool, cookieSecure bool) *App {
	return &App{Pool: pool, Q: dbgen.New(pool), CookieSecure: cookieSecure}
}

type Session struct {
	UserID, StoreID ids.ID
	Role            string
	TokenHash       []byte
}

type Access int

const (
	Public   Access = iota
	LoggedIn        // ทุกสิทธิ์
	Manage          // เจ้าของ, ผู้จัดการ
	Owner
)

func (a Access) allows(role string) bool {
	switch a {
	case Manage:
		return role == "owner" || role == "manager"
	case Owner:
		return role == "owner"
	}
	return true
}

type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func Invalid(msg string) error { return &Error{http.StatusBadRequest, "VALIDATION", msg} }

func Conflict(msg string) error { return &Error{http.StatusConflict, "CONFLICT", msg} }

var (
	ErrUnauthorized = &Error{http.StatusUnauthorized, "UNAUTHORIZED", "กรุณาเข้าสู่ระบบ"}
	ErrForbidden    = &Error{http.StatusForbidden, "FORBIDDEN", "ไม่มีสิทธิ์ทำรายการนี้"}
	ErrNotFound     = &Error{http.StatusNotFound, "NOT_FOUND", "ไม่พบข้อมูล"}
	ErrNoShift      = &Error{http.StatusConflict, "NO_OPEN_SHIFT", "ยังไม่ได้เปิดกะ เปิดกะก่อนทำรายการเงิน"}
)

// Constraints: ชื่อ constraint ใน DB → ข้อความที่บอกผู้ใช้
type Constraints map[string]string

func (c Constraints) Translate(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if msg, ok := c[pg.ConstraintName]; ok {
			return Conflict(msg)
		}
	}
	return err
}

// Affected แปลง "ไม่มีแถวถูกแก้" เป็น 404
func Affected(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// HandlerFunc คืน body (nil = 204)
type HandlerFunc func(w http.ResponseWriter, r *http.Request, s Session) (any, error)

func (a *App) Handle(mux *http.ServeMux, pattern string, access Access, fn HandlerFunc) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var s Session
		var body any
		var err error
		if access != Public {
			s, err = a.session(r)
			if err == nil && !access.allows(s.Role) {
				err = ErrForbidden
			}
		}
		if err == nil {
			body, err = fn(w, r, s)
		}
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
				e = &Error{http.StatusInternalServerError, "INTERNAL", "เกิดข้อผิดพลาดในระบบ"}
			}
			writeJSON(w, e.Status, map[string]*Error{"error": e})
			return
		}
		if body == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func (a *App) session(r *http.Request) (Session, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return Session{}, ErrUnauthorized
	}
	hash := HashToken(c.Value)
	row, err := a.Q.GetSession(r.Context(), hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrUnauthorized
	}
	if err != nil {
		return Session{}, err
	}
	return Session{UserID: row.ID, StoreID: row.StoreID, Role: row.Role, TokenHash: hash}, nil
}

func Decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v); err != nil {
		return Invalid("ข้อมูลที่ส่งมาไม่ถูกต้อง")
	}
	return nil
}

func PathID(r *http.Request) (ids.ID, error) {
	id, err := ids.Parse(r.PathValue("id"))
	if err != nil {
		return 0, ErrNotFound
	}
	return id, nil
}

// รูป/โลโก้ไม่ต้องลง audit
var dataURL = regexp.MustCompile(`"data:[^"]*"`)

func Audit(ctx context.Context, q *dbgen.Queries, s Session, entity string, id ids.ID, action string, diff any) error {
	var raw []byte
	if diff != nil {
		b, err := json.Marshal(diff)
		if err != nil {
			return err
		}
		raw = dataURL.ReplaceAll(b, []byte(`"[image]"`))
	}
	return q.InsertAudit(ctx, dbgen.InsertAuditParams{StoreID: s.StoreID, Entity: entity, EntityID: id, Action: action, ActorUserID: s.UserID, Diff: raw})
}

// Tx รัน fn ใน transaction เดียว
func (a *App) Tx(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	return pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error { return fn(a.Q.WithTx(tx)) })
}

// Write = Tx + บันทึก audit_log ใน transaction เดียวกัน
func (a *App) Write(ctx context.Context, s Session, entity, action string, fn func(q *dbgen.Queries) (ids.ID, any, error)) error {
	return a.Tx(ctx, func(q *dbgen.Queries) error {
		id, diff, err := fn(q)
		if err != nil {
			return err
		}
		return Audit(ctx, q, s, entity, id, action, diff)
	})
}

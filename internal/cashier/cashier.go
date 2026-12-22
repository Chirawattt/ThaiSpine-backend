// Package cashier: กะแคชเชียร์และเงินในลิ้นชัก (ยอด = เงินนับตอนเปิดกะ + ผลรวมรายการ ไม่เก็บยอดสะสม)
package cashier

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// Shift ตาม types.ts — เวลาเป็นนาทีจากเที่ยงคืน
type Shift struct {
	No            string  `json:"no"`
	Date          string  `json:"date"`
	OpenedAt      int32   `json:"openedAt"`
	Counted       int64   `json:"counted"`
	OpenNote      string  `json:"openNote,omitempty"`
	Entries       []Entry `json:"entries"`
	ClosedAt      *int32  `json:"closedAt,omitempty"`
	CloseExpected *int64  `json:"closeExpected,omitempty"`
	CloseCounted  *int64  `json:"closeCounted,omitempty"`
	CloseNote     string  `json:"closeNote,omitempty"`
}

type Entry struct {
	ID       ids.ID `json:"id"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
	Note     string `json:"note"`
	At       int32  `json:"at"`
}

// Lock ล็อกกะที่เปิดอยู่จนจบ transaction: ปิดกะกับรับเงินจึงไม่สวนกัน
func Lock(ctx context.Context, q *dbgen.Queries, store ids.ID) (dbgen.LockOpenShiftRow, error) {
	row, err := q.LockOpenShift(ctx, store)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, platform.ErrNoShift
	}
	return row, err
}

// Drawer = เงินในลิ้นชักของกะที่ล็อกไว้แล้ว
func Drawer(ctx context.Context, q *dbgen.Queries, store ids.ID, shift dbgen.LockOpenShiftRow) (int64, error) {
	sum, err := q.SumCash(ctx, dbgen.SumCashParams{ShiftID: shift.ID, StoreID: store})
	return shift.OpenCounted + sum, err
}

func list(ctx context.Context, q *dbgen.Queries, store ids.ID, closed bool) ([]Shift, error) {
	rows, err := q.ListShifts(ctx, dbgen.ListShiftsParams{StoreID: store, Closed: closed})
	if err != nil {
		return nil, err
	}
	entries, err := q.ListCashEntries(ctx, dbgen.ListCashEntriesParams{StoreID: store, Closed: closed})
	if err != nil {
		return nil, err
	}
	byShift := map[ids.ID][]Entry{}
	for _, e := range entries {
		byShift[e.ShiftID] = append(byShift[e.ShiftID], Entry{e.ID, e.Kind, e.Category, e.Amount, e.Note, e.At})
	}
	out := make([]Shift, len(rows))
	for i, r := range rows {
		out[i] = Shift{No: r.ShiftNo, Date: r.Date, OpenedAt: r.Opened, Counted: r.OpenCounted, OpenNote: r.OpenNote, Entries: append([]Entry{}, byShift[r.ID]...)}
		if r.Closed {
			out[i].ClosedAt, out[i].CloseExpected, out[i].CloseCounted, out[i].CloseNote = &r.ClosedMin, &r.CloseExpected, &r.CloseCounted, r.CloseNote
		}
	}
	return out, nil
}

func open(ctx context.Context, q *dbgen.Queries, s platform.Session, counted int64, note string) error {
	today := platform.Today()
	n, err := q.NextCounter(ctx, dbgen.NextCounterParams{StoreID: s.StoreID, Key: "shift:" + today})
	if err != nil {
		return err
	}
	date, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return err
	}
	err = q.CreateShift(ctx, dbgen.CreateShiftParams{StoreID: s.StoreID, ShiftNo: fmt.Sprintf("%s-%d", date.Format("20060102"), n),
		Date: today, OpenCounted: counted, OpenNote: note, Actor: int64(s.UserID)})
	return platform.Constraints{"cashier_shifts_open_key": "มีกะเปิดอยู่แล้ว"}.Translate(err)
}

type closing struct {
	// กะและยอดที่หน้าจอแสดงตอนยืนยัน — ไม่ตรงกับในฐาน = ให้ดูใหม่ก่อน
	No       string `json:"no"`
	Expected int64  `json:"expected"`
	Counted  int64  `json:"counted"`
	Note     string `json:"note"`
}

func closeShift(ctx context.Context, q *dbgen.Queries, s platform.Session, in closing) (ids.ID, error) {
	shift, err := Lock(ctx, q, s.StoreID)
	if err != nil {
		return 0, err
	}
	if shift.ShiftNo != in.No {
		return 0, platform.Conflict("กะ " + in.No + " ปิดไปแล้ว")
	}
	expected, err := Drawer(ctx, q, s.StoreID, shift)
	if err != nil {
		return 0, err
	}
	if expected != in.Expected {
		return 0, platform.Conflict("ยอดในลิ้นชักเปลี่ยนไปแล้ว ตรวจยอดแล้วปิดกะอีกครั้ง")
	}
	return shift.ID, q.CloseShift(ctx, dbgen.CloseShiftParams{ID: shift.ID, StoreID: s.StoreID, Actor: int64(s.UserID),
		CloseExpected: expected, CloseCounted: in.Counted, CloseNote: in.Note})
}

type movement struct {
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
	Note     string `json:"note"`
}

func addEntry(ctx context.Context, q *dbgen.Queries, s platform.Session, in movement) (ids.ID, error) {
	shift, err := Lock(ctx, q, s.StoreID)
	if err != nil {
		return 0, err
	}
	amount := in.Amount
	if in.Kind == "out" {
		have, err := Drawer(ctx, q, s.StoreID, shift)
		if err != nil {
			return 0, err
		}
		if amount > have {
			return 0, platform.Conflict("เงินในลิ้นชักไม่พอ")
		}
		amount = -amount
	}
	return shift.ID, q.AddCashEntry(ctx, dbgen.AddCashEntryParams{StoreID: s.StoreID, ShiftID: shift.ID, Kind: in.Kind,
		Category: in.Category, Amount: amount, Note: in.Note, Actor: s.UserID})
}

func Routes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/cashier", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		current, err := list(r.Context(), a.Q, s.StoreID, false)
		if err != nil {
			return nil, err
		}
		var out struct {
			Shift     *Shift `json:"shift"`
			LastClose int64  `json:"lastClose"`
		}
		if len(current) > 0 {
			out.Shift = &current[0]
		}
		out.LastClose, err = a.Q.LastClose(r.Context(), s.StoreID)
		return out, err
	})

	a.Handle(mux, "GET /api/v1/cashier/shifts", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		// shortcut: ส่งประวัติกะทั้งหมด แบ่งหน้าเมื่อทำเฟส 2
		return list(r.Context(), a.Q, s.StoreID, true)
	})

	a.Handle(mux, "POST /api/v1/cashier/open", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in struct {
			Counted int64  `json:"counted"`
			Note    string `json:"note"`
		}
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if err := platform.Money(in.Counted); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "shift", "open", func(q *dbgen.Queries) (ids.ID, any, error) {
			return s.StoreID, in, open(r.Context(), q, s, in.Counted, strings.TrimSpace(in.Note))
		})
	})

	a.Handle(mux, "POST /api/v1/cashier/close", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in closing
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if err := platform.Money(in.Counted); err != nil {
			return nil, err
		}
		in.Note = strings.TrimSpace(in.Note)
		return nil, a.Write(r.Context(), s, "shift", "close", func(q *dbgen.Queries) (ids.ID, any, error) {
			id, err := closeShift(r.Context(), q, s, in)
			return id, in, err
		})
	})

	a.Handle(mux, "POST /api/v1/cashier/entries", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in movement
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if in.Kind != "in" && in.Kind != "out" {
			return nil, platform.Invalid("เลือกประเภทรายการเงิน")
		}
		if err := platform.Required(&in.Category, "ระบุชื่อหมวดหมู่"); err != nil {
			return nil, err
		}
		if in.Amount <= 0 || platform.Money(in.Amount) != nil {
			return nil, platform.Invalid("กรอกจำนวนเงินที่มากกว่า 0")
		}
		in.Note = strings.TrimSpace(in.Note)
		return nil, a.Write(r.Context(), s, "cash_entry", "create", func(q *dbgen.Queries) (ids.ID, any, error) {
			id, err := addEntry(r.Context(), q, s, in)
			return id, in, err
		})
	})
}

package booking

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// Wages ตาม types.ts — ค่ามือคิดที่นี่ที่เดียว หน้าค่ามือ ใบพิมพ์ และรายงานอ่านตัวเลขเดียวกัน
type Wages struct {
	Days   []WageDay   `json:"days"`
	Clears []WageClear `json:"clears"`
	Open   []OpenJob   `json:"open"`
}

type WageDay struct {
	StaffID   ids.ID `json:"staffId"`
	Date      string `json:"date"`
	Attended  bool   `json:"attended"`
	Guarantee int64  `json:"guarantee"`
	// ค่าบริการ + บริการเสริม
	Commission int64 `json:"commission"`
	Topup      int64 `json:"topup"`
	RequestFee int64 `json:"requestFee"`
	Payable    int64 `json:"payable"`
	// ที่เคลียร์ไปแล้ว; ค้างจ่าย = Payable - Paid (ติดลบได้)
	Paid  int64      `json:"paid"`
	Items []WageItem `json:"items"`
}

type WageItem struct {
	ID         ids.ID   `json:"id"`
	ServiceID  ids.ID   `json:"serviceId"`
	Duration   int32    `json:"duration"`
	Start      int32    `json:"start"`
	IsRequest  bool     `json:"isRequest"`
	Commission int64    `json:"commission"`
	Addons     []string `json:"addons"`
}

type WageClear struct {
	ID      ids.ID     `json:"id"`
	StaffID ids.ID     `json:"staffId"`
	Until   string     `json:"until"`
	Total   int64      `json:"total"`
	Date    string     `json:"date"`
	At      int32      `json:"at"`
	By      string     `json:"by"`
	Voided  bool       `json:"voided"`
	Days    []ClearDay `json:"days"`
}

type ClearDay struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

// OpenJob = งานที่ไม่มีใครได้ค่ามือตอนนี้: ยังไม่เริ่ม/ยังไม่จ่าย หรือไม่ได้ระบุหมอ (StaffID ว่าง)
type OpenJob struct {
	StaffID *ids.ID `json:"staffId"`
	Date    string  `json:"date"`
	OrderNo string  `json:"orderNo"`
}

// shortcut: คิดจากประวัติทั้งหมดทุกครั้ง — ตัดช่วง/ยกยอดมาเมื่อข้อมูลหลายปีเริ่มช้า
func wages(ctx context.Context, q *dbgen.Queries, store ids.ID) (out Wages, err error) {
	items, err := q.ListWageItems(ctx, dbgen.ListWageItemsParams{StoreID: store, Today: platform.Today()})
	if err != nil {
		return out, err
	}
	attendance, err := q.ListWageAttendance(ctx, store)
	if err != nil {
		return out, err
	}
	clears, err := q.ListWageClears(ctx, store)
	if err != nil {
		return out, err
	}
	paid, err := q.ListWageClearDays(ctx, store)
	if err != nil {
		return out, err
	}

	type key struct {
		staff ids.ID
		date  string
	}
	days := map[key]*WageDay{}
	day := func(staff ids.ID, date string) *WageDay {
		k := key{staff, date}
		if days[k] == nil {
			days[k] = &WageDay{StaffID: staff, Date: date, Items: []WageItem{}}
		}
		return days[k]
	}

	out = Wages{Days: []WageDay{}, Clears: []WageClear{}, Open: []OpenJob{}}
	type openKey struct {
		staff   ids.ID
		orderNo string
	}
	seen := map[openKey]bool{}
	for _, i := range items {
		staff := ids.ID(i.Staff)
		switch {
		case i.Counts && staff != 0:
			d := day(staff, i.Date)
			d.Commission += i.Commission
			if i.IsRequest {
				d.RequestFee += i.RequestFee
			}
			d.Items = append(d.Items, WageItem{i.ID, i.ServiceID, i.DurationMin, i.StartMin, i.IsRequest, i.Commission, i.Addons})
		case i.Counts || staff != 0:
			// หลายรายการของหมอคนเดียวในออเดอร์เดียว บอกครั้งเดียว
			if k := (openKey{staff, i.OrderNo}); !seen[k] {
				seen[k] = true
				out.Open = append(out.Open, OpenJob{optional(i.Staff), i.Date, i.OrderNo})
			}
		}
	}
	for _, a := range attendance {
		d := day(a.StaffID, a.Date)
		d.Attended, d.Guarantee = true, a.Guarantee
	}

	byClear := map[ids.ID][]ClearDay{}
	for _, p := range paid {
		byClear[p.ClearID] = append(byClear[p.ClearID], ClearDay{p.Date, p.Amount})
		if !p.Voided {
			day(p.StaffID, p.Date).Paid += p.Amount
		}
	}
	for _, c := range clears {
		out.Clears = append(out.Clears, WageClear{c.ID, c.StaffID, c.Until, c.Total, c.Date, c.At, c.ClearedBy, c.Voided, byClear[c.ID]})
	}

	for _, d := range days {
		if d.Attended {
			d.Topup = max(0, d.Guarantee-d.Commission)
		}
		d.Payable = d.Commission + d.Topup + d.RequestFee
		if d.Payable != 0 || d.Paid != 0 || len(d.Items) > 0 {
			out.Days = append(out.Days, *d)
		}
	}
	slices.SortFunc(out.Days, func(a, b WageDay) int { return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(a.StaffID, b.StaffID)) })
	return out, nil
}

type clearRequest struct {
	Until string `json:"until"`
	Staff []struct {
		StaffID ids.ID `json:"staffId"`
		// ยอดค้างที่หน้าจอแสดงตอนกดยืนยัน: ไม่ตรง = มีคนเคลียร์หรือแก้งานไปแล้ว
		Total int64 `json:"total"`
	} `json:"staff"`
}

// lockStaff กันเคลียร์/ยกเลิกการเข้างานของหมอคนเดียวกันพร้อมกัน
func lockStaff(ctx context.Context, q *dbgen.Queries, store ids.ID, staff []ids.ID) error {
	list := make([]int64, len(staff))
	for i, id := range staff {
		list[i] = int64(id)
	}
	locked, err := q.LockStaff(ctx, dbgen.LockStaffParams{StoreID: store, StaffIds: list})
	if err == nil && len(locked) != len(list) {
		err = platform.Conflict("ไม่พบหมอนวด")
	}
	return err
}

func clearWages(ctx context.Context, q *dbgen.Queries, s platform.Session, in clearRequest) error {
	staff := make([]ids.ID, len(in.Staff))
	for i, st := range in.Staff {
		staff[i] = st.StaffID
	}
	if slices.Sort(staff); len(slices.Compact(slices.Clone(staff))) != len(staff) {
		return platform.Invalid("หมอนวดซ้ำ")
	}
	if err := lockStaff(ctx, q, s.StoreID, staff); err != nil {
		return err
	}
	// อ่านหลังได้ล็อกแล้ว จึงเห็นรอบที่คำขอก่อนหน้าเพิ่งบันทึก
	now, err := wages(ctx, q, s.StoreID)
	if err != nil {
		return err
	}
	for _, st := range in.Staff {
		var total int64
		var due []ClearDay
		for _, d := range now.Days {
			if d.StaffID == st.StaffID && d.Date <= in.Until && d.Payable != d.Paid {
				total += d.Payable - d.Paid
				due = append(due, ClearDay{d.Date, d.Payable - d.Paid})
			}
		}
		if total != st.Total {
			return platform.Conflict("ยอดค่ามือเปลี่ยนไปแล้ว ตรวจยอดแล้วลองอีกครั้ง")
		}
		if total <= 0 {
			return platform.Invalid("ไม่มียอดค่ามือค้างจ่าย")
		}
		id, err := q.AddWageClear(ctx, dbgen.AddWageClearParams{StoreID: s.StoreID, StaffID: st.StaffID, Until: in.Until, Total: total, Actor: int64(s.UserID)})
		if err != nil {
			return err
		}
		for _, d := range due {
			if err := q.AddWageClearDay(ctx, dbgen.AddWageClearDayParams{ClearID: id, Date: d.Date, Amount: d.Amount}); err != nil {
				return err
			}
		}
	}
	return nil
}

// cancelAttendance ลบการเข้างานที่กดผิดของวันนั้น (ประกันมือหายไปด้วย)
func cancelAttendance(ctx context.Context, q *dbgen.Queries, store, staff ids.ID, date string) error {
	if err := lockStaff(ctx, q, store, []ids.ID{staff}); err != nil {
		return err
	}
	now, err := wages(ctx, q, store)
	if err != nil {
		return err
	}
	for _, d := range now.Days {
		if d.StaffID == staff && d.Date == date {
			if len(d.Items) > 0 {
				return platform.Conflict("วันนั้นมีงานแล้ว ยกเลิกการเข้างานไม่ได้")
			}
			if d.Paid != 0 {
				return platform.Conflict("วันนั้นเคลียร์ค่ามือแล้ว ยกเลิกรอบเคลียร์ก่อน")
			}
		}
	}
	n, err := q.DeleteAttendanceDay(ctx, dbgen.DeleteAttendanceDayParams{StoreID: store, StaffID: staff, Date: date})
	if err == nil && n == 0 {
		err = platform.Conflict("ไม่พบการเข้างานของวันนั้น")
	}
	return err
}

func pastDate(date string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil || date > platform.Today() {
		return platform.Invalid("วันที่ไม่ถูกต้อง")
	}
	return nil
}

func wageRoutes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/wages", platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		return wages(r.Context(), a.Q, s.StoreID)
	})

	a.Handle(mux, "POST /api/v1/wages/clear", platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in clearRequest
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if err := pastDate(in.Until); err != nil {
			return nil, err
		}
		if len(in.Staff) == 0 {
			return nil, platform.Invalid("ไม่มียอดค่ามือค้างจ่าย")
		}
		return nil, a.Write(r.Context(), s, "wage", "clear", func(q *dbgen.Queries) (ids.ID, any, error) {
			return s.StoreID, in, clearWages(r.Context(), q, s, in)
		})
	})

	a.Handle(mux, "POST /api/v1/wages/clears/{id}/void", platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		id, err := platform.PathID(r)
		if err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "wage", "void", func(q *dbgen.Queries) (ids.ID, any, error) {
			n, err := q.VoidWageClear(r.Context(), dbgen.VoidWageClearParams{ID: id, StoreID: s.StoreID, Actor: int64(s.UserID)})
			if err != nil || n == 1 {
				return id, nil, err
			}
			found, err := q.WageClearExists(r.Context(), dbgen.WageClearExistsParams{ID: id, StoreID: s.StoreID})
			switch {
			case err != nil:
			case found:
				err = platform.Conflict("รอบนี้ถูกยกเลิกไปแล้ว")
			default:
				err = platform.ErrNotFound
			}
			return 0, nil, err
		})
	})

	a.Handle(mux, "POST /api/v1/wages/cancel-attendance", platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in struct {
			StaffID ids.ID `json:"staffId"`
			Date    string `json:"date"`
		}
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if err := pastDate(in.Date); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "attendance", "cancel", func(q *dbgen.Queries) (ids.ID, any, error) {
			return in.StaffID, in, cancelAttendance(r.Context(), q, s.StoreID, in.StaffID, in.Date)
		})
	})
}

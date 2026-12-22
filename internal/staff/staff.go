// Package staff: ประเภทหมอ หมอ ความถนัด ค่ามือ
package staff

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// Staff ตาม types.ts (working/queuePos เป็นของเฟส 1) — ServiceIDs nil = ทำได้ทุกบริการ
type Staff struct {
	ID         ids.ID    `json:"id"`
	Nickname   string    `json:"nickname"`
	TypeID     ids.ID    `json:"typeId"`
	Photo      string    `json:"photo,omitempty"`
	FirstName  string    `json:"firstName,omitempty"`
	LastName   string    `json:"lastName,omitempty"`
	Email      string    `json:"email,omitempty"`
	Phone      string    `json:"phone,omitempty"`
	Gender     string    `json:"gender,omitempty"`
	WorkDays   []int16   `json:"workDays"`
	ServiceIDs *[]ids.ID `json:"serviceIds,omitempty"`
	Active     bool      `json:"active"`
}

func (s *Staff) clean() error {
	if err := platform.Required(&s.Nickname, "กรอกชื่อเล่น"); err != nil {
		return err
	}
	s.FirstName, s.LastName = strings.TrimSpace(s.FirstName), strings.TrimSpace(s.LastName)
	s.Email, s.Phone = strings.TrimSpace(s.Email), strings.TrimSpace(s.Phone)
	slices.Sort(s.WorkDays)
	s.WorkDays = slices.Compact(s.WorkDays)
	switch {
	case len(s.WorkDays) == 0 || s.WorkDays[0] < 0 || s.WorkDays[len(s.WorkDays)-1] > 6:
		return platform.Invalid("เลือกวันทำงานอย่างน้อย 1 วัน")
	case s.Email != "" && !platform.EmailRe.MatchString(s.Email):
		return platform.Invalid("รูปแบบอีเมลไม่ถูกต้อง")
	case s.Gender != "" && s.Gender != "female" && s.Gender != "male" && s.Gender != "other":
		return platform.Invalid("เพศไม่ถูกต้อง")
	}
	if err := platform.Phone9to10(s.Phone); err != nil {
		return err
	}
	return platform.Image(s.Photo)
}

func list(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]Staff, error) {
	rows, err := q.ListStaff(ctx, store)
	if err != nil {
		return nil, err
	}
	skills, err := q.ListStaffSkills(ctx, store)
	byStaff := map[ids.ID][]ids.ID{}
	for _, k := range skills {
		byStaff[k.StaffID] = append(byStaff[k.StaffID], k.ServiceID)
	}
	out := make([]Staff, len(rows))
	for i, r := range rows {
		out[i] = Staff{ID: r.ID, Nickname: r.Nickname, TypeID: r.TypeID, Photo: r.Photo, FirstName: r.FirstName, LastName: r.LastName,
			Email: r.Email, Phone: r.Phone, Gender: r.Gender, WorkDays: r.WorkDays, Active: r.Active}
		if !r.AllServices {
			mine := append([]ids.ID{}, byStaff[r.ID]...)
			out[i].ServiceIDs = &mine
		}
	}
	return out, err
}

func saveSkills(ctx context.Context, q *dbgen.Queries, store, id ids.ID, services *[]ids.ID) error {
	if err := q.DeleteStaffSkills(ctx, dbgen.DeleteStaffSkillsParams{StaffID: id, StoreID: store}); err != nil {
		return err
	}
	if services == nil {
		return nil
	}
	for _, sv := range *services {
		if err := q.AddStaffSkill(ctx, dbgen.AddStaffSkillParams{StoreID: store, StaffID: id, ServiceID: sv}); err != nil {
			return err
		}
	}
	return nil
}

func Routes(a *platform.App, mux *http.ServeMux) {
	platform.Resource[dbgen.ListStaffTypesRow]{
		Path: "/api/v1/staff-types", Entity: "staff_type",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListStaffTypesRow, error) {
			return q.ListStaffTypes(ctx, store)
		},
		SetID: func(v *dbgen.ListStaffTypesRow, id ids.ID) { v.ID = id },
		Clean: func(t *dbgen.ListStaffTypesRow) error {
			if t.RequestFee < 0 || t.Guarantee < 0 {
				return platform.Invalid("ใส่ตัวเลขตั้งแต่ 0 ขึ้นไป")
			}
			return platform.Required(&t.Name, "กรอกชื่อประเภทหมอนวด")
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, t *dbgen.ListStaffTypesRow) (ids.ID, error) {
			return q.CreateStaffType(ctx, dbgen.CreateStaffTypeParams{StoreID: s.StoreID, Name: t.Name, RequestFee: t.RequestFee, Guarantee: t.Guarantee, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, t *dbgen.ListStaffTypesRow) error {
			return platform.Affected(q.UpdateStaffType(ctx, dbgen.UpdateStaffTypeParams{ID: id, StoreID: s.StoreID, Name: t.Name, RequestFee: t.RequestFee, Guarantee: t.Guarantee, Actor: s.UserID}))
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteStaffType(ctx, dbgen.DeleteStaffTypeParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"staff_types_name_key": "มีประเภทชื่อนี้แล้ว"},
		DeleteErrs: platform.Constraints{"staff_type_fk": "ยังมีหมอในประเภทนี้ ย้ายหมอไปประเภทอื่นก่อน"},
	}.Register(a, mux)

	platform.Resource[Staff]{
		Path: "/api/v1/staff", Entity: "staff",
		List:  list,
		SetID: func(v *Staff, id ids.ID) { v.ID = id },
		Clean: (*Staff).clean,
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, v *Staff) (ids.ID, error) {
			id, err := q.CreateStaff(ctx, dbgen.CreateStaffParams{StoreID: s.StoreID, TypeID: v.TypeID, Nickname: v.Nickname, FirstName: v.FirstName, LastName: v.LastName,
				Phone: v.Phone, Email: v.Email, Gender: v.Gender, Photo: v.Photo, WorkDays: v.WorkDays, AllServices: v.ServiceIDs == nil, Active: v.Active, Actor: s.UserID})
			if err != nil {
				return 0, err
			}
			return id, saveSkills(ctx, q, s.StoreID, id, v.ServiceIDs)
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, v *Staff) error {
			err := platform.Affected(q.UpdateStaff(ctx, dbgen.UpdateStaffParams{ID: id, StoreID: s.StoreID, TypeID: v.TypeID, Nickname: v.Nickname, FirstName: v.FirstName, LastName: v.LastName,
				Phone: v.Phone, Email: v.Email, Gender: v.Gender, Photo: v.Photo, WorkDays: v.WorkDays, AllServices: v.ServiceIDs == nil, Active: v.Active, Actor: s.UserID}))
			if err != nil {
				return err
			}
			if err := saveSkills(ctx, q, s.StoreID, id, v.ServiceIDs); err != nil {
				return err
			}
			return platform.CheckBookings(ctx, q, s.StoreID)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteStaff(ctx, dbgen.DeleteStaffParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs: platform.Constraints{"staff_type_fk": "เลือกประเภทหมอนวด", "staff_nickname_key": "มีหมอชื่อเล่นนี้แล้ว", "staff_skills_service_fk": "ไม่พบบริการที่เลือก"},
		DeleteErrs: platform.Constraints{
			"order_items_staff_fk": "หมอคนนี้มีประวัติงานแล้ว ลบไม่ได้ — ย้ายไปพักงานแทน",
			"attendance_staff_fk":  "หมอคนนี้มีประวัติเข้างานแล้ว ลบไม่ได้ — ย้ายไปพักงานแทน",
			"wage_clears_staff_fk": "หมอคนนี้มีประวัติค่ามือแล้ว ลบไม่ได้ — ย้ายไปพักงานแทน",
		},
	}.Register(a, mux)

	commissionRoutes(a, mux)
}

// Commission: คีย์ rates = `บริการ|นาที|ประเภทหรือหมอ`, base = `บริการ|นาที` (ตาม types.ts)
type Commission struct {
	Mode  string           `json:"mode"`
	Rates map[string]int64 `json:"rates"`
	Base  map[string]int64 `json:"base,omitempty"`
}

var errKey = platform.Invalid("ข้อมูลค่ามือไม่ถูกต้อง")

// parseKey แยกคีย์เป็นตัวเลข n ส่วน
func parseKey(key string, n int) ([]int64, error) {
	parts := strings.Split(key, "|")
	if len(parts) != n {
		return nil, errKey
	}
	out := make([]int64, n)
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return nil, errKey
		}
		out[i] = v
	}
	return out, nil
}

func saveCommission(ctx context.Context, q *dbgen.Queries, store ids.ID, c Commission) error {
	if err := q.SetCommissionMode(ctx, dbgen.SetCommissionModeParams{ID: store, CommissionMode: c.Mode}); err != nil {
		return err
	}
	for key, amount := range c.Base {
		k, err := parseKey(key, 2)
		if err != nil || amount < 0 {
			return errKey
		}
		err = q.SetBaseCommission(ctx, dbgen.SetBaseCommissionParams{StoreID: store, ServiceID: ids.ID(k[0]), DurationMin: int32(k[1]), Commission: amount})
		if err != nil {
			return err
		}
	}
	if err := q.DeleteCommissionRates(ctx, store); err != nil {
		return err
	}
	for key, amount := range c.Rates {
		k, err := parseKey(key, 3)
		if err != nil || amount < 0 {
			return errKey
		}
		// คีย์ที่ชี้ไปของที่ถูกลบแล้วจะไม่มีแถวถูกเพิ่ม
		err = q.AddCommissionRate(ctx, dbgen.AddCommissionRateParams{StoreID: store, ServiceID: ids.ID(k[0]), DurationMin: int32(k[1]), Ref: k[2], Amount: amount})
		if err != nil {
			return err
		}
	}
	return nil
}

func commissionRoutes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/commission", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		mode, err := a.Q.GetCommissionMode(r.Context(), s.StoreID)
		if err != nil {
			return nil, err
		}
		rows, err := a.Q.ListCommissionRates(r.Context(), s.StoreID)
		out := Commission{Mode: mode, Rates: map[string]int64{}}
		for _, row := range rows {
			out.Rates[row.ServiceID.String()+"|"+strconv.Itoa(int(row.DurationMin))+"|"+strconv.FormatInt(row.Ref, 10)] = row.Amount
		}
		return out, err
	})
	a.Handle(mux, "PUT /api/v1/commission", platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var c Commission
		if err := platform.Decode(r, &c); err != nil {
			return nil, err
		}
		// ไม่ส่ง rates มา = จะลบของเดิมทั้งหมด จึงไม่ยอมรับ
		if (c.Mode != "all" && c.Mode != "type" && c.Mode != "staff") || c.Rates == nil {
			return nil, errKey
		}
		return nil, a.Write(r.Context(), s, "commission", "update", func(q *dbgen.Queries) (ids.ID, any, error) {
			return s.StoreID, c, saveCommission(r.Context(), q, s.StoreID, c)
		})
	})
}

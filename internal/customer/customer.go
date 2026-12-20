// Package customer: ลูกค้า บันทึกลูกค้า สัญชาติ อาชีพ
package customer

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

type Note struct {
	Text string `json:"text"`
	At   string `json:"at"`
}

// Customer ตาม types.ts — ช่องว่างไม่ส่งกลับ (หน้าจอถือว่าไม่ระบุ)
type Customer struct {
	ID          ids.ID `json:"id"`
	MemberCode  string `json:"memberCode"`
	Nickname    string `json:"nickname"`
	Phone       string `json:"phone,omitempty"`
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Gender      string `json:"gender,omitempty"`
	AgeRange    string `json:"ageRange,omitempty"`
	Nationality string `json:"nationality,omitempty"`
	Birthday    string `json:"birthday,omitempty"`
	Occupation  string `json:"occupation,omitempty"`
	Email       string `json:"email,omitempty"`
	TaxID       string `json:"taxId,omitempty"`
	Address     string `json:"address,omitempty"`
	LineID      string `json:"lineId,omitempty"`
	Notes       []Note `json:"notes"`
	CreatedAt   string `json:"createdAt"`
}

func (c *Customer) clean() error {
	if err := platform.Required(&c.Nickname, "กรอกชื่อเล่น"); err != nil {
		return err
	}
	for _, s := range []*string{&c.Phone, &c.FirstName, &c.LastName, &c.Email, &c.TaxID, &c.Address, &c.LineID} {
		*s = strings.TrimSpace(*s)
	}
	switch {
	case c.Email != "" && !platform.EmailRe.MatchString(c.Email):
		return platform.Invalid("รูปแบบอีเมลไม่ถูกต้อง")
	case c.Gender != "" && c.Gender != "female" && c.Gender != "male" && c.Gender != "other":
		return platform.Invalid("เพศไม่ถูกต้อง")
	}
	if c.Birthday != "" {
		if _, err := time.Parse(time.DateOnly, c.Birthday); err != nil {
			return platform.Invalid("วันเกิดไม่ถูกต้อง")
		}
	}
	for i := range c.Notes {
		if err := platform.Required(&c.Notes[i].Text, "กรอกข้อความ"); err != nil {
			return err
		}
	}
	return platform.Phone9to10(c.Phone)
}

// load คืนลูกค้าทั้งร้าน (only = 0) หรือคนเดียว
func load(ctx context.Context, q *dbgen.Queries, store, only ids.ID) ([]Customer, error) {
	rows, err := q.ListCustomers(ctx, dbgen.ListCustomersParams{StoreID: store, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}
	notes, err := q.ListCustomerNotes(ctx, dbgen.ListCustomerNotesParams{StoreID: store, OnlyID: int64(only)})
	out := make([]Customer, len(rows))
	index := map[ids.ID]*Customer{}
	for i, r := range rows {
		out[i] = Customer{r.ID, r.MemberCode, r.Nickname, r.Phone, r.FirstName, r.LastName, r.Gender, r.AgeRange,
			r.Nationality, r.Birthday, r.Occupation, r.Email, r.TaxID, r.Address, r.LineID, []Note{}, r.CreatedOn}
		index[r.ID] = &out[i]
	}
	for _, n := range notes {
		c := index[n.CustomerID]
		c.Notes = append(c.Notes, Note{n.Text, n.NotedOn})
	}
	return out, err
}

// reload เขียนค่าจริงจาก DB กลับลง v (รหัสสมาชิก วันที่ บันทึก)
func reload(ctx context.Context, q *dbgen.Queries, store, id ids.ID, v *Customer) error {
	found, err := load(ctx, q, store, id)
	if err == nil && len(found) == 0 {
		err = platform.ErrNotFound
	}
	if err == nil {
		*v = found[0]
	}
	return err
}

// optionID แปลงชื่อสัญชาติ/อาชีพเป็น id (ว่าง = ไม่ระบุ)
func optionID(ctx context.Context, q *dbgen.Queries, store ids.ID, kind, name, missing string) (*ids.ID, error) {
	if name == "" {
		return nil, nil
	}
	id, err := q.GetCustomerOptionID(ctx, dbgen.GetCustomerOptionIDParams{StoreID: store, Kind: kind, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, platform.Conflict(missing)
	}
	return &id, err
}

func options(ctx context.Context, q *dbgen.Queries, store ids.ID, v *Customer) (nationality, occupation *ids.ID, err error) {
	nationality, err = optionID(ctx, q, store, "nationality", v.Nationality, "ไม่พบสัญชาติที่เลือก")
	if err == nil {
		occupation, err = optionID(ctx, q, store, "occupation", v.Occupation, "ไม่พบอาชีพที่เลือก")
	}
	return
}

func create(ctx context.Context, q *dbgen.Queries, s platform.Session, v *Customer) (ids.ID, error) {
	nationality, occupation, err := options(ctx, q, s.StoreID, v)
	if err != nil {
		return 0, err
	}
	n, err := q.NextCounter(ctx, dbgen.NextCounterParams{StoreID: s.StoreID, Key: "member"})
	if err != nil {
		return 0, err
	}
	bangkok := time.FixedZone("ICT", 7*3600)
	code := time.Now().In(bangkok).Format("2006") + leftPad(n, 4)
	id, err := q.CreateCustomer(ctx, dbgen.CreateCustomerParams{StoreID: s.StoreID, MemberCode: code, Nickname: v.Nickname, Phone: v.Phone,
		FirstName: v.FirstName, LastName: v.LastName, Gender: v.Gender, AgeRange: v.AgeRange, NationalityID: nationality, OccupationID: occupation,
		Birthday: v.Birthday, Email: v.Email, TaxID: v.TaxID, Address: v.Address, LineID: v.LineID, Actor: s.UserID})
	if err != nil {
		return 0, err
	}
	for _, note := range v.Notes {
		if _, err := q.AddCustomerNote(ctx, dbgen.AddCustomerNoteParams{CustomerID: id, StoreID: s.StoreID, Text: note.Text, Actor: s.UserID}); err != nil {
			return 0, err
		}
	}
	return id, reload(ctx, q, s.StoreID, id, v)
}

func update(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, v *Customer) error {
	nationality, occupation, err := options(ctx, q, s.StoreID, v)
	if err != nil {
		return err
	}
	err = platform.Affected(q.UpdateCustomer(ctx, dbgen.UpdateCustomerParams{ID: id, StoreID: s.StoreID, Nickname: v.Nickname, Phone: v.Phone,
		FirstName: v.FirstName, LastName: v.LastName, Gender: v.Gender, AgeRange: v.AgeRange, NationalityID: nationality, OccupationID: occupation,
		Birthday: v.Birthday, Email: v.Email, TaxID: v.TaxID, Address: v.Address, LineID: v.LineID, Actor: s.UserID}))
	if err != nil {
		return err
	}
	return reload(ctx, q, s.StoreID, id, v)
}

func leftPad(n int64, width int) string {
	s := strconv.FormatInt(n, 10)
	return strings.Repeat("0", max(width-len(s), 0)) + s
}

func optionRoutes(a *platform.App, mux *http.ServeMux, path, kind, required string) {
	platform.Resource[dbgen.ListCustomerOptionsRow]{
		Path: path, Entity: kind,
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListCustomerOptionsRow, error) {
			return q.ListCustomerOptions(ctx, dbgen.ListCustomerOptionsParams{StoreID: store, Kind: kind})
		},
		SetID: func(v *dbgen.ListCustomerOptionsRow, id ids.ID) { v.ID = id },
		Clean: func(o *dbgen.ListCustomerOptionsRow) error { return platform.Required(&o.Name, required) },
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, o *dbgen.ListCustomerOptionsRow) (ids.ID, error) {
			return q.CreateCustomerOption(ctx, dbgen.CreateCustomerOptionParams{StoreID: s.StoreID, Kind: kind, Name: o.Name, Active: o.Active, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, o *dbgen.ListCustomerOptionsRow) error {
			return platform.Affected(q.UpdateCustomerOption(ctx, dbgen.UpdateCustomerOptionParams{ID: id, StoreID: s.StoreID, Kind: kind, Name: o.Name, Active: o.Active, Actor: s.UserID}))
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteCustomerOption(ctx, dbgen.DeleteCustomerOptionParams{ID: id, StoreID: s.StoreID, Kind: kind}))
		},
		SaveErrs: platform.Constraints{"customer_options_name_key": "มีชื่อนี้แล้ว"},
		DeleteErrs: platform.Constraints{
			"customers_nationality_fk": "มีลูกค้าใช้อยู่ ลบไม่ได้ — ปิดใช้งานแทน",
			"customers_occupation_fk":  "มีลูกค้าใช้อยู่ ลบไม่ได้ — ปิดใช้งานแทน",
		},
	}.Register(a, mux)
}

func Routes(a *platform.App, mux *http.ServeMux) {
	optionRoutes(a, mux, "/api/v1/nationalities", "nationality", "กรอกสัญชาติ")
	optionRoutes(a, mux, "/api/v1/occupations", "occupation", "กรอกอาชีพ")

	platform.Resource[Customer]{
		Path: "/api/v1/customers", Entity: "customer", Writers: platform.LoggedIn,
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]Customer, error) {
			return load(ctx, q, store, 0)
		},
		SetID:    func(v *Customer, id ids.ID) { v.ID = id },
		Clean:    (*Customer).clean,
		Create:   create,
		Update:   update,
		SaveErrs: platform.Constraints{"customers_phone_key": "เบอร์นี้มีลูกค้าใช้แล้ว"},
	}.Register(a, mux)

	a.Handle(mux, "POST /api/v1/customers/{id}/notes", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		id, err := platform.PathID(r)
		if err != nil {
			return nil, err
		}
		var note Note
		if err := platform.Decode(r, &note); err != nil {
			return nil, err
		}
		if err := platform.Required(&note.Text, "กรอกข้อความ"); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "customer", "note", func(q *dbgen.Queries) (ids.ID, any, error) {
			return id, note, platform.Affected(q.AddCustomerNote(r.Context(), dbgen.AddCustomerNoteParams{CustomerID: id, StoreID: s.StoreID, Text: note.Text, Actor: s.UserID}))
		})
	})
}

// Package store: ข้อมูลร้าน, ตั้งค่า, ช่องทางจอง/รับเงิน
package store

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

type Day struct {
	Open bool  `json:"open"`
	From int32 `json:"from"`
	To   int32 `json:"to"`
}

type Shop struct {
	Info  dbgen.GetStoreInfoRow `json:"info"`
	Hours []Day                 `json:"hours"`
}

type Settings struct {
	PaymentTime      string `json:"paymentTime"`
	BoardView        string `json:"boardView"`
	RequireGender    bool   `json:"requireGender"`
	RequireAgencyRef bool   `json:"requireAgencyRef"`
	RequireCardType  bool   `json:"requireCardType"`
}

type Receipt struct {
	NameTh        string `json:"nameTh"`
	AddressTh     string `json:"addressTh"`
	NameEn        string `json:"nameEn"`
	AddressEn     string `json:"addressEn"`
	Phone         string `json:"phone"`
	TaxID         string `json:"taxId"`
	Logo          string `json:"logo"`
	Kind          string `json:"kind"`
	Lang          string `json:"lang"`
	Group         string `json:"group"`
	NameMode      string `json:"nameMode"`
	CustomerInfo  string `json:"customerInfo"`
	PackageMode   string `json:"packageMode"`
	VoucherMode   string `json:"voucherMode"`
	ShowPayments  bool   `json:"showPayments"`
	ShowPosID     bool   `json:"showPosId"`
	ShowNote      bool   `json:"showNote"`
	ShowSignature bool   `json:"showSignature"`
}

func oneOf(v string, allowed ...string) bool { return slices.Contains(allowed, v) }

func (s *Settings) clean() error {
	if !oneOf(s.PaymentTime, "actual", "booking") || !oneOf(s.BoardView, "staff", "bed") {
		return platform.Invalid("ค่าตั้งค่าไม่ถูกต้อง")
	}
	return nil
}

func (r *Receipt) clean() error {
	if err := platform.Required(&r.NameTh, "กรอกชื่อร้าน (ภาษาไทย)"); err != nil {
		return err
	}
	if err := platform.Phone9to10(r.Phone); err != nil {
		return err
	}
	tax := strings.TrimSpace(r.TaxID)
	switch {
	case tax != "" && (len(tax) != 13 || platform.Digits(tax) != tax):
		return platform.Invalid("เลขประจำตัวผู้เสียภาษีต้องเป็นตัวเลข 13 หลัก")
	case r.Kind == "taxInvoice" && tax == "":
		return platform.Invalid("ใบกำกับภาษีต้องมีเลขประจำตัวผู้เสียภาษี")
	case !oneOf(r.Kind, "receipt", "taxInvoice") || !oneOf(r.Lang, "th", "en") || !oneOf(r.Group, "item", "customer") ||
		!oneOf(r.NameMode, "nickname", "real") || !oneOf(r.CustomerInfo, "none", "name", "gender") ||
		!oneOf(r.PackageMode, "summary", "split") || !oneOf(r.VoucherMode, "summary", "split"):
		return platform.Invalid("ค่าตั้งค่าใบเสร็จไม่ถูกต้อง")
	}
	r.TaxID = tax
	return platform.Image(r.Logo)
}

func (s *Shop) clean() error {
	if err := platform.Required(&s.Info.Name, "กรอกชื่อร้าน"); err != nil {
		return err
	}
	if e := strings.TrimSpace(s.Info.Email); e != "" && !platform.EmailRe.MatchString(e) {
		return platform.Invalid("รูปแบบอีเมลไม่ถูกต้อง")
	}
	if len(s.Hours) != 7 {
		return platform.Invalid("เวลาเปิด-ปิดต้องครบ 7 วัน")
	}
	for _, d := range s.Hours {
		if d.From < 0 || d.From > 1440 || d.To < 0 || d.To > 1440 || (d.Open && d.To <= d.From) {
			return platform.Invalid("เวลาปิดต้องอยู่หลังเวลาเปิด")
		}
	}
	return platform.Phone9to10(s.Info.Phone)
}

func getShop(ctx context.Context, q *dbgen.Queries, store ids.ID) (Shop, error) {
	info, err := q.GetStoreInfo(ctx, store)
	if err != nil {
		return Shop{}, err
	}
	rows, err := q.ListStoreHours(ctx, store)
	shop := Shop{Info: info, Hours: []Day{}}
	for _, r := range rows {
		shop.Hours = append(shop.Hours, Day{r.IsOpen, r.FromMin, r.ToMin})
	}
	return shop, err
}

func setHours(ctx context.Context, q *dbgen.Queries, store ids.ID, hours []Day) error {
	for i, d := range hours {
		if err := q.UpsertStoreHour(ctx, dbgen.UpsertStoreHourParams{StoreID: store, Weekday: int16(i), IsOpen: d.Open, FromMin: d.From, ToMin: d.To}); err != nil {
			return err
		}
	}
	return nil
}

// put = PUT ของค่าที่มีอันเดียวต่อร้าน
func put[T any](a *platform.App, mux *http.ServeMux, path, entity string, clean func(*T) error, save func(ctx context.Context, q *dbgen.Queries, store ids.ID, v *T) error) {
	a.Handle(mux, "PUT "+path, platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var v T
		if err := platform.Decode(r, &v); err != nil {
			return nil, err
		}
		if err := clean(&v); err != nil {
			return nil, err
		}
		err := a.Write(r.Context(), s, entity, "update", func(q *dbgen.Queries) (ids.ID, any, error) {
			return s.StoreID, v, save(r.Context(), q, s.StoreID, &v)
		})
		return v, err
	})
}

// getJSON คืนค่า jsonb ที่เก็บไว้ตามเดิม
func getJSON(a *platform.App, mux *http.ServeMux, path string, load func(ctx context.Context, store ids.ID) ([]byte, error)) {
	a.Handle(mux, "GET "+path, platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		b, err := load(r.Context(), s.StoreID)
		return json.RawMessage(b), err
	})
}

func Routes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/shop", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		return getShop(r.Context(), a.Q, s.StoreID)
	})
	put(a, mux, "/api/v1/shop", "shop", (*Shop).clean, func(ctx context.Context, q *dbgen.Queries, store ids.ID, v *Shop) error {
		i := v.Info
		if err := q.UpdateStoreInfo(ctx, dbgen.UpdateStoreInfoParams{ID: store, Name: i.Name, Branch: i.Branch, Email: strings.TrimSpace(i.Email), Phone: i.Phone, Facebook: i.Facebook, LineID: i.LineID, Address: i.Address}); err != nil {
			return err
		}
		// รหัสร้านแก้ไม่ได้ ส่งกลับค่าจริง
		info, err := q.GetStoreInfo(ctx, store)
		if err != nil {
			return err
		}
		v.Info = info
		return setHours(ctx, q, store, v.Hours)
	})

	getJSON(a, mux, "/api/v1/settings", a.Q.GetSettings)
	put(a, mux, "/api/v1/settings", "settings", (*Settings).clean, func(ctx context.Context, q *dbgen.Queries, store ids.ID, v *Settings) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return q.SetSettings(ctx, dbgen.SetSettingsParams{ID: store, Settings: b})
	})

	getJSON(a, mux, "/api/v1/receipt", a.Q.GetReceipt)
	put(a, mux, "/api/v1/receipt", "receipt", (*Receipt).clean, func(ctx context.Context, q *dbgen.Queries, store ids.ID, v *Receipt) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return q.SetReceipt(ctx, dbgen.SetReceiptParams{ID: store, Receipt: b})
	})

	channels().Register(a, mux)
	payChannels().Register(a, mux)
}

// CreateDefault สร้างร้านพร้อมค่าตั้งต้น เวลาเปิดปิด และช่องทาง Walk-in
func CreateDefault(ctx context.Context, q *dbgen.Queries) (ids.ID, error) {
	const name = "Thai Spine"
	settings, err := json.Marshal(Settings{PaymentTime: "actual", BoardView: "staff"})
	if err != nil {
		return 0, err
	}
	receipt, err := json.Marshal(Receipt{
		NameTh: name, NameEn: name, Logo: "/logo-black.png", Kind: "receipt", Lang: "th", Group: "item", NameMode: "nickname",
		CustomerInfo: "name", PackageMode: "summary", VoucherMode: "summary", ShowPayments: true,
	})
	if err != nil {
		return 0, err
	}
	id, err := q.CreateStore(ctx, dbgen.CreateStoreParams{Code: "0001", Name: name, Settings: settings, Receipt: receipt})
	if err != nil {
		return 0, err
	}
	hours := slices.Repeat([]Day{{Open: true, From: 600, To: 1440}}, 7)
	if err := setHours(ctx, q, id, hours); err != nil {
		return 0, err
	}
	_, err = q.CreateChannel(ctx, dbgen.CreateChannelParams{StoreID: id, Name: "Walk-in", Kind: "walkin", Active: true})
	return id, err
}

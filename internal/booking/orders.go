// Package booking: ออเดอร์/ตารางคิว และการเข้างาน
package booking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// ช่วงเวลาที่รับจองได้ (ตรงกับ DAY_START/DAY_END ของหน้าจอ)
const dayStart, dayEnd, slot = 10 * 60, 24 * 60, 15

// Order ตาม types.ts
type Order struct {
	ID           ids.ID    `json:"id"`
	OrderNo      string    `json:"orderNo"`
	Date         string    `json:"date"`
	ChannelID    ids.ID    `json:"channelId"`
	AgencyRef    string    `json:"agencyRef,omitempty"`
	Phone        string    `json:"phone,omitempty"`
	Status       string    `json:"status"`
	Guests       []Guest   `json:"guests"`
	Payments     []Payment `json:"payments"`
	Tip          int64     `json:"tip"`
	PayNote      string    `json:"payNote,omitempty"`
	ReceiptNo    string    `json:"receiptNo,omitempty"`
	Note         string    `json:"note,omitempty"`
	CancelReason string    `json:"cancelReason,omitempty"`
	Refunds      []Refund  `json:"refunds,omitempty"`
}

type Refund struct {
	ID        ids.ID `json:"id"`
	ReceiptNo string `json:"receiptNo,omitempty"`
	Amount    int64  `json:"amount"`
	Reason    string `json:"reason"`
	Date      string `json:"date"`
	At        int32  `json:"at"`
}

type Payment struct {
	ID        ids.ID `json:"id"`
	Method    string `json:"method"`
	ChannelID ids.ID `json:"channelId,omitempty"`
	Amount    int64  `json:"amount"`
	// วันเวลาที่ลงรับเงิน (ไม่ใช่วันนัด)
	Date string `json:"date"`
	At   int32  `json:"at"`
}

type Guest struct {
	ID         ids.ID `json:"id"`
	Name       string `json:"name"`
	CustomerID ids.ID `json:"customerId,omitempty"`
	Items      []Item `json:"items"`
}

type Item struct {
	ID        ids.ID  `json:"id"`
	ServiceID ids.ID  `json:"serviceId"`
	Duration  int32   `json:"duration"`
	Price     int64   `json:"price"`
	Start     int32   `json:"start"`
	StaffID   *ids.ID `json:"staffId"`
	BedID     *ids.ID `json:"bedId"`
	IsRequest bool    `json:"isRequest"`
	Addons    []Addon `json:"addons,omitempty"`
}

type Addon struct {
	ID         ids.ID `json:"id"`
	AddonID    ids.ID `json:"addonId"`
	OptionID   ids.ID `json:"optionId"`
	Name       string `json:"name"`
	Price      int64  `json:"price"`
	Commission int64  `json:"commission"`
}

// คำขอจอง: ส่งมาแค่สิ่งที่เลือก ราคา/ชื่อ/ค่ามือ server อ่านจากฐานข้อมูลเอง
type newOrder struct {
	Date      string `json:"date"`
	ChannelID ids.ID `json:"channelId"`
	AgencyRef string `json:"agencyRef"`
	Phone     string `json:"phone"`
	Note      string `json:"note"`
	Guests    []struct {
		Name       string    `json:"name"`
		CustomerID ids.ID    `json:"customerId"`
		Items      []newItem `json:"items"`
	} `json:"guests"`
}

type newItem struct {
	ServiceID ids.ID `json:"serviceId"`
	Duration  int32  `json:"duration"`
	Start     int32  `json:"start"`
	StaffID   ids.ID `json:"staffId"`
	BedID     ids.ID `json:"bedId"`
	IsRequest bool   `json:"isRequest"`
	Addons    []pick `json:"addons"`
}

type pick struct {
	AddonID  ids.ID `json:"addonId"`
	OptionID ids.ID `json:"optionId"`
}

func optional(id int64) *ids.ID {
	if id == 0 {
		return nil
	}
	v := ids.ID(id)
	return &v
}

// load คืนออเดอร์ตั้งแต่วันที่ from (only != 0 = ออเดอร์เดียว)
func load(ctx context.Context, q *dbgen.Queries, store ids.ID, from string, only ids.ID) ([]Order, error) {
	orders, err := q.ListOrders(ctx, dbgen.ListOrdersParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}
	guests, err := q.ListOrderGuests(ctx, dbgen.ListOrderGuestsParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}
	items, err := q.ListOrderItems(ctx, dbgen.ListOrderItemsParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}
	addons, err := q.ListOrderAddons(ctx, dbgen.ListOrderAddonsParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}

	payments, err := q.ListPayments(ctx, dbgen.ListPaymentsParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}

	refunds, err := q.ListRefunds(ctx, dbgen.ListRefundsParams{StoreID: store, FromDate: from, OnlyID: int64(only)})
	if err != nil {
		return nil, err
	}

	refunded := map[ids.ID][]Refund{}
	for _, r := range refunds {
		refunded[r.OrderID] = append(refunded[r.OrderID], Refund{r.ID, r.ReceiptNo, r.Amount, r.Reason, r.Date, r.At})
	}
	paid := map[ids.ID][]Payment{}
	for _, p := range payments {
		paid[p.OrderID] = append(paid[p.OrderID], Payment{p.ID, p.Method, ids.ID(p.Channel), p.Amount, p.Date, p.At})
	}
	extra := map[ids.ID][]Addon{}
	for _, a := range addons {
		extra[a.ItemID] = append(extra[a.ItemID], Addon{a.ID, a.AddonID, a.OptionID, a.Name, a.Price, a.Commission})
	}
	byGuest := map[ids.ID][]Item{}
	for _, i := range items {
		byGuest[i.GuestID] = append(byGuest[i.GuestID], Item{i.ID, i.ServiceID, i.DurationMin, i.Price, i.StartMin, optional(i.Staff), optional(i.Bed), i.IsRequest, extra[i.ID]})
	}
	byOrder := map[ids.ID][]Guest{}
	for _, g := range guests {
		byOrder[g.OrderID] = append(byOrder[g.OrderID], Guest{g.ID, g.Name, ids.ID(g.Customer), byGuest[g.ID]})
	}
	out := make([]Order, len(orders))
	for i, o := range orders {
		out[i] = Order{ID: o.ID, OrderNo: o.OrderNo, Date: o.Date, ChannelID: o.ChannelID, AgencyRef: o.AgencyRef, Phone: o.Phone,
			Status: o.Status, Guests: byOrder[o.ID], Payments: append([]Payment{}, paid[o.ID]...), Note: o.Note, CancelReason: o.CancelReason,
			Tip: o.Tip, PayNote: o.PayNote, ReceiptNo: o.ReceiptNo, Refunds: refunded[o.ID]}
	}
	return out, nil
}

// found แปลง "ไม่มีแถว" เป็นข้อความที่บอกผู้ใช้
func found(err error, missing string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.Conflict(missing)
	}
	return err
}

func checkTime(start, duration int32) error {
	switch {
	case start%slot != 0:
		return platform.Invalid("เวลาเริ่มไม่ถูกต้อง")
	case start < dayStart || start+duration > dayEnd:
		return platform.Invalid("อยู่นอกเวลาเปิดร้าน")
	}
	return nil
}

// checkStaff: หมอต้องยังทำงานอยู่และทำบริการนี้ได้
func checkStaff(ctx context.Context, q *dbgen.Queries, store, staff, service ids.ID, serviceName string) (string, error) {
	s, err := q.GetStaffForOrder(ctx, dbgen.GetStaffForOrderParams{ID: staff, StoreID: store, ServiceID: service})
	switch {
	case err != nil:
		return "", found(err, "ไม่พบหมอนวด")
	case !s.Active:
		return "", platform.Conflict(s.Nickname + " พักงานหรือเลิกจ้างแล้ว")
	case !s.AllServices && !s.HasSkill:
		return "", platform.Conflict(s.Nickname + " ทำบริการ " + serviceName + " ไม่ได้")
	}
	return s.Nickname, nil
}

// checkBed: เตียงต้องเปิดใช้งาน (เตียง ห้อง ชั้น) และชนิดตรงกับบริการ — คืนชื่อไว้บอกผู้ใช้
func checkBed(ctx context.Context, q *dbgen.Queries, store, bed ids.ID, service dbgen.GetServiceForOrderRow) (string, error) {
	b, err := q.GetBedForOrder(ctx, dbgen.GetBedForOrderParams{ID: bed, StoreID: store})
	if err != nil {
		return "", found(err, "ไม่พบเตียง")
	}
	name := "เตียง " + b.Name
	if b.Kind == "chair" {
		name = "เก้าอี้ " + b.Name
	}
	switch {
	case !b.Live:
		return "", platform.Conflict(name + " ปิดใช้งานอยู่")
	case !slices.Contains(service.BedKinds, b.Kind):
		return "", platform.Conflict(service.Name + " ใช้" + name + " ไม่ได้")
	}
	return name, nil
}

func hhmm(min int32) string { return fmt.Sprintf("%02d.%02d", min/60%24, min%60) }

// busy แปลง exclusion constraint เป็นข้อความว่าใครไม่ว่างช่วงไหน
func busy(err error, staff, bed string, start, duration int32) error {
	when := " ช่วง " + hhmm(start) + " - " + hhmm(start+duration)
	return platform.Constraints{
		"order_items_staff_busy": "หมอ" + staff + "มีคิวอื่น" + when,
		"order_items_bed_busy":   strings.TrimSpace(bed) + " ไม่ว่าง" + when,
	}.Translate(err)
}

// saveAddons เขียนบริการเสริมของรายการใหม่ทั้งชุด; ตัวเลือกที่มีอยู่แล้ว (kept) คงชื่อ/ราคา ณ ตอนเลือก
func saveAddons(ctx context.Context, q *dbgen.Queries, store, item, group ids.ID, picks []pick, kept map[pick]Addon) error {
	seen := map[ids.ID]bool{}
	for _, p := range picks {
		if seen[p.AddonID] {
			return platform.Invalid("บริการเสริมซ้ำ")
		}
		seen[p.AddonID] = true
		a, ok := kept[p]
		if !ok {
			row, err := q.GetAddonForOrder(ctx, dbgen.GetAddonForOrderParams{StoreID: store, GroupID: group, AddonID: p.AddonID, OptionID: p.OptionID})
			if err != nil {
				return found(err, "เลือกบริการเสริมนี้กับบริการนี้ไม่ได้")
			}
			name := row.AddonName
			if row.OptionName != row.AddonName {
				name += " " + row.OptionName
			}
			a = Addon{Name: name, Price: row.Price, Commission: row.Commission}
		}
		err := q.AddOrderAddon(ctx, dbgen.AddOrderAddonParams{StoreID: store, ItemID: item, AddonID: p.AddonID, OptionID: p.OptionID, Name: a.Name, Price: a.Price, Commission: a.Commission})
		if err != nil {
			return err
		}
	}
	return nil
}

func create(ctx context.Context, q *dbgen.Queries, s platform.Session, in newOrder) (ids.ID, error) {
	date, err := time.Parse(time.DateOnly, in.Date)
	if err != nil || in.Date < platform.Today() {
		return 0, platform.Invalid("จองย้อนหลังไม่ได้")
	}
	channel, err := q.GetChannelForOrder(ctx, dbgen.GetChannelForOrderParams{ID: in.ChannelID, StoreID: s.StoreID})
	if err != nil {
		return 0, found(err, "ไม่พบช่องทางการจอง")
	}
	if !channel.Active {
		return 0, platform.Conflict("ช่องทาง " + channel.Name + " ปิดใช้งานอยู่")
	}
	in.AgencyRef, in.Phone, in.Note = strings.TrimSpace(in.AgencyRef), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Note)
	if channel.Kind != "agency" {
		in.AgencyRef = ""
	} else if in.AgencyRef == "" {
		raw, err := q.GetSettings(ctx, s.StoreID)
		if err != nil {
			return 0, err
		}
		var settings struct{ RequireAgencyRef bool }
		if err := json.Unmarshal(raw, &settings); err != nil {
			return 0, err
		}
		if settings.RequireAgencyRef {
			return 0, platform.Invalid("กรอกรหัสอ้างอิง " + channel.Name)
		}
	}
	if len(in.Guests) == 0 {
		return 0, platform.Invalid("ยังไม่มีลูกค้าในใบจอง")
	}

	// ตัวนับล็อกแถวของวันนั้นจนจบ transaction คำขอจองวันเดียวกันจึงเข้าคิวกัน
	n, err := q.NextCounter(ctx, dbgen.NextCounterParams{StoreID: s.StoreID, Key: "order:" + in.Date})
	if err != nil {
		return 0, err
	}
	order, err := q.CreateOrder(ctx, dbgen.CreateOrderParams{StoreID: s.StoreID, OrderNo: fmt.Sprintf("%s-%03d", date.Format("060102"), n),
		Date: in.Date, ChannelID: in.ChannelID, AgencyRef: in.AgencyRef, Phone: in.Phone, Note: in.Note, Actor: s.UserID})
	if err != nil {
		return 0, err
	}
	for _, g := range in.Guests {
		if err := platform.Required(&g.Name, "กรอกชื่อลูกค้า"); err != nil {
			return 0, err
		}
		if len(g.Items) == 0 {
			return 0, platform.Invalid("ยังไม่ได้เลือกบริการ")
		}
		guest, err := q.CreateOrderGuest(ctx, dbgen.CreateOrderGuestParams{StoreID: s.StoreID, OrderID: order, Customer: int64(g.CustomerID), Name: g.Name})
		if err != nil {
			return 0, platform.Constraints{"order_guests_customer_fk": "ไม่พบลูกค้า"}.Translate(err)
		}
		for _, item := range g.Items {
			if err := addItem(ctx, q, s.StoreID, order, guest, in.Date, item); err != nil {
				return 0, err
			}
		}
	}
	return order, nil
}

func addItem(ctx context.Context, q *dbgen.Queries, store, order, guest ids.ID, date string, in newItem) error {
	svc, err := q.GetServiceForOrder(ctx, dbgen.GetServiceForOrderParams{ID: in.ServiceID, StoreID: store, DurationMin: in.Duration})
	switch {
	case err != nil:
		return found(err, "ไม่พบบริการ")
	case !svc.Active:
		return platform.Conflict(svc.Name + " ปิดใช้งานอยู่")
	case svc.Price < 0:
		return platform.Conflict(svc.Name + " ไม่มีช่วงเวลาที่เลือก")
	}
	if err := checkTime(in.Start, in.Duration); err != nil {
		return err
	}
	var staff, bed string
	if in.StaffID != 0 {
		if staff, err = checkStaff(ctx, q, store, in.StaffID, in.ServiceID, svc.Name); err != nil {
			return err
		}
	}
	if in.BedID != 0 {
		if bed, err = checkBed(ctx, q, store, in.BedID, svc); err != nil {
			return err
		}
	}
	item, err := q.CreateOrderItem(ctx, dbgen.CreateOrderItemParams{StoreID: store, OrderID: order, GuestID: guest, ServiceID: in.ServiceID,
		DurationMin: in.Duration, Price: svc.Price, Date: date, StartMin: in.Start, Staff: int64(in.StaffID), Bed: int64(in.BedID),
		IsRequest: in.IsRequest && in.StaffID != 0})
	if err != nil {
		return busy(err, staff, bed, in.Start, in.Duration)
	}
	return saveAddons(ctx, q, store, item, svc.GroupID, in.Addons, nil)
}

// สถานะใหม่ → สถานะเดิมที่เปลี่ยนมาได้
var statusFrom = map[string][]string{
	"in_service": {"booked"},
	"completed":  {"in_service"},
	"no_show":    {"booked"},
	"cancelled":  {"booked", "in_service"},
}

func setStatus(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, status, reason string) error {
	o, err := q.LockOrder(ctx, dbgen.LockOrderParams{ID: id, StoreID: s.StoreID})
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !slices.Contains(statusFrom[status], o.Status) {
		return platform.Conflict("เปลี่ยนสถานะไม่ได้ สถานะออเดอร์อาจเปลี่ยนไปแล้ว")
	}
	// งานที่เริ่มแล้วย้ายหมอจากหน้าจอไม่ได้ ไม่ระบุตอนนี้ = ไม่มีใครได้ค่ามือ
	if status == "in_service" {
		if n, err := q.CountUnassigned(ctx, dbgen.CountUnassignedParams{OrderID: id, StoreID: s.StoreID}); err != nil {
			return err
		} else if n > 0 {
			return platform.Conflict("ระบุหมอก่อนเริ่มบริการ")
		}
	}
	live := status != "cancelled" && status != "no_show"
	if !live {
		if paid, err := hasMoney(ctx, q, s.StoreID, id, o.ReceiptNo); err != nil {
			return err
		} else if paid {
			return platform.Conflict("ออเดอร์นี้รับเงินแล้ว คืนเงินก่อนจึงยกเลิกได้")
		}
	}
	if err := q.SetOrderStatus(ctx, dbgen.SetOrderStatusParams{ID: id, StoreID: s.StoreID, Status: status, CancelReason: reason, Actor: s.UserID}); err != nil {
		return err
	}
	if status == "in_service" {
		if err := q.SnapshotCommission(ctx, dbgen.SnapshotCommissionParams{OrderID: id, StoreID: s.StoreID}); err != nil {
			return err
		}
	}
	return q.SetOrderLive(ctx, dbgen.SetOrderLiveParams{OrderID: id, StoreID: s.StoreID, Live: live})
}

// openItem ล็อกออเดอร์แล้วคืนรายการที่ยังแก้ได้
func openItem(ctx context.Context, q *dbgen.Queries, store, order, item ids.ID) (dbgen.LockOrderRow, dbgen.GetOrderItemRow, error) {
	var row dbgen.GetOrderItemRow
	o, err := q.LockOrder(ctx, dbgen.LockOrderParams{ID: order, StoreID: store})
	if err == nil {
		row, err = q.GetOrderItem(ctx, dbgen.GetOrderItemParams{ID: item, OrderID: order, StoreID: store})
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return o, row, platform.ErrNotFound
	case err == nil && (o.Status == "cancelled" || o.Status == "no_show"):
		return o, row, platform.Conflict("ออเดอร์นี้ยกเลิกหรือลูกค้าไม่มา แก้ไม่ได้")
	}
	return o, row, err
}

type move struct {
	Start   int32  `json:"start"`
	StaffID ids.ID `json:"staffId"`
	BedID   ids.ID `json:"bedId"`
	// ไม่ส่งมา = คงเดิม (เปลี่ยนหมอ = ไม่ใช่หมอที่ลูกค้าขอแล้ว)
	IsRequest *bool `json:"isRequest"`
}

func moveItem(ctx context.Context, q *dbgen.Queries, store, order, item ids.ID, in move) error {
	o, old, err := openItem(ctx, q, store, order, item)
	if err != nil {
		return err
	}
	today := platform.Today()
	if o.Date < today {
		return platform.Conflict("คิวของวันที่ผ่านมาแล้วย้ายไม่ได้")
	}
	if err := checkTime(in.Start, old.DurationMin); err != nil {
		return err
	}
	svc, err := q.GetServiceForOrder(ctx, dbgen.GetServiceForOrderParams{ID: old.ServiceID, StoreID: store, DurationMin: old.DurationMin})
	if err != nil {
		return err
	}
	// ตรวจหมอ/เตียงเฉพาะที่เปลี่ยน — คิวเดิมยังย้ายเวลาได้; ชื่อใช้บอกตอนเวลาชน
	var staff, bed string
	changed := int64(in.StaffID) != old.Staff
	if in.StaffID != 0 {
		s, err := q.GetStaffForOrder(ctx, dbgen.GetStaffForOrderParams{ID: in.StaffID, StoreID: store, ServiceID: old.ServiceID})
		if err != nil {
			return found(err, "ไม่พบหมอนวด")
		}
		staff = s.Nickname
		if changed {
			if _, err := checkStaff(ctx, q, store, in.StaffID, old.ServiceID, svc.Name); err != nil {
				return err
			}
		}
		if o.Date == today {
			queue, err := q.ListQueue(ctx, dbgen.ListQueueParams{StoreID: store, WorkDate: today})
			if err != nil {
				return err
			}
			if !slices.Contains(queue, in.StaffID) {
				return platform.Conflict(staff + " ยังไม่เข้างาน")
			}
		}
	}
	if in.BedID != 0 {
		if int64(in.BedID) != old.Bed {
			if bed, err = checkBed(ctx, q, store, in.BedID, svc); err != nil {
				return err
			}
		} else {
			b, err := q.GetBedForOrder(ctx, dbgen.GetBedForOrderParams{ID: in.BedID, StoreID: store})
			if err != nil {
				return err
			}
			bed = "เตียง " + b.Name
		}
	}
	request := old.IsRequest && !changed
	if in.IsRequest != nil {
		request = *in.IsRequest
	}
	err = q.MoveOrderItem(ctx, dbgen.MoveOrderItemParams{ID: item, StoreID: store, StartMin: in.Start, Staff: int64(in.StaffID), Bed: int64(in.BedID),
		IsRequest: request && in.StaffID != 0})
	if err == nil && changed && (o.ReceiptNo != "" || o.Status == "in_service" || o.Status == "completed") {
		// งานที่นับค่ามือแล้วเปลี่ยนหมอ: ค่ามือต้องเป็นของหมอคนใหม่
		err = q.SnapshotCommission(ctx, dbgen.SnapshotCommissionParams{OrderID: order, StoreID: store, OnlyID: int64(item)})
	}
	return busy(err, staff, bed, in.Start, old.DurationMin)
}

func setAddons(ctx context.Context, q *dbgen.Queries, store, order, item ids.ID, picks []pick) error {
	o, old, err := openItem(ctx, q, store, order, item)
	if err != nil {
		return err
	}
	if paid, err := hasMoney(ctx, q, store, order, o.ReceiptNo); err != nil {
		return err
	} else if paid {
		return platform.Conflict("ออเดอร์นี้รับเงินแล้ว คืนเงินก่อนจึงแก้บริการเสริมได้")
	}
	svc, err := q.GetServiceForOrder(ctx, dbgen.GetServiceForOrderParams{ID: old.ServiceID, StoreID: store, DurationMin: old.DurationMin})
	if err != nil {
		return err
	}
	rows, err := q.ListOrderAddons(ctx, dbgen.ListOrderAddonsParams{StoreID: store, FromDate: o.Date, OnlyID: int64(order)})
	if err != nil {
		return err
	}
	kept := map[pick]Addon{}
	for _, a := range rows {
		if a.ItemID == item {
			kept[pick{a.AddonID, a.OptionID}] = Addon{Name: a.Name, Price: a.Price, Commission: a.Commission}
		}
	}
	if err := q.DeleteOrderAddons(ctx, dbgen.DeleteOrderAddonsParams{ItemID: item, StoreID: store}); err != nil {
		return err
	}
	return saveAddons(ctx, q, store, item, svc.GroupID, picks, kept)
}

func orderRoutes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/orders", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		from := r.URL.Query().Get("from")
		if from == "" {
			from = "0001-01-01"
		} else if _, err := time.Parse(time.DateOnly, from); err != nil {
			return nil, platform.Invalid("วันที่ไม่ถูกต้อง")
		}
		// shortcut: โหลดทีเดียวทั้งหมด แบ่งหน้าเมื่อทำเฟส 2
		return load(r.Context(), a.Q, s.StoreID, from, 0)
	})

	a.Handle(mux, "POST /api/v1/orders", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in newOrder
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		var made []Order
		err := a.Write(r.Context(), s, "order", "create", func(q *dbgen.Queries) (ids.ID, any, error) {
			id, err := create(r.Context(), q, s, in)
			if err == nil {
				made, err = load(r.Context(), q, s.StoreID, in.Date, id)
			}
			return id, in, err
		})
		if err != nil {
			return nil, err
		}
		return made[0], nil
	})

	a.Handle(mux, "POST /api/v1/orders/{id}/status", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		id, err := platform.PathID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Status       string `json:"status"`
			CancelReason string `json:"cancelReason"`
		}
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		if statusFrom[in.Status] == nil {
			return nil, platform.Invalid("สถานะไม่ถูกต้อง")
		}
		if in.CancelReason = strings.TrimSpace(in.CancelReason); in.Status != "cancelled" {
			in.CancelReason = ""
		} else if in.CancelReason == "" {
			return nil, platform.Invalid("เลือกเหตุผลที่ยกเลิก")
		}
		return nil, a.Write(r.Context(), s, "order", "status", func(q *dbgen.Queries) (ids.ID, any, error) {
			return id, in, setStatus(r.Context(), q, s, id, in.Status, in.CancelReason)
		})
	})

	// itemRoute: PUT ที่แก้รายการเดียวในออเดอร์
	itemIDs := func(r *http.Request) (order, item ids.ID, err error) {
		if order, err = platform.PathID(r); err == nil {
			if item, err = ids.Parse(r.PathValue("item")); err != nil {
				err = platform.ErrNotFound
			}
		}
		return
	}
	a.Handle(mux, "PUT /api/v1/orders/{id}/items/{item}", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		order, item, err := itemIDs(r)
		if err != nil {
			return nil, err
		}
		var in move
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "order", "move", func(q *dbgen.Queries) (ids.ID, any, error) {
			return order, in, moveItem(r.Context(), q, s.StoreID, order, item, in)
		})
	})
	a.Handle(mux, "PUT /api/v1/orders/{id}/items/{item}/addons", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		order, item, err := itemIDs(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Addons []pick `json:"addons"`
		}
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "order", "addons", func(q *dbgen.Queries) (ids.ID, any, error) {
			return order, in, setAddons(r.Context(), q, s.StoreID, order, item, in.Addons)
		})
	})
}

func Routes(a *platform.App, mux *http.ServeMux) {
	orderRoutes(a, mux)
	attendanceRoutes(a, mux)
	wageRoutes(a, mux)
	paymentRoutes(a, mux)
}

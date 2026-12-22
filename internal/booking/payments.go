package booking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"thaispine/internal/cashier"
	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

type payRequest struct {
	// ยอดค้าง (ไม่รวมทิป) ที่หน้าจอแสดงตอนกดยืนยัน: ไม่ตรง = มีคนรับเงิน/แก้ยอดไปแล้ว (กันรับซ้ำ)
	Remaining int64  `json:"remaining"`
	Tip       int64  `json:"tip"`
	Note      string `json:"note"`
	Payments  []struct {
		Method    string `json:"method"`
		ChannelID ids.ID `json:"channelId"`
		Amount    int64  `json:"amount"`
	} `json:"payments"`
}

var errAmount = platform.Invalid("ยอดรับเงินไม่ตรงกับยอดที่ต้องชำระ")

// hasMoney: ออเดอร์ที่มีเงินรับอยู่ยกเลิกหรือแก้ยอดไม่ได้ ต้องคืนเงินก่อน
func hasMoney(ctx context.Context, q *dbgen.Queries, store, order ids.ID, receiptNo string) (bool, error) {
	paid, err := q.SumPayments(ctx, dbgen.SumPaymentsParams{OrderID: order, StoreID: store})
	return paid > 0 || receiptNo != "", err
}

// payOrder รับเงินทั้งชุดใน transaction เดียว: การชำระ เงินเข้าลิ้นชัก ทิปออก และเลขใบเสร็จเมื่อครบ
func payOrder(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, in payRequest) error {
	o, err := q.LockOrder(ctx, dbgen.LockOrderParams{ID: id, StoreID: s.StoreID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return platform.ErrNotFound
	case err != nil:
		return err
	case o.Status == "cancelled":
		return platform.Conflict("ออเดอร์นี้ยกเลิกแล้ว")
	case o.Status == "no_show":
		return platform.Conflict("ลูกค้าไม่มา ออเดอร์นี้รับเงินไม่ได้")
	case o.ReceiptNo != "":
		return platform.Conflict("ออเดอร์นี้ชำระครบแล้ว")
	}
	shift, err := cashier.Lock(ctx, q, s.StoreID)
	if err != nil {
		return err
	}
	// อ่านยอดหลังได้ล็อกแล้ว จึงเห็นเงินที่คำขอก่อนหน้าเพิ่งบันทึก
	bill, err := q.SumItemPrices(ctx, dbgen.SumItemPricesParams{OrderID: id, StoreID: s.StoreID})
	if err != nil {
		return err
	}
	paid, err := q.SumPayments(ctx, dbgen.SumPaymentsParams{OrderID: id, StoreID: s.StoreID})
	if err != nil {
		return err
	}
	remaining := bill.Total - (paid - o.Tip)
	if in.Remaining != remaining {
		return platform.Conflict("ยอดของออเดอร์เปลี่ยนไปแล้ว ตรวจยอดแล้วลองอีกครั้ง")
	}

	raw, err := q.GetSettings(ctx, s.StoreID)
	if err != nil {
		return err
	}
	var settings struct {
		RequireCardType bool
		PaymentTime     string
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return err
	}

	// จำกัดขนาดและจำนวนแถว ผลรวมจึงล้น int64 ไม่ได้
	if len(in.Payments) > 10 || platform.Money(in.Tip) != nil {
		return errAmount
	}
	var sum, cash int64
	for _, p := range in.Payments {
		if platform.Money(p.Amount) != nil {
			return errAmount
		}
		sum += p.Amount
	}
	due := remaining + in.Tip
	full := sum == due
	if !full && !(in.Tip == 0 && sum > 0 && sum < due) {
		return errAmount
	}

	now := time.Now().In(platform.Bangkok)
	paidAt := now
	// ร้านตั้งให้ลงเวลาชำระตามคิว: ไม่ให้เกินเวลาเริ่มบริการแรก
	if settings.PaymentTime == "booking" {
		start, err := time.ParseInLocation(time.DateOnly, o.Date, platform.Bangkok)
		if err != nil {
			return err
		}
		if start = start.Add(time.Duration(bill.FirstStart) * time.Minute); start.Before(now) {
			paidAt = start
		}
	}

	for _, p := range in.Payments {
		if p.Amount == 0 {
			continue
		}
		switch p.Method {
		case "cash":
			if p.ChannelID != 0 {
				return platform.Invalid("เงินสดไม่มีช่องทางย่อย")
			}
			cash += p.Amount
		case "transfer", "card", "ewallet":
			if err := checkPayChannel(ctx, q, s.StoreID, p.Method, p.ChannelID, settings.RequireCardType); err != nil {
				return err
			}
		default:
			return platform.Invalid("ช่องทางชำระไม่ถูกต้อง")
		}
		err := q.AddPayment(ctx, dbgen.AddPaymentParams{StoreID: s.StoreID, OrderID: id, ShiftID: shift.ID, Method: p.Method,
			Channel: int64(p.ChannelID), Amount: p.Amount, PaidAt: pgtype.Timestamptz{Time: paidAt, Valid: true}, Actor: s.UserID})
		if err != nil {
			return err
		}
	}

	// เงินสดเข้าลิ้นชัก; ทิปจ่ายหมอจากลิ้นชักทันที ไม่ว่าลูกค้าจ่ายทางไหน
	entry := func(kind, category string, amount int64, note string) error {
		if amount == 0 {
			return nil
		}
		return q.AddCashEntry(ctx, dbgen.AddCashEntryParams{StoreID: s.StoreID, ShiftID: shift.ID, Kind: kind, Category: category, Amount: amount, Note: note, Actor: s.UserID})
	}
	if err := entry("order", "บริการ", cash, "#"+o.OrderNo); err != nil {
		return err
	}
	if err := entry("tip", "ทิปหมอ", -in.Tip, "ทิป #"+o.OrderNo); err != nil {
		return err
	}

	note := o.PayNote
	if more := strings.TrimSpace(in.Note); more != "" {
		note = strings.TrimPrefix(note+" · "+more, " · ")
	}
	var receipt string
	if full {
		if err := q.SnapshotCommission(ctx, dbgen.SnapshotCommissionParams{OrderID: id, StoreID: s.StoreID}); err != nil {
			return err
		}
		// ออกเลขท้ายสุด: transaction ล้มเลขก็ไม่หาย ใบเสร็จเรียงต่อกันไม่ข้าม
		year := now.Year() + 543
		n, err := q.NextCounter(ctx, dbgen.NextCounterParams{StoreID: s.StoreID, Key: fmt.Sprintf("receipt:%d", year)})
		if err != nil {
			return err
		}
		receipt = fmt.Sprintf("R%02d%08d", year%100, n)
	}
	return q.SettleOrder(ctx, dbgen.SettleOrderParams{ID: id, StoreID: s.StoreID, Tip: in.Tip, PayNote: note, ReceiptNo: receipt, Actor: s.UserID})
}

func checkPayChannel(ctx context.Context, q *dbgen.Queries, store ids.ID, method string, channel ids.ID, requireCardType bool) error {
	if channel == 0 {
		if method != "card" || !requireCardType {
			return nil
		}
		any, err := q.HasActiveCardChannel(ctx, store)
		if err == nil && any {
			err = platform.Invalid("เลือกประเภทบัตรก่อนรับเงิน")
		}
		return err
	}
	c, err := q.GetPayChannelForPayment(ctx, dbgen.GetPayChannelForPaymentParams{ID: channel, StoreID: store})
	switch {
	case err != nil:
		return found(err, "ไม่พบช่องทางรับเงิน")
	case c.Method != method:
		return platform.Invalid(c.Name + " ไม่ตรงกับวิธีชำระที่เลือก")
	case !c.Active:
		return platform.Conflict(c.Name + " ปิดใช้งานอยู่")
	}
	return nil
}

type refundRequest struct {
	// ยอดรับสุทธิ (รวมทิป) ที่หน้าจอแสดงตอนกดยืนยัน
	Paid   int64  `json:"paid"`
	Reason string `json:"reason"`
}

// refundOrder คืนเงินทั้งออเดอร์: กลับรายการรับเงิน เงินสดและทิปในลิ้นชัก และยกเลิกใบเสร็จ
// ออเดอร์กลับเป็นไม่มีเงินรับ จึงรับใหม่หรือยกเลิกต่อได้
func refundOrder(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, in refundRequest) error {
	if err := platform.Required(&in.Reason, "ใส่เหตุผลที่คืนเงิน"); err != nil {
		return err
	}
	o, err := q.LockOrder(ctx, dbgen.LockOrderParams{ID: id, StoreID: s.StoreID})
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	shift, err := cashier.Lock(ctx, q, s.StoreID)
	if err != nil {
		return err
	}
	paid, err := q.SumPayments(ctx, dbgen.SumPaymentsParams{OrderID: id, StoreID: s.StoreID})
	if err != nil {
		return err
	}
	switch {
	case paid == 0 && o.ReceiptNo == "":
		return platform.Conflict("ออเดอร์นี้ยังไม่ได้รับเงิน")
	case in.Paid != paid:
		return platform.Conflict("ยอดของออเดอร์เปลี่ยนไปแล้ว ตรวจยอดแล้วลองอีกครั้ง")
	}

	rows, err := q.ReversePayments(ctx, dbgen.ReversePaymentsParams{StoreID: s.StoreID, OrderID: id, ShiftID: int64(shift.ID), Actor: int64(s.UserID)})
	if err != nil {
		return err
	}
	var cash int64 // ติดลบ
	for _, p := range rows {
		if p.Method == "cash" {
			cash += p.Amount
		}
	}
	have, err := cashier.Drawer(ctx, q, s.StoreID, shift)
	if err != nil {
		return err
	}
	if have+cash+o.Tip < 0 {
		return platform.Conflict("เงินในลิ้นชักไม่พอคืน นำเงินเข้าก่อน")
	}
	entry := func(kind, category string, amount int64, note string) error {
		if amount == 0 {
			return nil
		}
		return q.AddCashEntry(ctx, dbgen.AddCashEntryParams{StoreID: s.StoreID, ShiftID: shift.ID, Kind: kind, Category: category, Amount: amount, Note: note, Actor: s.UserID})
	}
	if err := entry("refund", "คืนเงิน", cash, "#"+o.OrderNo); err != nil {
		return err
	}
	if err := entry("tip", "ทิปหมอ", o.Tip, "คืนทิป #"+o.OrderNo); err != nil {
		return err
	}
	if err := q.AddRefund(ctx, dbgen.AddRefundParams{StoreID: s.StoreID, OrderID: id, ReceiptNo: o.ReceiptNo, Amount: paid, Reason: in.Reason, Actor: s.UserID}); err != nil {
		return err
	}
	return q.SettleOrder(ctx, dbgen.SettleOrderParams{ID: id, StoreID: s.StoreID, Tip: -o.Tip, PayNote: o.PayNote, ReceiptNo: "", Actor: s.UserID})
}

// moneyRoute: POST ที่เปลี่ยนเงินของออเดอร์ แล้วตอบออเดอร์หลังเปลี่ยน
func moneyRoute[T any](a *platform.App, mux *http.ServeMux, path, action string, access platform.Access, run func(context.Context, *dbgen.Queries, platform.Session, ids.ID, T) error) {
	a.Handle(mux, "POST /api/v1/orders/{id}/"+path, access, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		id, err := platform.PathID(r)
		if err != nil {
			return nil, err
		}
		var in T
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		var after []Order
		err = a.Write(r.Context(), s, "order", action, func(q *dbgen.Queries) (ids.ID, any, error) {
			err := run(r.Context(), q, s, id, in)
			if err == nil {
				after, err = load(r.Context(), q, s.StoreID, "0001-01-01", id)
			}
			return id, in, err
		})
		if err != nil {
			return nil, err
		}
		return after[0], nil
	})
}

func paymentRoutes(a *platform.App, mux *http.ServeMux) {
	moneyRoute(a, mux, "payments", "pay", platform.LoggedIn, payOrder)
	moneyRoute(a, mux, "refund", "refund", platform.Manage, refundOrder)
}

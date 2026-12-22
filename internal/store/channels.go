package store

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

var (
	accountRe  = regexp.MustCompile(`^\d{10,15}$`)
	accountSep = regexp.MustCompile(`[\s-]`)
)

const walkinLocked = "Walk-in เป็นช่องทางประจำร้าน แก้ไขหรือลบไม่ได้"

// editableChannel: ต้องมีอยู่จริงและไม่ใช่ Walk-in
func editableChannel(ctx context.Context, q *dbgen.Queries, store, id ids.ID) (string, error) {
	kind, err := q.GetChannelKind(ctx, dbgen.GetChannelKindParams{ID: id, StoreID: store})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", platform.ErrNotFound
	case err == nil && kind == "walkin":
		return "", platform.Conflict(walkinLocked)
	}
	return kind, err
}

func channels() platform.Resource[dbgen.ListChannelsRow] {
	return platform.Resource[dbgen.ListChannelsRow]{
		Path: "/api/v1/channels", Entity: "channel",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListChannelsRow, error) {
			return q.ListChannels(ctx, store)
		},
		SetID: func(v *dbgen.ListChannelsRow, id ids.ID) { v.ID = id },
		Clean: func(c *dbgen.ListChannelsRow) error {
			if err := platform.Required(&c.Name, "กรอกชื่อช่องทางการจอง"); err != nil {
				return err
			}
			if c.Kind == "walkin" {
				return platform.Invalid("สร้างหรือแก้ช่องทาง Walk-in ไม่ได้")
			}
			if !oneOf(c.Kind, "booking", "agency") {
				return platform.Invalid("เลือกประเภทช่องทาง")
			}
			if c.Kind != "agency" {
				c.Commission, c.PayDay = nil, nil
				return nil
			}
			if c.Commission != nil && (*c.Commission < 0 || *c.Commission > 100) {
				return platform.Invalid("ค่าคอมมิชชันต้องอยู่ระหว่าง 0–100%")
			}
			if c.PayDay != nil && (*c.PayDay < 1 || *c.PayDay > 31) {
				return platform.Invalid("วันที่จ่ายต้องเป็นวันที่ 1–31")
			}
			return nil
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, c *dbgen.ListChannelsRow) (ids.ID, error) {
			return q.CreateChannel(ctx, dbgen.CreateChannelParams{StoreID: s.StoreID, Name: c.Name, Kind: c.Kind, Active: c.Active, Commission: c.Commission, PayDay: c.PayDay, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, c *dbgen.ListChannelsRow) error {
			kind, err := editableChannel(ctx, q, s.StoreID, id)
			if err != nil {
				return err
			}
			if kind != c.Kind {
				return platform.Conflict("เปลี่ยนประเภทช่องทางไม่ได้")
			}
			return platform.Affected(q.UpdateChannel(ctx, dbgen.UpdateChannelParams{ID: id, StoreID: s.StoreID, Name: c.Name, Active: c.Active, Commission: c.Commission, PayDay: c.PayDay, Actor: s.UserID}))
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			if _, err := editableChannel(ctx, q, s.StoreID, id); err != nil {
				return err
			}
			return platform.Affected(q.DeleteChannel(ctx, dbgen.DeleteChannelParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"channels_name_key": "มีช่องทางชื่อนี้แล้ว"},
		DeleteErrs: platform.Constraints{"orders_channel_fk": "มีออเดอร์ใช้ช่องทางนี้อยู่ ลบไม่ได้ — ปิดใช้งานแทน"},
	}
}

func payChannels() platform.Resource[dbgen.ListPayChannelsRow] {
	return platform.Resource[dbgen.ListPayChannelsRow]{
		Path: "/api/v1/pay-channels", Entity: "pay_channel",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListPayChannelsRow, error) {
			return q.ListPayChannels(ctx, store)
		},
		SetID: func(v *dbgen.ListPayChannelsRow, id ids.ID) { v.ID = id },
		Clean: func(p *dbgen.ListPayChannelsRow) error {
			p.Name = strings.TrimSpace(p.Name)
			switch p.Method {
			case "transfer":
				if err := platform.Required(&p.Bank, "เลือกธนาคาร"); err != nil {
					return err
				}
				if err := platform.Required(&p.AccountNo, "กรอกเลขที่บัญชี"); err != nil {
					return err
				}
				if !accountRe.MatchString(accountSep.ReplaceAllString(p.AccountNo, "")) {
					return platform.Invalid("เลขที่บัญชีต้องเป็นตัวเลข 10–15 หลัก")
				}
				if p.Name == "" {
					p.Name = p.Bank
				}
				p.AccountName, p.PromptPay = strings.TrimSpace(p.AccountName), strings.TrimSpace(p.PromptPay)
			case "card", "ewallet":
				if p.Name == "" {
					return platform.Invalid("กรอกชื่อช่องทาง")
				}
				p.Bank, p.AccountName, p.AccountNo, p.PromptPay = "", "", "", ""
			default:
				return platform.Invalid("เลือกประเภทช่องทาง")
			}
			return platform.Image(p.Logo)
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, p *dbgen.ListPayChannelsRow) (ids.ID, error) {
			return q.CreatePayChannel(ctx, dbgen.CreatePayChannelParams{StoreID: s.StoreID, Method: p.Method, Name: p.Name, Active: p.Active, Logo: p.Logo,
				Bank: p.Bank, AccountName: p.AccountName, AccountNo: p.AccountNo, PromptPay: p.PromptPay, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, p *dbgen.ListPayChannelsRow) error {
			method, err := q.GetPayChannelMethod(ctx, dbgen.GetPayChannelMethodParams{ID: id, StoreID: s.StoreID})
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrNotFound
			}
			if err != nil {
				return err
			}
			if method != p.Method {
				return platform.Conflict("เปลี่ยนประเภทช่องทางไม่ได้")
			}
			return platform.Affected(q.UpdatePayChannel(ctx, dbgen.UpdatePayChannelParams{ID: id, StoreID: s.StoreID, Name: p.Name, Active: p.Active, Logo: p.Logo,
				Bank: p.Bank, AccountName: p.AccountName, AccountNo: p.AccountNo, PromptPay: p.PromptPay, Actor: s.UserID}))
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeletePayChannel(ctx, dbgen.DeletePayChannelParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"pay_channels_name_key": "มีช่องทางชื่อนี้แล้ว", "pay_channels_account_key": "มีบัญชีเลขที่นี้แล้ว"},
		DeleteErrs: platform.Constraints{"payments_channel_fk": "มีการรับเงินผ่านช่องทางนี้แล้ว ลบไม่ได้ — ปิดใช้งานแทน"},
	}
}

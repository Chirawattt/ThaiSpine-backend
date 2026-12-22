// Package catalog: กลุ่มบริการ บริการ ช่วงเวลา-ราคา
package catalog

import (
	"context"
	"net/http"
	"strings"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

const maxMinutes = 480

type Variant struct {
	Duration   int32 `json:"duration"`
	Price      int64 `json:"price"`
	Cost       int64 `json:"cost"`
	Commission int64 `json:"commission"`
}

type Service struct {
	ID       ids.ID    `json:"id"`
	GroupID  ids.ID    `json:"groupId"`
	Name     string    `json:"name"`
	Short    string    `json:"short"`
	NameEn   string    `json:"nameEn"`
	Variants []Variant `json:"variants"`
	BedKinds []string  `json:"bedKinds"`
	Active   bool      `json:"active"`
}

func (s *Service) clean() error {
	if err := platform.Required(&s.Name, "ใส่ชื่อบริการ"); err != nil {
		return err
	}
	if s.Short = strings.TrimSpace(s.Short); s.Short == "" {
		s.Short = s.Name
	}
	if s.NameEn = strings.TrimSpace(s.NameEn); s.NameEn == "" {
		s.NameEn = s.Name
	}
	if len(s.BedKinds) == 0 {
		return platform.Invalid("เลือกชนิดเตียงอย่างน้อย 1 อย่าง")
	}
	for _, k := range s.BedKinds {
		if k != "bed" && k != "chair" {
			return platform.Invalid("ชนิดเตียงไม่ถูกต้อง")
		}
	}
	if len(s.Variants) == 0 {
		return platform.Invalid("ใส่ช่วงเวลาและราคาอย่างน้อย 1 ช่วง")
	}
	seen := map[int32]bool{}
	for _, v := range s.Variants {
		switch {
		case v.Duration <= 0 || v.Duration%15 != 0 || v.Duration > maxMinutes:
			return platform.Invalid("เวลาต้องเป็นนาที หาร 15 ลงตัว ไม่เกิน 480")
		case seen[v.Duration]:
			return platform.Invalid("ช่วงเวลาซ้ำกัน")
		case v.Price <= 0:
			return platform.Invalid("ใส่ราคามากกว่า 0")
		case v.Cost < 0 || v.Commission < 0:
			return platform.Invalid("ใส่ตัวเลขตั้งแต่ 0 ขึ้นไป")
		case v.Commission > v.Price:
			return platform.Invalid("ค่ามือมากกว่าราคาไม่ได้")
		}
		seen[v.Duration] = true
	}
	return nil
}

func list(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]Service, error) {
	rows, err := q.ListServices(ctx, store)
	if err != nil {
		return nil, err
	}
	variants, err := q.ListVariants(ctx, store)
	byService := map[ids.ID][]Variant{}
	for _, v := range variants {
		byService[v.ServiceID] = append(byService[v.ServiceID], Variant{v.DurationMin, v.Price, v.Cost, v.Commission})
	}
	out := make([]Service, len(rows))
	for i, r := range rows {
		out[i] = Service{r.ID, r.GroupID, r.Name, r.Short, r.NameEn, byService[r.ID], r.BedKinds, r.Active}
	}
	return out, err
}

// saveVariants จับคู่ด้วยระยะเวลา: ช่วงที่ยังอยู่ใช้ id เดิม (ค่ามือ/ออเดอร์อ้างอิง)
func saveVariants(ctx context.Context, q *dbgen.Queries, store, id ids.ID, variants []Variant) error {
	keep := make([]int32, len(variants))
	for i, v := range variants {
		keep[i] = v.Duration
		err := q.UpsertVariant(ctx, dbgen.UpsertVariantParams{StoreID: store, ServiceID: id, DurationMin: v.Duration, Price: v.Price, Cost: v.Cost, Commission: v.Commission})
		if err != nil {
			return err
		}
	}
	return q.DeleteOtherVariants(ctx, dbgen.DeleteOtherVariantsParams{ServiceID: id, StoreID: store, Durations: keep})
}

// order = เรียงลำดับตามรายการ id ที่ส่งมา
func order(a *platform.App, mux *http.ServeMux, path, entity string, set func(ctx context.Context, q *dbgen.Queries, store, id ids.ID, pos int32) error) {
	a.Handle(mux, "PUT "+path, platform.Manage, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var req struct {
			IDs []ids.ID `json:"ids"`
		}
		if err := platform.Decode(r, &req); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, entity, "reorder", func(q *dbgen.Queries) (ids.ID, any, error) {
			for i, id := range req.IDs {
				if err := set(r.Context(), q, s.StoreID, id, int32(i+1)); err != nil {
					return 0, nil, err
				}
			}
			return s.StoreID, req.IDs, nil
		})
	})
}

func Routes(a *platform.App, mux *http.ServeMux) {
	platform.Resource[dbgen.ListServiceGroupsRow]{
		Path: "/api/v1/service-groups", Entity: "service_group",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListServiceGroupsRow, error) {
			return q.ListServiceGroups(ctx, store)
		},
		SetID: func(v *dbgen.ListServiceGroupsRow, id ids.ID) { v.ID = id },
		Clean: func(g *dbgen.ListServiceGroupsRow) error {
			return platform.Required(&g.Name, "ใส่ชื่อกลุ่ม")
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, g *dbgen.ListServiceGroupsRow) (ids.ID, error) {
			return q.CreateServiceGroup(ctx, dbgen.CreateServiceGroupParams{StoreID: s.StoreID, Name: g.Name, Active: g.Active, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, g *dbgen.ListServiceGroupsRow) error {
			return platform.Affected(q.UpdateServiceGroup(ctx, dbgen.UpdateServiceGroupParams{ID: id, StoreID: s.StoreID, Name: g.Name, Active: g.Active, Actor: s.UserID}))
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteServiceGroup(ctx, dbgen.DeleteServiceGroupParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"service_groups_name_key": "มีกลุ่มชื่อนี้แล้ว"},
		DeleteErrs: platform.Constraints{"services_group_fk": "กลุ่มนี้ยังมีบริการอยู่ ย้ายหรือลบบริการก่อน"},
	}.Register(a, mux)

	platform.Resource[Service]{
		Path: "/api/v1/services", Entity: "service",
		List:  list,
		SetID: func(v *Service, id ids.ID) { v.ID = id },
		Clean: (*Service).clean,
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, v *Service) (ids.ID, error) {
			id, err := q.CreateService(ctx, dbgen.CreateServiceParams{StoreID: s.StoreID, GroupID: v.GroupID, Name: v.Name, Short: v.Short, NameEn: v.NameEn, BedKinds: v.BedKinds, Active: v.Active, Actor: s.UserID})
			if err != nil {
				return 0, err
			}
			return id, saveVariants(ctx, q, s.StoreID, id, v.Variants)
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, v *Service) error {
			err := platform.Affected(q.UpdateService(ctx, dbgen.UpdateServiceParams{ID: id, StoreID: s.StoreID, GroupID: v.GroupID, Name: v.Name, Short: v.Short, NameEn: v.NameEn, BedKinds: v.BedKinds, Active: v.Active, Actor: s.UserID}))
			if err != nil {
				return err
			}
			if err := saveVariants(ctx, q, s.StoreID, id, v.Variants); err != nil {
				return err
			}
			return platform.CheckBookings(ctx, q, s.StoreID)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteService(ctx, dbgen.DeleteServiceParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"services_group_fk": "เลือกกลุ่ม", "order_items_variant_fk": "มีออเดอร์ใช้ช่วงเวลาที่ลบอยู่ ลบไม่ได้ — ปิดใช้งานบริการแทน"},
		DeleteErrs: platform.Constraints{"order_items_variant_fk": "มีออเดอร์ใช้บริการนี้แล้ว ลบไม่ได้ — ปิดใช้งานแทน"},
	}.Register(a, mux)

	addonRoutes(a, mux)

	order(a, mux, "/api/v1/service-groups/order", "service_group", func(ctx context.Context, q *dbgen.Queries, store, id ids.ID, pos int32) error {
		return q.SortServiceGroup(ctx, dbgen.SortServiceGroupParams{ID: id, StoreID: store, Sort: pos})
	})
	order(a, mux, "/api/v1/services/order", "service", func(ctx context.Context, q *dbgen.Queries, store, id ids.ID, pos int32) error {
		return q.SortService(ctx, dbgen.SortServiceParams{ID: id, StoreID: store, Sort: pos})
	})
}

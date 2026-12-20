package catalog

import (
	"context"
	"net/http"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

type Option struct {
	// ID ว่างหรือเป็นรหัสชั่วคราวของหน้าจอ = ตัวเลือกใหม่
	ID         string `json:"id"`
	Name       string `json:"name"`
	Price      int64  `json:"price"`
	Commission int64  `json:"commission"`
}

type Addon struct {
	ID       ids.ID   `json:"id"`
	Name     string   `json:"name"`
	GroupIDs []ids.ID `json:"groupIds"`
	Options  []Option `json:"options"`
	Active   bool     `json:"active"`
}

func (a *Addon) clean() error {
	if err := platform.Required(&a.Name, "ใส่ชื่อบริการเสริม"); err != nil {
		return err
	}
	if len(a.GroupIDs) == 0 {
		return platform.Invalid("เลือกอย่างน้อย 1 กลุ่ม ไม่งั้นไม่มีบริการไหนขายพ่วงได้")
	}
	if len(a.Options) == 0 {
		return platform.Invalid("ใส่ตัวเลือกอย่างน้อย 1 อย่าง")
	}
	for i := range a.Options {
		o := &a.Options[i]
		if err := platform.Required(&o.Name, "ใส่ชื่อตัวเลือก"); err != nil {
			return err
		}
		if o.Price < 0 || o.Commission < 0 {
			return platform.Invalid("ใส่ตัวเลขตั้งแต่ 0 ขึ้นไป")
		}
	}
	return nil
}

func listAddons(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]Addon, error) {
	rows, err := q.ListAddons(ctx, store)
	if err != nil {
		return nil, err
	}
	options, err := q.ListAddonOptions(ctx, store)
	if err != nil {
		return nil, err
	}
	groups, err := q.ListAddonGroups(ctx, store)
	out := make([]Addon, len(rows))
	index := map[ids.ID]*Addon{}
	for i, r := range rows {
		out[i] = Addon{ID: r.ID, Name: r.Name, Active: r.Active, GroupIDs: []ids.ID{}, Options: []Option{}}
		index[r.ID] = &out[i]
	}
	for _, o := range options {
		a := index[o.AddonID]
		a.Options = append(a.Options, Option{o.ID.String(), o.Name, o.Price, o.Commission})
	}
	for _, g := range groups {
		a := index[g.AddonID]
		a.GroupIDs = append(a.GroupIDs, g.GroupID)
	}
	return out, err
}

// saveAddonParts บันทึกตัวเลือกและกลุ่ม แล้วเขียน id จริงกลับลง v
func saveAddonParts(ctx context.Context, q *dbgen.Queries, store, id ids.ID, v *Addon) error {
	keep := []int64{}
	for i := range v.Options {
		o := &v.Options[i]
		sort := int32(i + 1)
		optionID, err := ids.Parse(o.ID)
		var updated int64
		if err == nil {
			updated, err = q.UpdateAddonOption(ctx, dbgen.UpdateAddonOptionParams{ID: optionID, AddonID: id, StoreID: store, Name: o.Name, Price: o.Price, Commission: o.Commission, Sort: sort})
			if err != nil {
				return err
			}
		}
		if updated == 0 {
			optionID, err = q.CreateAddonOption(ctx, dbgen.CreateAddonOptionParams{StoreID: store, AddonID: id, Name: o.Name, Price: o.Price, Commission: o.Commission, Sort: sort})
			if err != nil {
				return err
			}
			o.ID = optionID.String()
		}
		keep = append(keep, int64(optionID))
	}
	if err := q.DeleteOtherAddonOptions(ctx, dbgen.DeleteOtherAddonOptionsParams{AddonID: id, StoreID: store, Keep: keep}); err != nil {
		return err
	}
	if err := q.DeleteAddonGroups(ctx, dbgen.DeleteAddonGroupsParams{AddonID: id, StoreID: store}); err != nil {
		return err
	}
	for _, g := range v.GroupIDs {
		if err := q.AddAddonGroup(ctx, dbgen.AddAddonGroupParams{StoreID: store, AddonID: id, GroupID: g}); err != nil {
			return err
		}
	}
	return nil
}

func addonRoutes(a *platform.App, mux *http.ServeMux) {
	platform.Resource[Addon]{
		Path: "/api/v1/addons", Entity: "addon",
		List:  listAddons,
		SetID: func(v *Addon, id ids.ID) { v.ID = id },
		Clean: (*Addon).clean,
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, v *Addon) (ids.ID, error) {
			id, err := q.CreateAddon(ctx, dbgen.CreateAddonParams{StoreID: s.StoreID, Name: v.Name, Active: v.Active, Actor: s.UserID})
			if err != nil {
				return 0, err
			}
			return id, saveAddonParts(ctx, q, s.StoreID, id, v)
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, v *Addon) error {
			if err := platform.Affected(q.UpdateAddon(ctx, dbgen.UpdateAddonParams{ID: id, StoreID: s.StoreID, Name: v.Name, Active: v.Active, Actor: s.UserID})); err != nil {
				return err
			}
			return saveAddonParts(ctx, q, s.StoreID, id, v)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteAddon(ctx, dbgen.DeleteAddonParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs: platform.Constraints{"addon_groups_group_fk": "ไม่พบกลุ่มบริการที่เลือก"},
	}.Register(a, mux)
}

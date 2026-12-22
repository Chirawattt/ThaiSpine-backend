// Package resource: ชั้น ห้อง เตียง
package resource

import (
	"context"
	"net/http"
	"regexp"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

var colorRe = regexp.MustCompile(`^(#[0-9a-fA-F]{6})?$`)

func Routes(a *platform.App, mux *http.ServeMux) {
	platform.Resource[dbgen.ListFloorsRow]{
		Path: "/api/v1/floors", Entity: "floor",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListFloorsRow, error) {
			return q.ListFloors(ctx, store)
		},
		SetID: func(v *dbgen.ListFloorsRow, id ids.ID) { v.ID = id },
		Clean: func(f *dbgen.ListFloorsRow) error {
			return platform.Required(&f.Name, "กรอกชื่อชั้น")
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, f *dbgen.ListFloorsRow) (ids.ID, error) {
			return q.CreateFloor(ctx, dbgen.CreateFloorParams{StoreID: s.StoreID, Name: f.Name, Active: f.Active, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, f *dbgen.ListFloorsRow) error {
			if err := platform.Affected(q.UpdateFloor(ctx, dbgen.UpdateFloorParams{ID: id, StoreID: s.StoreID, Name: f.Name, Active: f.Active, Actor: s.UserID})); err != nil {
				return err
			}
			return platform.CheckBookings(ctx, q, s.StoreID)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteFloor(ctx, dbgen.DeleteFloorParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"floors_name_key": "มีชั้นชื่อนี้แล้ว"},
		DeleteErrs: platform.Constraints{"rooms_floor_fk": "ยังมีห้องในชั้นนี้ ลบหรือย้ายห้องก่อน"},
	}.Register(a, mux)

	platform.Resource[dbgen.ListRoomsRow]{
		Path: "/api/v1/rooms", Entity: "room",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListRoomsRow, error) {
			return q.ListRooms(ctx, store)
		},
		SetID: func(v *dbgen.ListRoomsRow, id ids.ID) { v.ID = id },
		Clean: func(r *dbgen.ListRoomsRow) error {
			if err := platform.Required(&r.Name, "กรอกชื่อห้อง"); err != nil {
				return err
			}
			if !colorRe.MatchString(r.Color) {
				return platform.Invalid("สีห้องไม่ถูกต้อง")
			}
			return platform.Required(&r.Code, "กรอกรหัสย่อห้อง")
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, r *dbgen.ListRoomsRow) (ids.ID, error) {
			return q.CreateRoom(ctx, dbgen.CreateRoomParams{StoreID: s.StoreID, FloorID: r.FloorID, Name: r.Name, Code: r.Code, Color: r.Color, Private: r.Private, Active: r.Active, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, r *dbgen.ListRoomsRow) error {
			if err := platform.Affected(q.UpdateRoom(ctx, dbgen.UpdateRoomParams{ID: id, StoreID: s.StoreID, FloorID: r.FloorID, Name: r.Name, Code: r.Code, Color: r.Color, Private: r.Private, Active: r.Active, Actor: s.UserID})); err != nil {
				return err
			}
			return platform.CheckBookings(ctx, q, s.StoreID)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteRoom(ctx, dbgen.DeleteRoomParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"rooms_floor_fk": "เลือกชั้น", "rooms_name_key": "ชั้นนี้มีห้องชื่อนี้แล้ว", "rooms_code_key": "รหัสย่อห้องนี้ถูกใช้แล้ว"},
		DeleteErrs: platform.Constraints{"beds_room_fk": "ยังมีเตียงในห้องนี้ ลบหรือย้ายเตียงก่อน"},
	}.Register(a, mux)

	platform.Resource[dbgen.ListBedsRow]{
		Path: "/api/v1/beds", Entity: "bed",
		List: func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]dbgen.ListBedsRow, error) {
			return q.ListBeds(ctx, store)
		},
		SetID: func(v *dbgen.ListBedsRow, id ids.ID) { v.ID = id },
		Clean: func(b *dbgen.ListBedsRow) error {
			if err := platform.Required(&b.Name, "กรอกชื่อเตียง"); err != nil {
				return err
			}
			if b.Kind != "bed" && b.Kind != "chair" {
				return platform.Invalid("เลือกชนิดเตียง")
			}
			return platform.Required(&b.Code, "กรอกรหัสย่อเตียง")
		},
		Create: func(ctx context.Context, q *dbgen.Queries, s platform.Session, b *dbgen.ListBedsRow) (ids.ID, error) {
			return q.CreateBed(ctx, dbgen.CreateBedParams{StoreID: s.StoreID, RoomID: b.RoomID, Name: b.Name, Code: b.Code, Kind: b.Kind, Active: b.Active, Actor: s.UserID})
		},
		Update: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID, b *dbgen.ListBedsRow) error {
			if err := platform.Affected(q.UpdateBed(ctx, dbgen.UpdateBedParams{ID: id, StoreID: s.StoreID, RoomID: b.RoomID, Name: b.Name, Code: b.Code, Kind: b.Kind, Active: b.Active, Actor: s.UserID})); err != nil {
				return err
			}
			return platform.CheckBookings(ctx, q, s.StoreID)
		},
		Delete: func(ctx context.Context, q *dbgen.Queries, s platform.Session, id ids.ID) error {
			return platform.Affected(q.DeleteBed(ctx, dbgen.DeleteBedParams{ID: id, StoreID: s.StoreID}))
		},
		SaveErrs:   platform.Constraints{"beds_room_fk": "เลือกห้อง", "beds_name_key": "มีเตียงชื่อนี้แล้ว", "beds_code_key": "รหัสย่อเตียงนี้ถูกใช้แล้ว"},
		DeleteErrs: platform.Constraints{"order_items_bed_fk": "เตียงนี้เคยมีออเดอร์แล้ว ลบไม่ได้ — ปิดใช้งานแทน"},
	}.Register(a, mux)
}

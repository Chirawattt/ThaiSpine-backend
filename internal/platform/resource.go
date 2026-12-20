package platform

import (
	"context"
	"net/http"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform/ids"
)

// Resource = ข้อมูลหลักแบบ list / สร้าง / แก้ / ลบ (อ่านได้ทุกคน; แก้ได้ตาม Writers; Delete nil = ลบไม่ได้)
type Resource[T any] struct {
	Path, Entity string
	Writers      Access // ไม่ระบุ = Manage
	List         func(ctx context.Context, q *dbgen.Queries, store ids.ID) ([]T, error)
	// Clean ตัดช่องว่างและตรวจข้อมูลก่อนบันทึก
	Clean                func(v *T) error
	Create               func(ctx context.Context, q *dbgen.Queries, s Session, v *T) (ids.ID, error)
	Update               func(ctx context.Context, q *dbgen.Queries, s Session, id ids.ID, v *T) error
	Delete               func(ctx context.Context, q *dbgen.Queries, s Session, id ids.ID) error
	SetID                func(v *T, id ids.ID)
	SaveErrs, DeleteErrs Constraints
}

func (res Resource[T]) Register(a *App, mux *http.ServeMux) {
	a.Handle(mux, "GET "+res.Path, LoggedIn, func(_ http.ResponseWriter, r *http.Request, s Session) (any, error) {
		return res.List(r.Context(), a.Q, s.StoreID)
	})

	save := func(r *http.Request, s Session, action string, id ids.ID) (any, error) {
		var v T
		if err := Decode(r, &v); err != nil {
			return nil, err
		}
		if err := res.Clean(&v); err != nil {
			return nil, err
		}
		err := a.Write(r.Context(), s, res.Entity, action, func(q *dbgen.Queries) (ids.ID, any, error) {
			var err error
			if action == "create" {
				id, err = res.Create(r.Context(), q, s, &v)
			} else {
				err = res.Update(r.Context(), q, s, id, &v)
			}
			res.SetID(&v, id)
			return id, v, err
		})
		if err != nil {
			return nil, res.SaveErrs.Translate(err)
		}
		return v, nil
	}
	// Public เป็นค่า 0 — กันเปิดให้คนไม่ล็อกอินแก้ได้เพราะลืมตั้ง
	writers := res.Writers
	if writers == Public {
		writers = Manage
	}
	a.Handle(mux, "POST "+res.Path, writers, func(_ http.ResponseWriter, r *http.Request, s Session) (any, error) {
		return save(r, s, "create", 0)
	})
	a.Handle(mux, "PUT "+res.Path+"/{id}", writers, func(_ http.ResponseWriter, r *http.Request, s Session) (any, error) {
		id, err := PathID(r)
		if err != nil {
			return nil, err
		}
		return save(r, s, "update", id)
	})
	if res.Delete == nil {
		return
	}
	a.Handle(mux, "DELETE "+res.Path+"/{id}", writers, func(_ http.ResponseWriter, r *http.Request, s Session) (any, error) {
		id, err := PathID(r)
		if err != nil {
			return nil, err
		}
		err = a.Write(r.Context(), s, res.Entity, "delete", func(q *dbgen.Queries) (ids.ID, any, error) {
			return id, nil, res.Delete(r.Context(), q, s, id)
		})
		return nil, res.DeleteErrs.Translate(err)
	})
}

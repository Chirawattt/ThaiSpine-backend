package booking

import (
	"net/http"

	"thaispine/internal/dbgen"
	"thaispine/internal/platform"
	"thaispine/internal/platform/ids"
)

// ลำดับใน IDs = ลำดับคิว; คนที่ไม่อยู่ = ยังไม่เข้างาน/เลิกงาน
type queue struct {
	IDs []ids.ID `json:"ids"`
}

// เริ่ม/เลิกงานสั่งทีละคน: เครื่องที่ข้อมูลเก่าจึงเผลอเลิกงานคนที่เครื่องอื่นเพิ่งเริ่มไม่ได้
func attendanceRoutes(a *platform.App, mux *http.ServeMux) {
	a.Handle(mux, "GET /api/v1/attendance", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		list, err := a.Q.ListQueue(r.Context(), dbgen.ListQueueParams{StoreID: s.StoreID, WorkDate: platform.Today()})
		return queue{list}, err
	})

	a.Handle(mux, "POST /api/v1/attendance", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in struct {
			StaffID ids.ID `json:"staffId"`
		}
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "attendance", "start", func(q *dbgen.Queries) (ids.ID, any, error) {
			staff, err := q.GetStaffForOrder(r.Context(), dbgen.GetStaffForOrderParams{ID: in.StaffID, StoreID: s.StoreID})
			if err != nil {
				return 0, nil, found(err, "ไม่พบหมอนวด")
			}
			if !staff.Active {
				return 0, nil, platform.Conflict(staff.Nickname + " พักงานหรือเลิกจ้างแล้ว")
			}
			return in.StaffID, nil, q.StartWork(r.Context(), dbgen.StartWorkParams{StoreID: s.StoreID, StaffID: in.StaffID, WorkDate: platform.Today(), Actor: int64(s.UserID)})
		})
	})

	a.Handle(mux, "DELETE /api/v1/attendance/{id}", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		id, err := platform.PathID(r)
		if err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "attendance", "end", func(q *dbgen.Queries) (ids.ID, any, error) {
			return id, nil, q.EndWork(r.Context(), dbgen.EndWorkParams{StoreID: s.StoreID, StaffID: id, WorkDate: platform.Today(), Actor: int64(s.UserID)})
		})
	})

	// เรียงคิวใหม่ — ไม่เริ่ม/เลิกงานให้ใคร
	a.Handle(mux, "PUT /api/v1/attendance", platform.LoggedIn, func(_ http.ResponseWriter, r *http.Request, s platform.Session) (any, error) {
		var in queue
		if err := platform.Decode(r, &in); err != nil {
			return nil, err
		}
		return nil, a.Write(r.Context(), s, "attendance", "reorder", func(q *dbgen.Queries) (ids.ID, any, error) {
			for i, id := range in.IDs {
				if err := q.SetQueuePos(r.Context(), dbgen.SetQueuePosParams{StoreID: s.StoreID, StaffID: id, WorkDate: platform.Today(), QueuePos: int32(i + 1)}); err != nil {
					return 0, nil, err
				}
			}
			return s.StoreID, in, nil
		})
	})
}

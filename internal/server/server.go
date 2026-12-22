// Package server ประกอบ route ของทุกโมดูล
package server

import (
	"net/http"

	"thaispine/internal/booking"
	"thaispine/internal/cashier"
	"thaispine/internal/catalog"
	"thaispine/internal/customer"
	"thaispine/internal/identity"
	"thaispine/internal/platform"
	"thaispine/internal/resource"
	"thaispine/internal/staff"
	"thaispine/internal/store"
)

func New(a *platform.App) http.Handler {
	mux := http.NewServeMux()
	a.Handle(mux, "GET /healthz", platform.Public, func(_ http.ResponseWriter, r *http.Request, _ platform.Session) (any, error) {
		return map[string]string{"status": "ok"}, a.Pool.Ping(r.Context())
	})
	identity.Routes(a, mux)
	store.Routes(a, mux)
	resource.Routes(a, mux)
	catalog.Routes(a, mux)
	staff.Routes(a, mux)
	customer.Routes(a, mux)
	booking.Routes(a, mux)
	cashier.Routes(a, mux)
	return http.NewCrossOriginProtection().Handler(mux)
}

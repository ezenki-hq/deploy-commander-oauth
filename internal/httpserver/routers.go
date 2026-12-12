package httpserver

import "net/http"

type Handlers struct {
	Manager   http.Handler
	Extension http.Handler
	Public    http.Handler
}

func NewRouters(ports Ports, h Handlers) (manager, extension, public *http.ServeMux, err error) {
	if err = ports.Validate(); err != nil {
		return
	}
	manager = http.NewServeMux()
	extension = http.NewServeMux()
	public = http.NewServeMux()
	manager.Handle("GET /healthz", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.Manager == nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		if ready, ok := h.Manager.(interface{ Ready() bool }); ok && !ready.Ready() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, reserved := range []string{"/api/v1/oauth", "/oauth/callback", "/commander/extensions"} {
		manager.Handle(reserved, http.NotFoundHandler())
		manager.Handle(reserved+"/", http.NotFoundHandler())
	}
	if h.Manager != nil {
		manager.Handle("/", h.Manager)
	}
	if h.Extension != nil {
		extension.Handle("POST /commander/extensions/oauth", h.Extension)
	}
	if h.Public != nil {
		public.Handle("GET /oauth/callback", h.Public)
		public.Handle("/oauth/callback/start/", h.Public)
		public.Handle("/oauth/callback/return/", h.Public)
	}
	return
}

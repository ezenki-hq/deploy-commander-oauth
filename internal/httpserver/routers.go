package httpserver

import (
	"net/http"
	"strings"
)

type Handlers struct {
	Manager    http.Handler
	Management http.Handler
	Extension  http.Handler
	Public     http.Handler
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
	for _, reserved := range []string{"/oauth/callback", "/commander/extensions"} {
		manager.Handle(reserved, http.NotFoundHandler())
		manager.Handle(reserved+"/", http.NotFoundHandler())
	}
	management := h.Management
	if management == nil {
		management = http.NotFoundHandler()
	}
	manager.Handle("/api/v1/oauth", management)
	manager.Handle("/api/v1/oauth/", management)
	if h.Manager != nil {
		manager.Handle("/", rejectEncodedPrivateNamespaces(h.Manager))
	}
	if h.Extension != nil {
		extension.Handle("/commander/extensions/oauth", h.Extension)
	}
	if h.Public != nil {
		public.Handle("/oauth/callback", h.Public)
		public.Handle("/oauth/callback/start/", h.Public)
		public.Handle("/oauth/callback/return/", h.Public)
	}
	return
}

func rejectEncodedPrivateNamespaces(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escaped := strings.ToLower(r.URL.EscapedPath())
		for _, namespace := range []string{"/api/v1/oauth", "/commander/extensions", "/oauth/callback"} {
			if strings.Contains(escaped, "%2f") && strings.HasPrefix(strings.ToLower(r.URL.Path), namespace) {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

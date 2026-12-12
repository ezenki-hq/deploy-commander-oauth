package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutersKeepManagerExtensionAndPublicPathsSeparate(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	manager, extension, public, err := NewRouters(DefaultPorts(), Handlers{Manager: h, Extension: h, Public: h})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		mux  http.Handler
		path string
		want int
	}{{manager, "/commander/extensions/oauth", 404}, {manager, "/oauth/callback", 404}, {extension, "/api/v1/oauth/config", 404}, {extension, "/oauth/callback/start/x", 404}, {public, "/commander/extensions/oauth", 404}, {public, "/api/v1/oauth/authorizations", 404}, {public, "/oauth/callback/start/x", 200}, {extension, "/commander/extensions/oauth", 200}}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.path == "/commander/extensions/oauth" {
			req.Method = "POST"
		}
		res := httptest.NewRecorder()
		tc.mux.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("%s %s: got %d want %d", req.Method, tc.path, res.Code, tc.want)
		}
	}
}
func TestPortsMustBeDistinctValidPorts(t *testing.T) {
	p := DefaultPorts()
	p.Callback = p.Manager
	if p.Validate() == nil {
		t.Fatal("accepted duplicate port")
	}
	p = Ports{Manager: 1, Extension: 2, Callback: 65536}
	if p.Validate() == nil {
		t.Fatal("accepted invalid port")
	}
}

func TestThreeLiveListenersDoNotShareRoutes(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	manager, extension, public, err := NewRouters(DefaultPorts(), Handlers{Manager: h, Extension: h, Public: h})
	if err != nil {
		t.Fatal(err)
	}
	servers := []*httptest.Server{httptest.NewServer(manager), httptest.NewServer(extension), httptest.NewServer(public)}
	defer func() {
		for _, s := range servers {
			s.Close()
		}
	}()
	paths := []string{
		"/",
		"/api/v1/oauth/config",
		"/commander/extensions/oauth",
		"/commander/extensions/oauth/extra",
		"/commander/extensions%2Foauth",
		"/oauth/callback",
		"/oauth/callback/start/test",
		"/oauth/callback/return/test",
		"/oauth/callback/return/a%2Fb",
	}
	for listener, server := range servers {
		for _, path := range paths {
			method := http.MethodGet
			if path == "/commander/extensions/oauth" {
				method = http.MethodPost
			}
			req, _ := http.NewRequest(method, server.URL+path, nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			expected := 404
			if (listener == 0 && path == "/") || (listener == 1 && path == "/commander/extensions/oauth") || (listener == 2 && (path == "/oauth/callback" || path == "/oauth/callback/start/test" || path == "/oauth/callback/return/test" || path == "/oauth/callback/return/a%2Fb")) {
				expected = 200
			}
			res.Body.Close()
			if res.StatusCode != expected {
				t.Errorf("listener %d %s %s = %d want %d", listener, method, path, res.StatusCode, expected)
			}
		}
	}
}

func TestListenerWrongMethodsReturnNotFound(t *testing.T) {
	manager := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	_, extension, public, err := NewRouters(DefaultPorts(), Handlers{Manager: manager, Extension: &ExtensionHandler{}, Public: &PublicHandler{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		server       http.Handler
		method, path string
	}{
		{extension, http.MethodGet, "/commander/extensions/oauth"},
		{extension, http.MethodGet, "/commander/extensions/oauth/"},
		{public, http.MethodPost, "/oauth/callback"},
		{public, http.MethodPost, "/oauth/callback/start/example"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(item.method, item.path, nil)
		item.server.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s returned %d", item.method, item.path, w.Code)
		}
	}
}

package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicCallbackRejectsMalformedOAuthQueriesBeforeStateLookup(t *testing.T) {
	h := &PublicHandler{}
	for _, query := range []string{
		"code=code",
		"state=one&state=two&code=code",
		"state=one&code=code&error=denied",
		"state=one&code=code&extra=x",
		"state=one&error=denied&iss=https%3A%2F%2Fissuer.example&iss=https%3A%2F%2Fother.example",
	} {
		t.Run(query, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/oauth/callback/return/v1-binding?"+query, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400", w.Code)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("missing browser response privacy headers")
			}
		})
	}
}

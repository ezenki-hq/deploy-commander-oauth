package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestCompletionPageShowsOnlySanitizedResultAndDoesNotRedirect(t *testing.T) {
	w := httptest.NewRecorder()
	completionPage(w, "Authorization complete", http.StatusOK, "attempt-id")
	if w.Code != http.StatusOK || w.Header().Get("Location") != "" {
		t.Fatalf("completion response status=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	if w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("completion headers=%v", w.Header())
	}
	for _, forbidden := range []string{"access-token-secret", "refresh-token-secret", "raw-state"} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Fatalf("completion page leaked %q", forbidden)
		}
	}
	if !strings.Contains(w.Body.String(), "history.replaceState") || !strings.Contains(w.Body.String(), "attempt-id") {
		t.Fatalf("completion page missing sanitized result: %s", w.Body.String())
	}
}

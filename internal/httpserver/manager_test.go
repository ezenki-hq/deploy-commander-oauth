package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/commander"
)

type fakeInspector struct {
	identity commander.InspectedManagerToken
	err      error
}

func TestManagerRootServesEmbeddedIndexWithoutRedirect(t *testing.T) {
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "index.html"), []byte("manager ui"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := NewManagerHandler(nil, nil, "https://oauth.example.test/oauth/callback")
	h.Static = http.FileServer(http.Dir(assets))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "manager ui" {
		t.Fatalf("root response %d: %q", w.Code, w.Body.String())
	}
}

func (f fakeInspector) InspectManagerToken(context.Context, string) (commander.InspectedManagerToken, error) {
	return f.identity, f.err
}

func TestManagerAPIRequiresInspectedBearerAndHumanMapping(t *testing.T) {
	for _, tc := range []struct {
		name, authorization string
		status              int
		inspectionError     error
	}{{"missing bearer", "", 401, nil}, {"invalid bearer", "Bearer bad", 401, commander.ErrInvalidManagerToken}, {"unsupported identity mapping", "Bearer token", 503, commander.ErrIdentityMappingUnsupported}} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewManagerHandler(nil, fakeInspector{err: tc.inspectionError}, "https://oauth.example.test/oauth/callback")
			r := httptest.NewRequest(http.MethodGet, "/api/v1/oauth/config", nil)
			r.Header.Set("Authorization", tc.authorization)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
		})
	}
	valid := NewManagerHandler(nil, fakeInspector{identity: commander.InspectedManagerToken{ManagerID: "manager", UserID: "human"}}, "https://oauth.example.test/oauth/callback")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/oauth/config", nil)
	r.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	valid.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != `{"callback_base_url":"https://oauth.example.test/oauth/callback"}`+"\n" {
		t.Fatalf("config response %d %s", w.Code, w.Body.String())
	}
}

func TestManagerHandlerDoesNotTreatAPIOrOAuthPathsAsStatic(t *testing.T) {
	h := NewManagerHandler(nil, fakeInspector{identity: commander.InspectedManagerToken{ManagerID: "manager", UserID: "human"}}, "https://oauth.example.test/oauth/callback")
	for _, path := range []string{"/api/v1/oauth/unknown", "/oauth/callback", "/oauth/callback/start/not-a-token", "/commander/extensions/oauth", "/missing-static-asset.js"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s returned %d", path, w.Code)
		}
	}
}

package commander

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInspectManagerTokenRequiresVerifiedSubjectMapping(t *testing.T) {
	var gotPath, gotToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var body struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		gotToken = body.Token
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"manager_id":"manager-1","username":"oauth","subject":"user-1","expires_at":"2030-01-01T00:00:00Z"}`))
	}))
	defer server.Close()

	i := ManagerTokenInspector{APIURL: server.URL + "/api/v1", ManagerID: "manager-1"}
	if _, err := i.InspectManagerToken(context.Background(), "signed-bearer"); err != ErrIdentityMappingUnsupported {
		t.Fatalf("mapping result: %v", err)
	}
	if gotPath != "/api/v1/auth/inspect" || gotToken != "signed-bearer" {
		t.Fatalf("inspection request: %q %q", gotPath, gotToken)
	}
	i.SubjectIsUserID = true
	identity, err := i.InspectManagerToken(context.Background(), "signed-bearer")
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != "user-1" || identity.ManagerID != "manager-1" {
		t.Fatalf("identity: %#v", identity)
	}
}

func TestInspectManagerTokenRejectsWrongManagerAndRedirects(t *testing.T) {
	t.Run("expired bearer", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		}))
		defer server.Close()
		i := ManagerTokenInspector{APIURL: server.URL, ManagerID: "expected", SubjectIsUserID: true}
		if _, err := i.InspectManagerToken(context.Background(), "expired"); err != ErrInvalidManagerToken {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("wrong manager", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"manager_id":"other","subject":"user"}`))
		}))
		defer server.Close()
		i := ManagerTokenInspector{APIURL: server.URL, ManagerID: "expected", SubjectIsUserID: true}
		if _, err := i.InspectManagerToken(context.Background(), "token"); err != ErrInvalidManagerToken {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("missing subject", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"manager_id":"expected"}`)) }))
		defer server.Close()
		i := ManagerTokenInspector{APIURL: server.URL, ManagerID: "expected", SubjectIsUserID: true}
		if _, err := i.InspectManagerToken(context.Background(), "token"); err != ErrIdentityMappingUnsupported {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("redirect target was called") }))
		defer target.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
		defer server.Close()
		i := ManagerTokenInspector{APIURL: server.URL, ManagerID: "expected", SubjectIsUserID: true}
		if _, err := i.InspectManagerToken(context.Background(), "token"); err != ErrInspectionUnavailable {
			t.Fatalf("got %v", err)
		}
	})
}

func TestValidateInspectionURL(t *testing.T) {
	for _, value := range []string{"", "file:///etc/passwd", "https://user:pass@commander/api/v1", "https://commander/api/v1?next=x", "https://commander/api/v1#x"} {
		if ValidateInspectionURL(value) == nil {
			t.Errorf("accepted %q", value)
		}
	}
	if err := ValidateInspectionURL("http://commander:6080/api/v1"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ErrIdentityMappingUnsupported.Error(), "verified subject mapping") == false {
		t.Fatal("missing diagnostic")
	}
}

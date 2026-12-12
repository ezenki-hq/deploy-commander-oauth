package oauth

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type staticResolver []net.IPAddr

func (s staticResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) { return s, nil }
func TestProviderValidationAndPKCEAuthorizationURL(t *testing.T) {
	c := ProviderConfig{ClientID: "client", ClientSecret: "secret", AuthorizationURL: "https://auth.example/authorize", TokenURL: "https://auth.example/token", Scopes: []string{"openid", "profile"}, Parameters: map[string]string{"audience": "api"}, Authentication: ClientSecretBasic}
	link, err := AuthCodeURL(c, "https://manager.example/callback", "state-value", "verifier-value")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("state") != "state-value" || q.Get("audience") != "api" {
		t.Fatalf("missing PKCE or extra auth parameters: %v", q)
	}
	c.Parameters["redirect_uri"] = "https://evil.invalid"
	if err := ValidateProviderConfig(c); err == nil {
		t.Fatal("accepted reserved authorization parameter")
	}
}

type changingResolver struct{ calls int }

func (r *changingResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	r.calls++
	if r.calls == 1 {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	return []net.IPAddr{{IP: net.ParseIP("127.0.0.2")}}, nil
}
func TestReturnURLRequiresExactAllowlistAndPublicClientRejectsPrivateDNS(t *testing.T) {
	if err := ValidateReturnURL("https://return.example/done", []string{"https://return.example/done"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReturnURL("https://return.example/other", []string{"https://return.example/done"}); err == nil {
		t.Fatal("accepted non-allowlisted return URL")
	}
	client := PublicHTTPSClient(staticResolver{{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("127.0.0.1")}})
	_, err := client.Transport.(*http.Transport).DialContext(context.Background(), "tcp", "provider.example:443")
	if err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("mixed public/private DNS result error=%v", err)
	}
	resolver := &changingResolver{}
	client = PublicHTTPSClient(resolver)
	dial := client.Transport.(*http.Transport).DialContext
	if _, err := dial(context.Background(), "tcp", "provider.example:1"); err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("first DNS answer was not rejected: %v", err)
	}
	if _, err := dial(context.Background(), "tcp", "provider.example:1"); err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("changed DNS answer was not revalidated: %v", err)
	}
	if resolver.calls != 2 {
		t.Fatalf("DNS was not rechecked before dialing; calls=%d", resolver.calls)
	}
	if err := client.CheckRedirect(&http.Request{URL: &url.URL{Scheme: "https", Host: "provider.example"}}, nil); err != http.ErrUseLastResponse {
		t.Fatalf("redirect policy error=%v", err)
	}
}

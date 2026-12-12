package oauth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

type ClientAuthentication string

const (
	ClientSecretBasic ClientAuthentication = "client_secret_basic"
	ClientSecretPost  ClientAuthentication = "client_secret_post"
	ClientNone        ClientAuthentication = "none"
)

type ProviderConfig struct {
	ClientID, ClientSecret, AuthorizationURL, TokenURL, RevocationURL, Issuer string
	Scopes                                                                    []string
	Parameters                                                                map[string]string
	Authentication                                                            ClientAuthentication
}
type RefreshError string

func (e RefreshError) Error() string { return string(e) }

const (
	ErrNetwork             RefreshError = "network_error"
	ErrRateLimited         RefreshError = "rate_limited"
	ErrProviderUnavailable RefreshError = "provider_unavailable"
	ErrInvalidGrant        RefreshError = "invalid_grant"
	ErrInvalidClient       RefreshError = "invalid_client"
	ErrInvalidResponse     RefreshError = "invalid_response"
	ErrMissingRefreshToken RefreshError = "missing_refresh_token"
)

var reserved = map[string]bool{"client_id": true, "client_secret": true, "redirect_uri": true, "response_type": true, "response_mode": true, "scope": true, "state": true, "code_challenge": true, "code_challenge_method": true, "code_verifier": true, "request": true, "request_uri": true}

func ValidateProviderConfig(c ProviderConfig) error {
	if c.ClientID == "" || len(c.ClientID) > 1024 {
		return errors.New("invalid client id")
	}
	switch c.Authentication {
	case ClientSecretBasic, ClientSecretPost:
		if c.ClientSecret == "" || len(c.ClientSecret) > 4096 {
			return errors.New("client secret is required")
		}
	case ClientNone:
		if c.ClientSecret != "" {
			return errors.New("client secret is not allowed for none")
		}
	default:
		return errors.New("invalid client authentication method")
	}
	for _, raw := range []string{c.AuthorizationURL, c.TokenURL, c.RevocationURL, c.Issuer} {
		if raw == "" {
			continue
		}
		u, err := parseHTTPS(raw)
		if err != nil {
			return err
		}
		for key := range u.Query() {
			if reserved[strings.ToLower(key)] {
				return fmt.Errorf("reserved OAuth parameter: %s", strings.ToLower(key))
			}
		}
	}
	for key, val := range c.Parameters {
		if reserved[strings.ToLower(key)] || key == "" || strings.ContainsAny(key, "\r\n") || strings.ContainsAny(val, "\r\n") {
			return errors.New("invalid authorization parameter")
		}
	}
	for _, scope := range c.Scopes {
		if scope == "" || strings.ContainsAny(scope, " \t\r\n") {
			return errors.New("invalid OAuth scope")
		}
	}
	return nil
}
func ValidateReturnURL(raw string, allowlist []string) error {
	u, err := parseHTTPS(raw)
	if err != nil {
		return err
	}
	if u.User != nil || u.Fragment != "" {
		return errors.New("invalid return URL")
	}
	for _, allowed := range allowlist {
		if raw == allowed {
			return nil
		}
	}
	return errors.New("return URL is not allowed")
}
func parseHTTPS(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("endpoint must be an absolute HTTPS URL without userinfo or fragment")
	}
	return u, nil
}

func ValidatePublicOrigin(raw string) error {
	u, err := parseHTTPS(raw)
	if err != nil {
		return err
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("public origin must be an HTTPS origin")
	}
	return nil
}

func AuthCodeURL(c ProviderConfig, redirect, state, verifier string) (string, error) {
	if err := ValidateProviderConfig(c); err != nil {
		return "", err
	}
	if _, err := parseHTTPS(redirect); err != nil {
		return "", err
	}
	cfg := oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: redirect, Scopes: c.Scopes, Endpoint: oauth2.Endpoint{AuthURL: c.AuthorizationURL, TokenURL: c.TokenURL, AuthStyle: authStyle(c.Authentication)}}
	options := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	for k, v := range c.Parameters {
		options = append(options, oauth2.SetAuthURLParam(k, v))
	}
	return cfg.AuthCodeURL(state, options...), nil
}
func authStyle(method ClientAuthentication) oauth2.AuthStyle {
	if method == ClientSecretPost || method == ClientNone {
		return oauth2.AuthStyleInParams
	}
	return oauth2.AuthStyleInHeader
}

type Resolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

func PublicHTTPSClient(resolver Resolver) *http.Client {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	transport := &http.Transport{Proxy: nil, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second, IdleConnTimeout: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("provider DNS resolution failed")
		}
		for _, item := range ips {
			if !publicIP(item.IP) {
				return nil, errors.New("provider host resolves to a non-public address")
			}
		}
		var last error
		dialer := net.Dialer{Timeout: 5 * time.Second}
		for _, item := range ips {
			conn, e := dialer.DialContext(ctx, network, net.JoinHostPort(item.IP.String(), port))
			if e == nil {
				return conn, nil
			}
			last = e
		}
		return nil, fmt.Errorf("provider connection failed: %w", last)
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func publicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	parsed, err := netip.ParseAddr(ip.String())
	if err != nil {
		return false
	}
	if parsed.Is4In6() {
		parsed = parsed.Unmap()
	}
	for _, raw := range []string{"100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32"} {
		prefix, _ := netip.ParsePrefix(raw)
		if prefix.Contains(parsed) {
			return false
		}
	}
	return true
}

func Exchange(ctx context.Context, c ProviderConfig, redirect, code, verifier string) (*oauth2.Token, error) {
	if err := ValidateProviderConfig(c); err != nil {
		return nil, RefreshError(ErrInvalidResponse)
	}
	cfg := oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: redirect, Scopes: c.Scopes, Endpoint: oauth2.Endpoint{AuthURL: c.AuthorizationURL, TokenURL: c.TokenURL, AuthStyle: authStyle(c.Authentication)}}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, PublicHTTPSClient(nil))
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, sanitizeProviderError(err)
	}
	return token, nil
}
func sanitizeProviderError(error) error { return RefreshError(ErrInvalidResponse) }

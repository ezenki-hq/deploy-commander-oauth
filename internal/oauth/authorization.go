package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/secure"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

type Identity = storage.Identity
type AuthorizationInput struct {
	TokenName                  string               `json:"token_name"`
	ClientID                   string               `json:"client_id"`
	ClientSecret               string               `json:"client_secret,omitempty"`
	AuthorizationURL           string               `json:"authorization_url"`
	TokenURL                   string               `json:"token_url"`
	RevocationURL              string               `json:"revocation_url,omitempty"`
	Issuer                     string               `json:"issuer,omitempty"`
	Scopes                     []string             `json:"scopes,omitempty"`
	AuthorizationParameters    map[string]string    `json:"authorization_parameters,omitempty"`
	ClientAuthenticationMethod ClientAuthentication `json:"client_authentication_method"`
	ReturnURL                  string               `json:"return_url,omitempty"`
	AutomaticRefresh           bool                 `json:"automatic_refresh,omitempty"`
}
type AuthorizationStart struct {
	AuthorizationID  uuid.UUID `json:"authorization_id"`
	AuthorizationURL string    `json:"authorization_url"`
	CallbackURL      string    `json:"callback_url"`
	ExpiresAt        time.Time `json:"expires_at"`
}
type AuthorizationAttempt struct {
	AuthorizationID uuid.UUID `json:"authorization_id"`
	Status          string    `json:"status"`
	ExpiresAt       time.Time `json:"expires_at"`
}
type flowData struct {
	Provider         ProviderConfig `json:"provider"`
	AutomaticRefresh bool           `json:"automatic_refresh"`
	Verifier         string         `json:"verifier,omitempty"`
	CallbackURL      string         `json:"callback_url"`
	Binding          string         `json:"binding"`
}
type AuthorizationService struct {
	Store            *storage.Store
	EncryptionKey    []byte
	PublicOrigin     string
	StateTTL         time.Duration
	Now              func() time.Time
	ExchangeProvider func(context.Context, ProviderConfig, string, string, string) (*oauth2.Token, error)
	RefreshProvider  func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error)
}

var ErrNotFound = errors.New("not found")
var ErrExpired = errors.New("authorization expired")
var ErrAlreadyHandled = errors.New("authorization already handled")

func (s *AuthorizationService) Initiate(ctx context.Context, id Identity, in AuthorizationInput) (AuthorizationStart, error) {
	if err := ValidatePublicOrigin(s.PublicOrigin); err != nil {
		return AuthorizationStart{}, err
	}
	if err := validateInput(in); err != nil {
		return AuthorizationStart{}, err
	}
	if s.StateTTL <= 0 {
		s.StateTTL = 15 * time.Minute
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	attempt := uuid.New()
	launch, err := randomValue(32)
	if err != nil {
		return AuthorizationStart{}, err
	}
	launchDigest := digest(launch)
	provider := ProviderConfig{ClientID: in.ClientID, ClientSecret: in.ClientSecret, AuthorizationURL: in.AuthorizationURL, TokenURL: in.TokenURL, RevocationURL: in.RevocationURL, Issuer: in.Issuer, Scopes: dedupe(in.Scopes), Parameters: in.AuthorizationParameters, Authentication: in.ClientAuthenticationMethod}
	binding := callbackBinding(s.PublicOrigin, id, provider)
	callback := strings.TrimRight(s.PublicOrigin, "/") + "/oauth/callback/return/" + binding
	flow := flowData{Provider: provider, AutomaticRefresh: in.AutomaticRefresh, CallbackURL: callback, Binding: binding}
	ciphertext, err := s.seal(id, attempt, "flow", flow)
	if err != nil {
		return AuthorizationStart{}, err
	}
	expires := s.Now().UTC().Add(s.StateTTL)
	err = s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `UPDATE oauth_states SET phase='superseded',launch_digest=NULL,browser_digest=NULL,flow_ciphertext=NULL,updated_at=now() WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3 AND phase IN ('pending','browser_bound','exchanging')`, id.UserID, id.CallingManagerID, id.TokenName); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `INSERT INTO oauth_states(id,user_id,calling_manager_id,token_name,phase,launch_digest,callback_url,flow_ciphertext,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,'pending',$5,$6,$7,$8,now(),now())`, attempt, id.UserID, id.CallingManagerID, id.TokenName, launchDigest, callback, ciphertext, expires)
		return e
	})
	if err != nil {
		return AuthorizationStart{}, err
	}
	return AuthorizationStart{AuthorizationID: attempt, AuthorizationURL: strings.TrimRight(s.PublicOrigin, "/") + "/oauth/callback/start/" + launch, CallbackURL: callback, ExpiresAt: expires}, nil
}

func validateInput(in AuthorizationInput) error {
	if len(in.TokenName) < 1 || len(in.TokenName) > 128 || strings.TrimSpace(in.TokenName) != in.TokenName {
		return errors.New("invalid token name")
	}
	for _, r := range in.TokenName {
		if unicode.IsControl(r) {
			return errors.New("invalid token name")
		}
	}
	if len(in.ClientID) < 1 || len(in.ClientID) > 1024 {
		return errors.New("invalid client ID")
	}
	return ValidateProviderConfig(ProviderConfig{ClientID: in.ClientID, ClientSecret: in.ClientSecret, AuthorizationURL: in.AuthorizationURL, TokenURL: in.TokenURL, RevocationURL: in.RevocationURL, Issuer: in.Issuer, Scopes: in.Scopes, Parameters: in.AuthorizationParameters, Authentication: in.ClientAuthenticationMethod})
}
func (s *AuthorizationService) Start(ctx context.Context, launch string) (providerURL, cookieName, cookieValue string, err error) {
	decoded, decodeErr := base64.RawURLEncoding.DecodeString(launch)
	if decodeErr != nil || len(decoded) != 32 {
		return "", "", "", ErrNotFound
	}
	var id uuid.UUID
	var owner, tokenName, callback string
	var manager uuid.UUID
	var encrypted []byte
	var expiry time.Time
	err = s.Store.Pool().QueryRow(ctx, `SELECT id,user_id,calling_manager_id,token_name,callback_url,flow_ciphertext,expires_at FROM oauth_states WHERE launch_digest=$1 AND phase='pending'`, digest(launch)).Scan(&id, &owner, &manager, &tokenName, &callback, &encrypted, &expiry)
	if err == pgx.ErrNoRows {
		return "", "", "", ErrNotFound
	}
	if err != nil {
		return "", "", "", err
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Now().After(expiry) {
		return "", "", "", ErrExpired
	}
	identity := Identity{UserID: owner, CallingManagerID: manager, TokenName: tokenName}
	var flow flowData
	if err = s.open(identity, id, "flow", encrypted, &flow); err != nil {
		return
	}
	verifier, e := randomValue(32)
	if e != nil {
		err = e
		return
	}
	state, e := randomValue(32)
	if e != nil {
		err = e
		return
	}
	browser, e := randomValue(32)
	if e != nil {
		err = e
		return
	}
	flow.Verifier = verifier
	encrypted, err = s.seal(identity, id, "flow", flow)
	if err != nil {
		return
	}
	result, err := s.Store.Pool().Exec(ctx, `UPDATE oauth_states SET phase='browser_bound',launch_digest=NULL,state_digest=$2,browser_digest=$3,flow_ciphertext=$4,updated_at=now() WHERE id=$1 AND phase='pending' AND expires_at>now()`, id, digest(state), digest(browser), encrypted)
	if err != nil {
		return
	}
	if result.RowsAffected() != 1 {
		err = ErrAlreadyHandled
		return
	}
	auth, err := AuthCodeURL(flow.Provider, callback, state, verifier)
	if err != nil {
		return
	}
	return auth, "oauth_browser_" + id.String(), browser, nil
}

func (s *AuthorizationService) Callback(ctx context.Context, binding, state, cookie, code, providerError, issuer string) (AuthorizationAttempt, error) {
	if state == "" || (code == "") == (providerError == "") {
		return AuthorizationAttempt{}, ErrNotFound
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	var id uuid.UUID
	var owner, name string
	var manager uuid.UUID
	var encrypted []byte
	var callback string
	var expiry time.Time
	var phase string
	err := s.Store.Pool().QueryRow(ctx, `SELECT id,user_id,calling_manager_id,token_name,callback_url,flow_ciphertext,expires_at,phase FROM oauth_states WHERE state_digest=$1`, digest(state)).Scan(&id, &owner, &manager, &name, &callback, &encrypted, &expiry, &phase)
	if err == pgx.ErrNoRows {
		return AuthorizationAttempt{}, ErrNotFound
	}
	if err != nil {
		return AuthorizationAttempt{}, err
	}
	if s.Now().After(expiry) {
		return AuthorizationAttempt{}, ErrExpired
	}
	if phase != "browser_bound" {
		return AuthorizationAttempt{}, ErrAlreadyHandled
	}
	identity := Identity{UserID: owner, CallingManagerID: manager, TokenName: name}
	var flow flowData
	if err = s.open(identity, id, "flow", encrypted, &flow); err != nil {
		return AuthorizationAttempt{}, err
	}
	if flow.Binding != binding || flow.CallbackURL != callback || (flow.Provider.Issuer != "" && issuer != flow.Provider.Issuer) {
		return AuthorizationAttempt{}, ErrNotFound
	}
	var claimed bool
	err = s.Store.WithIdentityLock(ctx, identity, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE oauth_states SET phase='exchanging',claimed_at=now(),updated_at=now() WHERE id=$1 AND phase='browser_bound' AND state_digest=$2 AND browser_digest=$3 AND expires_at>now()`, id, digest(state), digest(cookie))
		claimed = tag.RowsAffected() == 1
		return e
	})
	if err != nil {
		return AuthorizationAttempt{}, err
	}
	if !claimed {
		return AuthorizationAttempt{}, ErrAlreadyHandled
	}
	attempt := AuthorizationAttempt{AuthorizationID: id, ExpiresAt: expiry}
	if providerError != "" {
		if err = s.settle(ctx, id, "denied"); err != nil {
			return AuthorizationAttempt{}, err
		}
		attempt.Status = "denied"
		return attempt, nil
	}
	exchange := s.ExchangeProvider
	if exchange == nil {
		exchange = Exchange
	}
	token, exchangeErr := exchange(ctx, flow.Provider, callback, code, flow.Verifier)
	if exchangeErr != nil {
		if err = s.settle(ctx, id, "failed"); err != nil {
			return AuthorizationAttempt{}, err
		}
		attempt.Status = "failed"
		return attempt, exchangeErr
	}
	if err = s.finalize(ctx, identity, id, flow, token); err != nil {
		return AuthorizationAttempt{}, err
	}
	attempt.Status = "succeeded"
	return attempt, nil
}

func (s *AuthorizationService) Attempt(ctx context.Context, userID string, callingManagerID, authorizationID uuid.UUID) (AuthorizationAttempt, error) {
	var attempt AuthorizationAttempt
	var phase string
	err := s.Store.Pool().QueryRow(ctx, `SELECT id,phase,expires_at FROM oauth_states WHERE id=$1 AND user_id=$2 AND calling_manager_id=$3`, authorizationID, userID, callingManagerID).Scan(&attempt.AuthorizationID, &phase, &attempt.ExpiresAt)
	if err == pgx.ErrNoRows {
		return AuthorizationAttempt{}, ErrNotFound
	}
	if err != nil {
		return AuthorizationAttempt{}, err
	}
	if (phase == "pending" || phase == "browser_bound" || phase == "exchanging") && !time.Now().Before(attempt.ExpiresAt) {
		attempt.Status = "expired"
	} else if phase == "pending" || phase == "browser_bound" || phase == "exchanging" {
		attempt.Status = "pending"
	} else {
		attempt.Status = phase
	}
	return attempt, nil
}

func (s *AuthorizationService) BrowserCookieName(ctx context.Context, state string) (string, error) {
	var id uuid.UUID
	err := s.Store.Pool().QueryRow(ctx, `SELECT id FROM oauth_states WHERE state_digest=$1`, digest(state)).Scan(&id)
	if err == pgx.ErrNoRows {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return "oauth_browser_" + id.String(), nil
}

func (s *AuthorizationService) Cancel(ctx context.Context, id Identity, attempt uuid.UUID) error {
	var found bool
	err := s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		var phase string
		var expires time.Time
		e := tx.QueryRow(ctx, `SELECT phase,expires_at FROM oauth_states WHERE id=$1 AND user_id=$2 AND calling_manager_id=$3 AND token_name=$4 FOR UPDATE`, attempt, id.UserID, id.CallingManagerID, id.TokenName).Scan(&phase, &expires)
		if e == pgx.ErrNoRows {
			return nil
		}
		if e != nil {
			return e
		}
		if time.Now().After(expires) {
			return ErrExpired
		}
		if phase == "cancelled" {
			found = true
			return nil
		}
		if phase != "pending" && phase != "browser_bound" && phase != "exchanging" {
			return ErrAlreadyHandled
		}
		tag, e := tx.Exec(ctx, `UPDATE oauth_states SET phase='cancelled',launch_digest=NULL,browser_digest=NULL,flow_ciphertext=NULL,updated_at=now() WHERE id=$1`, attempt)
		found = tag.RowsAffected() == 1
		return e
	})
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	return nil
}

func (s *AuthorizationService) CancelOwned(ctx context.Context, scope Identity, attempt uuid.UUID) error {
	var id Identity
	err := s.Store.Pool().QueryRow(ctx, `SELECT user_id,calling_manager_id,token_name FROM oauth_states WHERE id=$1 AND user_id=$2 AND calling_manager_id=$3`, attempt, scope.UserID, scope.CallingManagerID).Scan(&id.UserID, &id.CallingManagerID, &id.TokenName)
	if err == pgx.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.Cancel(ctx, id, attempt)
}
func (s *AuthorizationService) finalize(ctx context.Context, id Identity, attempt uuid.UUID, flow flowData, t *oauth2.Token) error {
	access, err := secure.Seal(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: attempt, Field: "access"}, []byte(t.AccessToken))
	if err != nil {
		return err
	}
	var refresh []byte
	if t.RefreshToken != "" {
		refresh, err = secure.Seal(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: attempt, Field: "refresh"}, []byte(t.RefreshToken))
		if err != nil {
			return err
		}
	}
	refreshCfg := map[string]any{"client_id": flow.Provider.ClientID, "client_secret": flow.Provider.ClientSecret, "token_url": flow.Provider.TokenURL, "revocation_url": flow.Provider.RevocationURL, "client_authentication_method": flow.Provider.Authentication, "scopes": flow.Provider.Scopes}
	configCipher, err := s.seal(id, attempt, "refresh_config", refreshCfg)
	if err != nil {
		return err
	}
	scopes := flow.Provider.Scopes
	if granted, ok := t.Extra("scope").(string); ok && strings.TrimSpace(granted) != "" {
		scopes = dedupe(strings.Fields(granted))
	}
	var expires any
	if !t.Expiry.IsZero() {
		expires = t.Expiry.UTC()
	}
	return s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		var phase string
		e := tx.QueryRow(ctx, `SELECT phase FROM oauth_states WHERE id=$1 AND expires_at>now() FOR UPDATE`, attempt).Scan(&phase)
		if e != nil || phase != "exchanging" {
			return ErrAlreadyHandled
		}
		automatic := flow.AutomaticRefresh && len(refresh) > 0
		_, e = tx.Exec(ctx, `INSERT INTO oauth_tokens(id,authorization_id,user_id,calling_manager_id,token_name,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,expires_at,automatic_refresh,next_refresh_at,status,callback_url,created_at,updated_at) VALUES($1,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'authorized',$13,now(),now()) ON CONFLICT(user_id,calling_manager_id,token_name) DO UPDATE SET authorization_id=EXCLUDED.authorization_id,access_ciphertext=EXCLUDED.access_ciphertext,refresh_ciphertext=EXCLUDED.refresh_ciphertext,refresh_config_ciphertext=EXCLUDED.refresh_config_ciphertext,token_type=EXCLUDED.token_type,granted_scopes=EXCLUDED.granted_scopes,expires_at=EXCLUDED.expires_at,automatic_refresh=EXCLUDED.automatic_refresh,next_refresh_at=EXCLUDED.next_refresh_at,status='authorized',last_refresh_at=NULL,last_refresh_error=NULL,callback_url=EXCLUDED.callback_url,updated_at=now()`, attempt, id.UserID, id.CallingManagerID, id.TokenName, access, nullable(refresh), configCipher, tokenType(t.TokenType), jsonBytes(scopes), expires, automatic, nextRefresh(t.Expiry, automatic), flow.CallbackURL)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE oauth_states SET phase='succeeded',launch_digest=NULL,browser_digest=NULL,flow_ciphertext=NULL,updated_at=now() WHERE id=$1`, attempt)
		return e
	})
}

func (s *AuthorizationService) settle(ctx context.Context, id uuid.UUID, phase string) error {
	tag, err := s.Store.Pool().Exec(ctx, `UPDATE oauth_states SET phase=$2,launch_digest=NULL,state_digest=NULL,browser_digest=NULL,flow_ciphertext=NULL,updated_at=now() WHERE id=$1 AND phase='exchanging'`, id, phase)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrAlreadyHandled
	}
	return err
}
func (s *AuthorizationService) seal(id Identity, generation uuid.UUID, field string, v any) ([]byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	return secure.Seal(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: field}, b)
}
func (s *AuthorizationService) open(id Identity, generation uuid.UUID, field string, sealed []byte, v any) error {
	b, e := secure.Open(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: field}, sealed)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func callbackBinding(origin string, id Identity, c ProviderConfig) string {
	parts := []string{"v1", strings.TrimRight(origin, "/"), id.CallingManagerID.String(), c.AuthorizationURL, c.TokenURL, c.ClientID, c.Issuer}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
func digest(value string) []byte { sum := sha256.Sum256([]byte(value)); return sum[:] }
func randomValue(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
func nullable(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}
func tokenType(s string) string {
	if s == "" {
		return "Bearer"
	}
	return s
}
func jsonBytes(v any) []byte { b, _ := json.Marshal(v); return b }
func nextRefresh(exp time.Time, enabled bool) any {
	if !enabled || exp.IsZero() {
		return nil
	}
	return exp.Add(-5 * time.Minute)
}

package oauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/secure"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

type AccessToken struct {
	AccessToken   string     `json:"access_token"`
	TokenType     string     `json:"token_type"`
	GrantedScopes []string   `json:"granted_scopes"`
	ExpiresAt     *time.Time `json:"expires_at"`
}
type AuthorizationStatus struct {
	AuthorizationID  uuid.UUID     `json:"authorization_id"`
	CallingManagerID uuid.UUID     `json:"calling_manager_id"`
	TokenName        string        `json:"token_name"`
	Status           string        `json:"status"`
	TokenType        string        `json:"token_type"`
	GrantedScopes    []string      `json:"granted_scopes"`
	ExpiresAt        *time.Time    `json:"expires_at"`
	AutomaticRefresh bool          `json:"automatic_refresh"`
	NextRefreshAt    *time.Time    `json:"next_refresh_at"`
	LastRefreshAt    *time.Time    `json:"last_refresh_at"`
	LastRefreshError *RefreshError `json:"last_refresh_error"`
	CallbackURL      string        `json:"callback_url"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}
type AuthorizationPage struct {
	Items      []AuthorizationStatus `json:"items"`
	NextCursor *string               `json:"next_cursor"`
}
type RemovalResult struct {
	Removed                       bool   `json:"removed"`
	PendingAuthorizationCancelled bool   `json:"pending_authorization_cancelled"`
	Revocation                    string `json:"revocation"`
}
type refreshConfiguration struct {
	ClientID       string               `json:"client_id"`
	ClientSecret   string               `json:"client_secret"`
	TokenURL       string               `json:"token_url"`
	RevocationURL  string               `json:"revocation_url"`
	Authentication ClientAuthentication `json:"client_authentication_method"`
	Scopes         []string             `json:"scopes"`
}

var ErrReauthorizationRequired = errors.New("reauthorization required")
var ErrRefreshRetryable = errors.New("token refresh temporarily unavailable")

type RefreshOutcome struct {
	Retry bool
	Error RefreshError
}

func (s *AuthorizationService) GetToken(ctx context.Context, id storage.Identity, name string) (any, error) {
	id.TokenName = name
	var output AccessToken
	var returned error
	err := s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		var generation uuid.UUID
		var access, refresh, config []byte
		var tokenType, status string
		var automatic bool
		var scopesJSON []byte
		var expiry *time.Time
		e := tx.QueryRow(ctx, `SELECT authorization_id,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,expires_at,status,automatic_refresh FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3 FOR UPDATE`, id.UserID, id.CallingManagerID, id.TokenName).Scan(&generation, &access, &refresh, &config, &tokenType, &scopesJSON, &expiry, &status, &automatic)
		if e == pgx.ErrNoRows {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		var scopes []string
		if e = json.Unmarshal(scopesJSON, &scopes); e != nil {
			return e
		}
		now := time.Now().UTC()
		if status != "authorized" {
			return ErrReauthorizationRequired
		}
		if expiry == nil || expiry.After(now.Add(30*time.Second)) {
			plain, e := s.openSecret(id, generation, "access", access)
			if e != nil {
				return e
			}
			output = AccessToken{AccessToken: string(plain), TokenType: tokenType, GrantedScopes: scopes, ExpiresAt: expiry}
			return nil
		}
		if len(refresh) == 0 {
			if e = s.markReauthorization(ctx, tx, generation, "missing_refresh_token"); e != nil {
				return e
			}
			returned = ErrReauthorizationRequired
			return nil
		}
		outcome, e := s.refreshLocked(ctx, tx, id, generation, access, refresh, config, tokenType, scopes, expiry, automatic)
		if e != nil {
			return e
		}
		if outcome.Retry {
			returned = ErrRefreshRetryable
			return nil
		}
		if outcome.Error != "" {
			returned = ErrReauthorizationRequired
			return nil
		}
		e = tx.QueryRow(ctx, `SELECT access_ciphertext,token_type,granted_scopes,expires_at FROM oauth_tokens WHERE id=(SELECT id FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3)`, id.UserID, id.CallingManagerID, id.TokenName).Scan(&access, &tokenType, &scopesJSON, &expiry)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(scopesJSON, &scopes); e != nil {
			return e
		}
		plain, e := s.openSecret(id, generation, "access", access)
		if e != nil {
			return e
		}
		output = AccessToken{AccessToken: string(plain), TokenType: tokenType, GrantedScopes: scopes, ExpiresAt: expiry}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if returned != nil {
		return nil, returned
	}
	return output, nil
}

func (s *AuthorizationService) GetTokenStatus(ctx context.Context, id storage.Identity, name string) (any, error) {
	id.TokenName = name
	return s.status(ctx, id)
}
func (s *AuthorizationService) ListTokens(ctx context.Context, id storage.Identity, limit int, cursor string) (any, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		return nil, errors.New("invalid limit")
	}
	var after string
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil {
			return nil, errors.New("invalid cursor")
		}
		after = string(b)
	}
	rows, err := s.Store.Pool().Query(ctx, `SELECT authorization_id,calling_manager_id,token_name,status,token_type,granted_scopes,expires_at,automatic_refresh,next_refresh_at,last_refresh_at,last_refresh_error,callback_url,created_at,updated_at FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name>$3 ORDER BY token_name LIMIT $4`, id.UserID, id.CallingManagerID, after, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AuthorizationStatus{}
	for rows.Next() {
		item, e := scanStatus(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	page := AuthorizationPage{Items: items}
	if len(items) > limit {
		items = items[:limit]
		page.Items = items
		last := items[len(items)-1].TokenName
		next := base64.RawURLEncoding.EncodeToString([]byte(last))
		page.NextCursor = &next
	}
	return page, nil
}

// ListUserAuthorizations returns credential-free summaries across every calling
// manager attached to one verified human identity. Cursor contents are opaque.
func (s *AuthorizationService) ListUserAuthorizations(ctx context.Context, userID string, limit int, cursor string) (AuthorizationPage, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		return AuthorizationPage{}, errors.New("invalid limit")
	}
	var afterManager, afterName string
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return AuthorizationPage{}, errors.New("invalid cursor")
		}
		parts := strings.SplitN(string(b), "\x00", 2)
		if len(parts) != 2 {
			return AuthorizationPage{}, errors.New("invalid cursor")
		}
		afterManager, afterName = parts[0], parts[1]
	}
	rows, err := s.Store.Pool().Query(ctx, `SELECT authorization_id,calling_manager_id,token_name,status,token_type,granted_scopes,expires_at,automatic_refresh,next_refresh_at,last_refresh_at,last_refresh_error,callback_url,created_at,updated_at FROM oauth_tokens WHERE user_id=$1 AND (calling_manager_id::text,token_name)>($2,$3) ORDER BY calling_manager_id,token_name LIMIT $4`, userID, afterManager, afterName, limit+1)
	if err != nil {
		return AuthorizationPage{}, err
	}
	defer rows.Close()
	items := []AuthorizationStatus{}
	for rows.Next() {
		item, scanErr := scanStatus(rows)
		if scanErr != nil {
			return AuthorizationPage{}, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return AuthorizationPage{}, err
	}
	page := AuthorizationPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = ptr(base64.RawURLEncoding.EncodeToString([]byte(last.CallingManagerID.String() + "\x00" + last.TokenName)))
	}
	return page, nil
}

func (s *AuthorizationService) RemoveUserAuthorization(ctx context.Context, userID string, generation uuid.UUID) (any, error) {
	var id storage.Identity
	err := s.Store.Pool().QueryRow(ctx, `SELECT user_id,calling_manager_id,token_name FROM oauth_tokens WHERE user_id=$1 AND authorization_id=$2`, userID, generation).Scan(&id.UserID, &id.CallingManagerID, &id.TokenName)
	if err == pgx.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.RemoveTokenGeneration(ctx, id, generation)
}

func ptr[T any](v T) *T { return &v }
func (s *AuthorizationService) status(ctx context.Context, id storage.Identity) (any, error) {
	row := s.Store.Pool().QueryRow(ctx, `SELECT authorization_id,calling_manager_id,token_name,status,token_type,granted_scopes,expires_at,automatic_refresh,next_refresh_at,last_refresh_at,last_refresh_error,callback_url,created_at,updated_at FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3`, id.UserID, id.CallingManagerID, id.TokenName)
	item, err := scanStatus(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if item.Status == "authorized" && item.ExpiresAt != nil && item.ExpiresAt.Before(time.Now()) {
		item.Status = "expired"
	}
	return item, nil
}

type rowScanner interface{ Scan(...any) error }

func scanStatus(row rowScanner) (AuthorizationStatus, error) {
	var v AuthorizationStatus
	var scopes []byte
	var lastError *string
	err := row.Scan(&v.AuthorizationID, &v.CallingManagerID, &v.TokenName, &v.Status, &v.TokenType, &scopes, &v.ExpiresAt, &v.AutomaticRefresh, &v.NextRefreshAt, &v.LastRefreshAt, &lastError, &v.CallbackURL, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(scopes, &v.GrantedScopes); err != nil {
		return v, err
	}
	if lastError != nil {
		e := RefreshError(*lastError)
		v.LastRefreshError = &e
	}
	if v.Status == "authorized" && v.ExpiresAt != nil && v.ExpiresAt.Before(time.Now()) {
		v.Status = "expired"
	}
	return v, nil
}

func (s *AuthorizationService) RefreshByID(ctx context.Context, tokenID, generation uuid.UUID) (RefreshOutcome, error) {
	var id storage.Identity
	err := s.Store.Pool().QueryRow(ctx, `SELECT user_id,calling_manager_id,token_name FROM oauth_tokens WHERE id=$1 AND authorization_id=$2`, tokenID, generation).Scan(&id.UserID, &id.CallingManagerID, &id.TokenName)
	if err == pgx.ErrNoRows {
		return RefreshOutcome{}, nil
	}
	if err != nil {
		return RefreshOutcome{}, err
	}
	var outcome RefreshOutcome
	err = s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		var currentID, currentGeneration uuid.UUID
		var access, refresh, config []byte
		var tokenType, status string
		var scopesJSON []byte
		var expiry, next *time.Time
		var automatic bool
		e := tx.QueryRow(ctx, `SELECT id,authorization_id,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,expires_at,next_refresh_at,automatic_refresh,status FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3 FOR UPDATE`, id.UserID, id.CallingManagerID, id.TokenName).Scan(&currentID, &currentGeneration, &access, &refresh, &config, &tokenType, &scopesJSON, &expiry, &next, &automatic, &status)
		if e != nil {
			if e == pgx.ErrNoRows {
				return nil
			}
			return e
		}
		if currentID != tokenID || currentGeneration != generation || status != "authorized" || !automatic || next == nil || next.After(time.Now()) {
			return nil
		}
		var scopes []string
		if e = json.Unmarshal(scopesJSON, &scopes); e != nil {
			return e
		}
		outcome, e = s.refreshLocked(ctx, tx, id, currentGeneration, access, refresh, config, tokenType, scopes, expiry, automatic)
		return e
	})
	return outcome, err
}

func (s *AuthorizationService) refreshLocked(ctx context.Context, tx pgx.Tx, id storage.Identity, generation uuid.UUID, access, refresh, encryptedConfig []byte, tokenType string, scopes []string, expiry *time.Time, automatic bool) (RefreshOutcome, error) {
	var result RefreshOutcome
	if len(refresh) == 0 {
		err := s.markReauthorization(ctx, tx, generation, "missing_refresh_token")
		return RefreshOutcome{Error: ErrMissingRefreshToken}, err
	}
	oldRefresh, err := s.openSecret(id, generation, "refresh", refresh)
	if err != nil {
		return result, err
	}
	var cfg refreshConfiguration
	if err = s.open(id, generation, "refresh_config", encryptedConfig, &cfg); err != nil {
		return result, err
	}
	if cfg.ClientID == "" || cfg.TokenURL == "" {
		result.Error = ErrInvalidClient
		return result, s.markReauthorization(ctx, tx, generation, string(ErrInvalidClient))
	}
	oauthConfig := oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, Scopes: cfg.Scopes, Endpoint: oauth2.Endpoint{TokenURL: cfg.TokenURL, AuthStyle: authStyle(cfg.Authentication)}}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, PublicHTTPSClient(nil))
	oldToken := &oauth2.Token{RefreshToken: string(oldRefresh)}
	var fresh *oauth2.Token
	var e error
	if s.RefreshProvider != nil {
		fresh, e = s.RefreshProvider(ctx, ProviderConfig{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, TokenURL: cfg.TokenURL, Scopes: cfg.Scopes, Authentication: cfg.Authentication}, oldToken)
	} else {
		fresh, e = oauthConfig.TokenSource(ctx, oldToken).Token()
	}
	if e != nil {
		code, retry := classifyRefreshError(e)
		result = RefreshOutcome{Retry: retry, Error: code}
		if !retry {
			result.Error = code
		}
		return result, s.recordRefreshError(ctx, tx, generation, code, retry)
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = string(oldRefresh)
	}
	newAccess, e := secure.Seal(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: "access"}, []byte(fresh.AccessToken))
	if e != nil {
		return result, e
	}
	newRefresh, e := secure.Seal(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: "refresh"}, []byte(fresh.RefreshToken))
	if e != nil {
		return result, e
	}
	var granted []string
	if scope, ok := fresh.Extra("scope").(string); ok && strings.TrimSpace(scope) != "" {
		granted = dedupe(strings.Fields(scope))
	} else {
		granted = scopes
	}
	var newExpiry any
	var newNext any
	if !fresh.Expiry.IsZero() {
		newExpiry = fresh.Expiry.UTC()
	} else if expiry != nil {
		newExpiry = expiry.UTC()
	}
	if automatic && len(fresh.RefreshToken) > 0 {
		if fresh.Expiry.IsZero() && expiry != nil {
			newNext = expiry.Add(-5 * time.Minute)
		} else if !fresh.Expiry.IsZero() {
			newNext = fresh.Expiry.Add(-5 * time.Minute)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE oauth_tokens SET access_ciphertext=$2,refresh_ciphertext=$3,token_type=$4,granted_scopes=$5,expires_at=$6,next_refresh_at=$7,last_refresh_at=now(),last_refresh_error=NULL,updated_at=now() WHERE authorization_id=$1`, generation, newAccess, newRefresh, tokenTypeOrBearer(fresh.TokenType, tokenType), jsonBytes(granted), newExpiry, newNext)
	return result, err
}

func (s *AuthorizationService) markReauthorization(ctx context.Context, tx pgx.Tx, generation uuid.UUID, errorCode string) error {
	_, err := tx.Exec(ctx, `UPDATE oauth_tokens SET status='reauthorization_required',next_refresh_at=NULL,last_refresh_at=now(),last_refresh_error=$2,updated_at=now() WHERE authorization_id=$1`, generation, errorCode)
	return err
}
func (s *AuthorizationService) recordRefreshError(ctx context.Context, tx pgx.Tx, generation uuid.UUID, code RefreshError, retry bool) error {
	if retry {
		_, err := tx.Exec(ctx, `UPDATE oauth_tokens SET next_refresh_at=now()+interval '1 minute',last_refresh_at=now(),last_refresh_error=$2,updated_at=now() WHERE authorization_id=$1`, generation, string(code))
		return err
	}
	return s.markReauthorization(ctx, tx, generation, string(code))
}
func (s *AuthorizationService) openSecret(id storage.Identity, generation uuid.UUID, field string, ciphertext []byte) ([]byte, error) {
	return secure.Open(s.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: field}, ciphertext)
}
func classifyRefreshError(err error) (RefreshError, bool) {
	var retrieve *oauth2.RetrieveError
	if errors.As(err, &retrieve) {
		if retrieve.Response != nil {
			switch retrieve.Response.StatusCode {
			case 429:
				return ErrRateLimited, true
			case 408, 500, 502, 503, 504:
				return ErrProviderUnavailable, true
			}
		}
		switch retrieve.ErrorCode {
		case "invalid_grant":
			return ErrInvalidGrant, false
		case "invalid_client":
			return ErrInvalidClient, false
		}
		return ErrInvalidResponse, false
	}
	return ErrNetwork, true
}
func tokenTypeOrBearer(newValue, old string) string {
	if newValue != "" {
		return newValue
	}
	if old != "" {
		return old
	}
	return "Bearer"
}

func (s *AuthorizationService) RemoveToken(ctx context.Context, id storage.Identity, name string) (any, error) {
	id.TokenName = name
	return s.remove(ctx, id, nil)
}
func (s *AuthorizationService) RemoveTokenGeneration(ctx context.Context, id storage.Identity, generation uuid.UUID) (any, error) {
	return s.remove(ctx, id, &generation)
}
func (s *AuthorizationService) remove(ctx context.Context, id storage.Identity, expected *uuid.UUID) (any, error) {
	result := RemovalResult{Revocation: "not_applicable"}
	var found bool
	err := s.Store.WithIdentityLock(ctx, id, func(tx pgx.Tx) error {
		var generation uuid.UUID
		var access, refresh, config []byte
		e := tx.QueryRow(ctx, `SELECT authorization_id,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3 FOR UPDATE`, id.UserID, id.CallingManagerID, id.TokenName).Scan(&generation, &access, &refresh, &config)
		if e != nil && e != pgx.ErrNoRows {
			return e
		}
		tokenFound := e == nil
		if expected != nil && (!tokenFound || *expected != generation) {
			return ErrNotFound
		}
		if tokenFound {
			found = true
			var cfg refreshConfiguration
			if e = s.open(id, generation, "refresh_config", config, &cfg); e != nil {
				result.Revocation = "unavailable"
			} else if cfg.RevocationURL == "" {
				result.Revocation = "unsupported"
			} else {
				credential := access
				field, hint := "access", "access_token"
				if len(refresh) > 0 {
					credential = refresh
					field = "refresh"
					hint = "refresh_token"
				}
				plain, openErr := s.openSecret(id, generation, field, credential)
				if openErr != nil {
					result.Revocation = "unavailable"
				} else {
					result.Revocation = revocationResult(ctx, cfg, plain, hint)
				}
			}
		}
		stateTag, e := tx.Exec(ctx, `UPDATE oauth_states SET phase='cancelled',launch_digest=NULL,browser_digest=NULL,flow_ciphertext=NULL,updated_at=now() WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3 AND phase IN ('pending','browser_bound','exchanging')`, id.UserID, id.CallingManagerID, id.TokenName)
		if e != nil {
			return e
		}
		result.PendingAuthorizationCancelled = stateTag.RowsAffected() > 0
		found = found || result.PendingAuthorizationCancelled
		if tokenFound {
			_, e = tx.Exec(ctx, `DELETE FROM oauth_tokens WHERE authorization_id=$1`, generation)
			if e != nil {
				return e
			}
			result.Removed = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return result, nil
}
func revocationResult(ctx context.Context, cfg refreshConfiguration, token []byte, hint string) string {
	endpoint, err := url.Parse(cfg.RevocationURL)
	if err != nil {
		return "unavailable"
	}
	form := url.Values{"token": {string(token)}, "token_type_hint": {hint}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return "unavailable"
	}
	if cfg.Authentication == ClientSecretBasic {
		req.SetBasicAuth(cfg.ClientID, cfg.ClientSecret)
	} else {
		form.Set("client_id", cfg.ClientID)
		if cfg.Authentication == ClientSecretPost {
			form.Set("client_secret", cfg.ClientSecret)
		}
	}
	req.Body = io.NopCloser(strings.NewReader(form.Encode()))
	req.ContentLength = int64(len(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := PublicHTTPSClient(nil)
	client.Timeout = 5 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "revoked"
	}
	return "unavailable"
}

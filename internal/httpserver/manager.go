package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/commander"
	oauthmanager "github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
	"github.com/google/uuid"
)

type TokenInspector interface {
	InspectManagerToken(context.Context, string) (commander.InspectedManagerToken, error)
}
type AttemptReader interface {
	Attempt(context.Context, string, uuid.UUID, uuid.UUID) (oauthmanager.AuthorizationAttempt, error)
}

type ManagerHandler struct {
	Service         *oauthmanager.AuthorizationService
	Inspector       TokenInspector
	CallbackBaseURL string
	Static          http.Handler
	Attempts        AttemptReader
}

func NewManagerHandler(service *oauthmanager.AuthorizationService, inspector TokenInspector, callbackBaseURL string) *ManagerHandler {
	handler := &ManagerHandler{Service: service, Inspector: inspector, CallbackBaseURL: callbackBaseURL, Static: http.FileServer(http.FS(managerAssets()))}
	if service != nil {
		handler.Attempts = service
	}
	return handler
}

func (h *ManagerHandler) Ready() bool { return h.Service != nil && h.Inspector != nil }

func (h *ManagerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/oauth/") || r.URL.Path == "/api/v1/oauth" {
		h.management(w, r)
		return
	}
	if r.Method != http.MethodGet || r.URL.Path == "/oauth/callback" || strings.HasPrefix(r.URL.Path, "/oauth/callback/") || strings.HasPrefix(r.URL.Path, "/commander/extensions") {
		http.NotFound(w, r)
		return
	}
	// A missing static path is a 404; this is not a broad SPA fallback.
	h.Static.ServeHTTP(w, r)
}

func (h *ManagerHandler) management(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	user, err := h.authenticate(r)
	if err != nil {
		if errors.Is(err, commander.ErrIdentityMappingUnsupported) || errors.Is(err, commander.ErrInspectionUnavailable) {
			writeError(w, 503, "identity_verification_unavailable", "Commander could not verify the human identity")
		} else {
			writeError(w, 401, "unauthenticated", "Manager token is invalid")
		}
		return
	}
	if user.UserID == "" {
		writeError(w, 503, "identity_verification_unavailable", "Commander could not verify the human identity")
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/oauth/config":
		_ = json.NewEncoder(w).Encode(map[string]string{"callback_base_url": h.CallbackBaseURL})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/oauth/authorization-attempts/"):
		id, parseErr := uuid.Parse(strings.TrimPrefix(r.URL.Path, "/api/v1/oauth/authorization-attempts/"))
		managerID, managerErr := uuid.Parse(r.URL.Query().Get("calling_manager_id"))
		if parseErr != nil || managerErr != nil {
			writeError(w, 400, "invalid_request", "Authorization attempt is invalid")
			return
		}
		if h.Attempts == nil {
			writeError(w, 503, "unavailable", "Authorization status is unavailable")
			return
		}
		attempt, attemptErr := h.Attempts.Attempt(r.Context(), user.UserID, managerID, id)
		if errors.Is(attemptErr, oauthmanager.ErrNotFound) {
			writeError(w, 404, "not_found", "Authorization attempt was not found")
			return
		}
		if attemptErr != nil {
			writeError(w, 500, "internal_error", "Authorization attempt could not be loaded")
			return
		}
		_ = json.NewEncoder(w).Encode(attempt)
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/oauth/authorizations":
		limit := 50
		if value := r.URL.Query().Get("limit"); value != "" {
			parsed, e := strconv.Atoi(value)
			if e != nil || parsed < 1 || parsed > 100 {
				writeError(w, 400, "invalid_request", "Invalid page size")
				return
			}
			limit = parsed
		}
		page, e := h.Service.ListUserAuthorizations(r.Context(), user.UserID, limit, r.URL.Query().Get("cursor"))
		if e != nil {
			writeError(w, 400, "invalid_request", "Invalid page request")
			return
		}
		_ = json.NewEncoder(w).Encode(page)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/oauth/authorizations/"):
		id, parseErr := uuid.Parse(strings.TrimPrefix(r.URL.Path, "/api/v1/oauth/authorizations/"))
		if parseErr != nil {
			http.NotFound(w, r)
			return
		}
		result, e := h.Service.RemoveUserAuthorization(r.Context(), user.UserID, id)
		if errors.Is(e, oauthmanager.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if e != nil {
			writeError(w, 500, "internal_error", "Authorization could not be removed")
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	default:
		http.NotFound(w, r)
	}
}

func (h *ManagerHandler) authenticate(r *http.Request) (commander.InspectedManagerToken, error) {
	if h.Inspector == nil {
		return commander.InspectedManagerToken{}, commander.ErrInspectionUnavailable
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return commander.InspectedManagerToken{}, commander.ErrInvalidManagerToken
	}
	return h.Inspector.InspectManagerToken(r.Context(), strings.TrimPrefix(auth, "Bearer "))
}

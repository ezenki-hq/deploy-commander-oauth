package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/commander"
	oauthmanager "github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
	"github.com/google/uuid"
)

type TokenCommands interface {
	GetToken(context.Context, oauthmanager.Identity, string) (any, error)
	GetTokenStatus(context.Context, oauthmanager.Identity, string) (any, error)
	ListTokens(context.Context, oauthmanager.Identity, int, string) (any, error)
	RemoveToken(context.Context, oauthmanager.Identity, string) (any, error)
}
type ExtensionHandler struct {
	Auth         *oauthmanager.AuthorizationService
	Tokens       TokenCommands
	Verification commander.Config
}

func (h *ExtensionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeError(w, 415, "unsupported_media_type", "Expected application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, commander.MaxExtensionBody+1))
	if err != nil {
		writeError(w, 413, "payload_too_large", "Request body is too large")
		return
	}
	if len(body) > commander.MaxExtensionBody {
		writeError(w, 413, "payload_too_large", "Request body is too large")
		return
	}
	env, err := commander.VerifyExtension(r.Context(), body, r.Header.Get("X-Commander-Extension-Signature"), h.Verification)
	if err != nil {
		if errors.Is(err, commander.ErrHumanIdentityRequired) {
			writeError(w, 403, "human_identity_required", "A verified human identity is required")
		} else if errors.Is(err, commander.ErrReplayed) {
			writeError(w, 409, "request_replayed", "Request was already processed")
		} else if errors.Is(err, commander.ErrReplayUnavailable) {
			writeError(w, 503, "unavailable", "The OAuth service is unavailable")
		} else {
			writeError(w, 401, "unauthenticated", "Request authentication failed")
		}
		return
	}
	identity := oauthmanager.Identity{UserID: env.User.ID, CallingManagerID: env.CallingManagerID}
	response, status, err := h.dispatch(r.Context(), identity, env.Metadata)
	if err != nil {
		originalStatus := status
		status = 400
		response = errorDTO{"invalid_request", "Request is invalid"}
		if errors.Is(err, oauthmanager.ErrNotFound) {
			status = 404
			response = errorDTO{"not_found", "Authorization was not found"}
		} else if errors.Is(err, oauthmanager.ErrExpired) {
			status = 410
			response = errorDTO{"authorization_expired", "Authorization has expired"}
		} else if errors.Is(err, oauthmanager.ErrAlreadyHandled) {
			status = 409
			response = errorDTO{"authorization_not_pending", "Authorization is no longer pending"}
		} else if errors.Is(err, oauthmanager.ErrReauthorizationRequired) {
			status = 409
			response = errorDTO{"reauthorization_required", "Authorization requires the user to reconnect"}
		} else if errors.Is(err, oauthmanager.ErrRefreshRetryable) {
			status = 503
			w.Header().Set("Retry-After", "60")
			response = errorDTO{"refresh_retryable", "The provider is temporarily unavailable"}
		} else if originalStatus == 503 {
			status = 503
			response = errorDTO{"unavailable", "The OAuth service is unavailable"}
		}
	}
	w.WriteHeader(status)
	if status >= 400 {
		_ = json.NewEncoder(w).Encode(errorResponse{Error: response.(errorDTO)})
	} else {
		_ = json.NewEncoder(w).Encode(response)
	}
}

type errorDTO struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type errorResponse struct {
	Error errorDTO `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: errorDTO{code, message}})
}
func (h *ExtensionHandler) dispatch(ctx context.Context, id oauthmanager.Identity, metadata map[string]json.RawMessage) (any, int, error) {
	raw, ok := metadata["operation"]
	if !ok {
		return nil, 400, errors.New("operation required")
	}
	var operation string
	if json.Unmarshal(raw, &operation) != nil {
		return nil, 400, errors.New("invalid operation")
	}
	switch operation {
	case "get_authorization_url":
		var req oauthmanager.AuthorizationInput
		if err := decodeMetadata(metadata, &req); err != nil {
			return nil, 400, err
		}
		start, err := h.Auth.Initiate(ctx, id, req)
		return start, 200, err
	case "cancel_authorization":
		var req struct {
			ID string `json:"authorization_id"`
		}
		if err := decodeMetadata(metadata, &req); err != nil {
			return nil, 400, err
		}
		attempt, err := uuid.Parse(req.ID)
		if err != nil {
			return nil, 400, err
		}
		err = h.Auth.CancelOwned(ctx, id, attempt)
		return map[string]bool{"cancelled": err == nil}, 200, err
	case "get_token", "get_token_status", "remove_token":
		var req struct {
			Name string `json:"token_name"`
		}
		if err := decodeMetadata(metadata, &req); err != nil {
			return nil, 400, err
		}
		id.TokenName = req.Name
		if h.Tokens == nil {
			return nil, 503, errors.New("token service unavailable")
		}
		var out any
		var err error
		switch operation {
		case "get_token":
			out, err = h.Tokens.GetToken(ctx, id, req.Name)
		case "get_token_status":
			out, err = h.Tokens.GetTokenStatus(ctx, id, req.Name)
		case "remove_token":
			out, err = h.Tokens.RemoveToken(ctx, id, req.Name)
		}
		return out, 200, err
	case "list_tokens":
		var req struct {
			Limit  int    `json:"limit,omitempty"`
			Cursor string `json:"cursor,omitempty"`
		}
		if err := decodeMetadata(metadata, &req); err != nil {
			return nil, 400, err
		}
		if h.Tokens == nil {
			return nil, 503, errors.New("token service unavailable")
		}
		out, err := h.Tokens.ListTokens(ctx, id, req.Limit, req.Cursor)
		return out, 200, err
	default:
		return nil, 400, errors.New("unknown operation")
	}
}
func decodeMetadata(metadata map[string]json.RawMessage, out any) error {
	clean := make(map[string]json.RawMessage, len(metadata))
	for key, value := range metadata {
		if key != "operation" {
			clean[key] = value
		}
	}
	data, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}

package httpserver

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"strings"

	oauthmanager "github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
)

type PublicHandler struct {
	Service   *oauthmanager.AuthorizationService
	ManagerID string
}

func (h *PublicHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/oauth/callback" {
		if h.Service == nil {
			http.Error(w, "not ready", 503)
			return
		}
		w.Header().Set("X-OAuth-Manager-ID", h.ManagerID)
		w.WriteHeader(204)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/oauth/callback/start/") && r.Method == http.MethodGet {
		h.start(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/oauth/callback/return/") && r.Method == http.MethodGet {
		h.callback(w, r)
		return
	}
	http.NotFound(w, r)
}
func (h *PublicHandler) start(w http.ResponseWriter, r *http.Request) {
	launch := strings.TrimPrefix(r.URL.Path, "/oauth/callback/start/")
	if launch == "" || strings.Contains(launch, "/") {
		http.NotFound(w, r)
		return
	}
	provider, cookieName, cookie, err := h.Service.Start(r.Context(), launch)
	if err != nil {
		publicError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: cookie, Path: "/oauth/callback/return/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 900})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("<!doctype html><html><head><meta name=\"referrer\" content=\"no-referrer\"><title>Continue authorization</title></head><body><main><h1>Continue to your provider</h1><p>Continue to the service to approve access.</p><a rel=\"noreferrer noopener\" href=\"" + html.EscapeString(provider) + "\">Continue</a></main></body></html>"))
}
func (h *PublicHandler) callback(w http.ResponseWriter, r *http.Request) {
	binding := strings.TrimPrefix(r.URL.Path, "/oauth/callback/return/")
	if binding == "" || strings.Contains(binding, "/") {
		http.Error(w, "invalid callback", 400)
		return
	}
	q := r.URL.Query()
	if len(q["state"]) != 1 || len(q["code"]) > 1 || len(q["error"]) > 1 || len(q["iss"]) > 1 || ((len(q["code"]) == 1) == (len(q["error"]) == 1)) {
		http.Error(w, "invalid callback", 400)
		return
	}
	for key := range q {
		if key != "state" && key != "code" && key != "error" && key != "iss" {
			http.Error(w, "invalid callback", 400)
			return
		}
	}
	state := q.Get("state")
	cookieName, err := h.Service.BrowserCookieName(r.Context(), state)
	if err != nil {
		publicError(w, r, err)
		return
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		http.Error(w, "invalid callback", 400)
		return
	}
	code := q.Get("code")
	providerError := q.Get("error")
	attempt, err := h.Service.Callback(r.Context(), binding, state, cookie.Value, code, providerError, q.Get("iss"))
	if err != nil {
		if attempt.Status == "failed" {
			completionPage(w, "Authorization could not be completed", http.StatusBadGateway, attempt.AuthorizationID)
			return
		}
		if err == oauthmanager.ErrNotFound {
			http.Error(w, "invalid callback", http.StatusBadRequest)
		} else {
			publicError(w, r, err)
		}
		return
	}
	title := "Authorization complete"
	if attempt.Status == "denied" {
		title = "Authorization was denied"
	}
	completionPage(w, title, http.StatusOK, attempt.AuthorizationID)
}

func completionPage(w http.ResponseWriter, title string, status int, attemptID any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"referrer\" content=\"no-referrer\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>%s</title></head><body><main><h1>%s</h1><p>You can close this page.</p><p>Authorization reference: %s</p></main><script>history.replaceState(null,\"\",location.pathname)</script></body></html>", html.EscapeString(title), html.EscapeString(title), html.EscapeString(fmt.Sprint(attemptID)))
}
func publicError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == oauthmanager.ErrNotFound:
		http.NotFound(w, r)
	case err == oauthmanager.ErrExpired:
		http.Error(w, "authorization expired", http.StatusGone)
	case err == oauthmanager.ErrAlreadyHandled:
		http.Error(w, "authorization already handled", http.StatusGone)
	default:
		http.Error(w, "authorization could not be completed", http.StatusBadGateway)
	}
}

var _ context.Context

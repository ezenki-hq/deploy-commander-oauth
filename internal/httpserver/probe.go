package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

func RunProbe(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "bootstrap":
		// Deploy Commander applies runner-role save_secrets before starting services.
		return nil
	case len(args) == 1 && args[0] == "probe":
		port := 8080
		if raw := os.Getenv("OAUTH_MANAGER_PORT"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return errors.New("invalid manager port")
			}
			port = parsed
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/healthz", port), nil)
		if err != nil {
			return err
		}
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return errors.New("manager health check failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			return errors.New("manager health check failed")
		}
		return nil
	case len(args) == 3 && args[0] == "probe-public":
		u, err := url.Parse(args[1])
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/oauth/callback" || u.RawPath != "" {
			return errors.New("invalid public callback URL")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return errors.New("public callback check failed")
		}
		client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			return errors.New("public callback check failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent || resp.Header.Get("X-OAuth-Manager-ID") != args[2] {
			return errors.New("public callback identity check failed")
		}
		return nil
	default:
		return errors.New("invalid probe command")
	}
}

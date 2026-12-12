package main

import (
	"context"
	"fmt"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/commander"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/httpserver"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/jobs"
	oauthmanager "github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/secure"
	"github.com/google/uuid"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
)

func main() {
	if len(os.Args) >= 2 && (os.Args[1] == "probe" || os.Args[1] == "probe-public" || os.Args[1] == "bootstrap") {
		if err := httpserver.RunProbe(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 2 || (os.Args[1] != "migrate" && os.Args[1] != "serve") {
		fmt.Fprintln(os.Stderr, "usage: oauth-server migrate|serve|probe|probe-public <url> <manager-id>|bootstrap")
		os.Exit(2)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(2)
	}
	store, err := storage.Open(context.Background(), storage.Config{DatabaseURL: dsn})
	if err == nil && os.Args[1] == "migrate" {
		defer store.Close()
		err = store.Migrate(context.Background())
	}
	if err == nil && os.Args[1] == "serve" {
		defer store.Close()
		err = serve(store)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "oauth server operation failed:", err)
		os.Exit(1)
	}
}

func serve(store *storage.Store) error {
	encKey, err := secure.ParseKey(os.Getenv("OAUTH_ENCRYPTION_KEY"))
	if err != nil {
		return err
	}
	managerID, err := uuid.Parse(os.Getenv("OAUTH_MANAGER_ID"))
	if err != nil || managerID == uuid.Nil {
		return fmt.Errorf("OAUTH_MANAGER_ID must be a UUID")
	}
	port := func(key string, def int) (int, error) {
		v := os.Getenv(key)
		if v == "" {
			return def, nil
		}
		n, e := strconv.Atoi(v)
		return n, e
	}
	defaults := httpserver.DefaultPorts()
	mp, err := port("OAUTH_MANAGER_PORT", defaults.Manager)
	if err != nil {
		return err
	}
	ep, err := port("OAUTH_EXTENSION_PORT", defaults.Extension)
	if err != nil {
		return err
	}
	cp, err := port("OAUTH_CALLBACK_PORT", defaults.Callback)
	if err != nil {
		return err
	}
	ports := httpserver.Ports{Manager: mp, Extension: ep, Callback: cp}
	if err = ports.Validate(); err != nil {
		return err
	}
	origin := os.Getenv("OAUTH_PUBLIC_ORIGIN")
	if err := oauthmanager.ValidatePublicOrigin(origin); err != nil {
		return fmt.Errorf("OAUTH_PUBLIC_ORIGIN is invalid")
	}
	allowed := []string{}
	for _, u := range strings.Split(os.Getenv("OAUTH_ALLOWED_RETURN_URLS"), ",") {
		if strings.TrimSpace(u) != "" {
			allowed = append(allowed, strings.TrimSpace(u))
		}
	}
	ttl := 15 * time.Minute
	if configured := os.Getenv("OAUTH_STATE_TTL"); configured != "" {
		ttl, err = time.ParseDuration(configured)
		if err != nil || ttl <= 0 || ttl > 24*time.Hour {
			return fmt.Errorf("OAUTH_STATE_TTL is invalid")
		}
	}
	service := &oauthmanager.AuthorizationService{Store: store, EncryptionKey: encKey, PublicOrigin: origin, AllowedReturnURLs: allowed, StateTTL: ttl}
	workerClient, err := jobs.NewWorkerClient(store.Pool(), service)
	if err != nil {
		return err
	}
	workerCtx, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()
	if err = jobs.StartWorker(workerCtx, workerClient); err != nil {
		return err
	}
	extension := &httpserver.ExtensionHandler{Auth: service, Tokens: service, Verification: commander.Config{SigningKey: []byte(os.Getenv("COMMANDER_EXTENSION_SIGNING_KEY")), ExtensionManagerID: managerID, Replay: store}}
	public := &httpserver.PublicHandler{Service: service, ManagerID: managerID.String()}
	commanderAPIURL := os.Getenv("COMMANDER_API_URL")
	if err := commander.ValidateInspectionURL(commanderAPIURL); err != nil {
		return err
	}
	inspector := &commander.ManagerTokenInspector{APIURL: commanderAPIURL, ManagerID: managerID.String(), SubjectIsUserID: os.Getenv("COMMANDER_INSPECT_SUBJECT_IS_USER_ID") == "true"}
	manager := httpserver.NewManagerHandler(service, inspector, origin+"/oauth/callback")
	managerMux, extensionMux, publicMux, err := httpserver.NewRouters(ports, httpserver.Handlers{Manager: manager, Management: manager, Extension: extension, Public: public})
	if err != nil {
		return err
	}
	servers := []*http.Server{{Addr: httpserver.PortAddress(mp), Handler: managerMux, ReadHeaderTimeout: 5 * time.Second}, {Addr: httpserver.PortAddress(ep), Handler: extensionMux, ReadHeaderTimeout: 5 * time.Second}, {Addr: httpserver.PortAddress(cp), Handler: publicMux, ReadHeaderTimeout: 5 * time.Second}}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, len(servers))
	for _, server := range servers {
		s := server
		go func() {
			e := s.ListenAndServe()
			if e != nil && e != http.ErrServerClosed {
				errCh <- e
			}
		}()
	}
	select {
	case <-ctx.Done():
	case err = <-errCh:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stopWorkers()
	_ = workerClient.Stop(shutdown)
	for _, server := range servers {
		_ = server.Shutdown(shutdown)
	}
	return err
}

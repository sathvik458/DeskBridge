// Command deskbridge-server is the Deskbridge backend.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	// Class times are kept in the tutor's own zone, and a slim container image may
	// not ship a zone database, so the server carries its own.
	_ "time/tzdata"

	"github.com/sathvik458/deskbridge/backend/internal/config"
	"github.com/sathvik458/deskbridge/backend/internal/database"
	"github.com/sathvik458/deskbridge/backend/internal/httpapi"
	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/metrics"
	"github.com/sathvik458/deskbridge/backend/internal/store"
	"github.com/sathvik458/deskbridge/backend/internal/vault"
	"github.com/sathvik458/deskbridge/backend/internal/worker"
)

// version is overwritten at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "deskbridge: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	startedAt := time.Now()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	log := newLogger(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := database.Open(ctx, cfg.DatabasePath, cfg.BusyTimeout)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer db.Close()

	log.Info("database opened", "path", cfg.DatabasePath)

	if err := database.Migrate(ctx, db, log); err != nil {
		return fmt.Errorf("migrating database: %w", err)
	}

	dataStore := store.New(db)

	shared, err := vault.Open(cfg.FilesPath)
	if err != nil {
		return fmt.Errorf("opening the file vault: %w", err)
	}

	log.Info("file vault ready", "path", shared.Root())

	feed := live.NewFeed(log)

	settings := httpapi.Settings{
		Version:       version,
		StartedAt:     startedAt,
		AllowedOrigin: cfg.AllowedOrigin,
		SecureCookies: cfg.SecureCookies,
		MetricsToken:  cfg.MetricsToken,
	}

	api := httpapi.NewServer(log, settings,
		httpapi.Stores{
			Devices:   dataStore,
			Sessions:  dataStore,
			Goals:     dataStore,
			Messages:  dataStore,
			Files:     dataStore,
			Board:     dataStore,
			Users:     dataStore,
			Logins:    dataStore,
			Insights:  dataStore,
			Focus:     dataStore,
			Notices:   dataStore,
			Roster:    dataStore,
			Classes:   dataStore,
			Materials: dataStore,
			Payments:  dataStore,
			Workspace: dataStore,
			Classwork: dataStore,
		}, shared, feed)

	watchPool(api.Metrics(), db)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           secureHeaders(withFrontend(api.Routes(), cfg.WebPath, log)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Shutdown waits for every handler to return, and a live stream only returns
	// when its feed closes.
	srv.RegisterOnShutdown(feed.Close)

	presence := worker.NewPresence(dataStore, dataStore, log, cfg.SweepInterval, cfg.DeviceTimeout)
	presence.AlsoSweep(dataStore, shared, api, dataStore)

	bell := worker.NewBell(dataStore, api, log, 20*time.Second)
	bell.AlsoDo(api.SweepClasswork)

	var background sync.WaitGroup
	background.Add(2)

	go func() {
		defer background.Done()
		presence.Run(ctx)
	}()

	go func() {
		defer background.Done()
		bell.Run(ctx)
	}()

	serverErr := make(chan error, 1)

	go func() {
		log.Info("server starting",
			"addr", cfg.ListenAddr,
			"version", version,
			"log_level", cfg.LogLevel,
		)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}

		serverErr <- nil
	}()

	select {
	case err := <-serverErr:
		stop()
		background.Wait()
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
		return nil

	case <-ctx.Done():
		log.Info("shutdown signal received", "grace", cfg.ShutdownGrace.String())
	}

	// Fresh context: ctx is already cancelled, which would abort in-flight work.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
	defer cancel()

	shutErr := srv.Shutdown(shutdownCtx)

	// Waited for on both paths, so the database is never closed under a sweep that
	// is still running.
	background.Wait()

	if shutErr != nil {
		return fmt.Errorf("graceful shutdown timed out after %s: %w", cfg.ShutdownGrace, shutErr)
	}

	log.Info("server stopped cleanly", "uptime", time.Since(startedAt).Round(time.Second).String())
	return nil
}

// withFrontend serves the built dashboard from the same address as the API, so a
// browser needs one URL and nobody has to run the Vite dev server to use the app.
// Without a build it says so and carries on, because the API alone is still useful.
func withFrontend(api http.Handler, dir string, log *slog.Logger) http.Handler {
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		log.Warn("no built frontend found, serving the API only", "path", dir)
		return api
	}

	root := http.NewServeMux()
	root.Handle("/api/", api)
	root.Handle("/health", api)
	root.Handle("/", http.FileServer(http.Dir(dir)))

	log.Info("serving the frontend", "path", dir)

	return root
}

// The page only ever talks to its own origin, Google Fonts aside. frame-ancestors
// lets the app frame its own PDFs but stops other sites framing it for clickjacking.
const pagePolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src https://fonts.gstatic.com; img-src 'self' data:; media-src 'self' blob:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'"

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", pagePolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(self), microphone=(self), display-capture=(self), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// watchPool exposes the database pool. SQLite has one writer, so a rising wait
// count is the first sign the server needs more than one small machine.
func watchPool(reg *metrics.Registry, db *sql.DB) {
	stat := func(read func(sql.DBStats) float64) func() float64 {
		return func() float64 { return read(db.Stats()) }
	}
	reg.Gauge("deskbridge_db_open_connections", "Connections open to the database.", stat(func(s sql.DBStats) float64 { return float64(s.OpenConnections) }))
	reg.Gauge("deskbridge_db_in_use", "Connections busy with a query.", stat(func(s sql.DBStats) float64 { return float64(s.InUse) }))
	reg.Gauge("deskbridge_db_waits_total", "Times a request had to wait for a free connection.", stat(func(s sql.DBStats) float64 { return float64(s.WaitCount) }))
	reg.Gauge("deskbridge_db_wait_seconds_total", "Time spent waiting for a free connection.", stat(func(s sql.DBStats) float64 { return s.WaitDuration.Seconds() }))
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level

	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})

	return slog.New(handler)
}

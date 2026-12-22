package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"musitify/internal/auth"
	"musitify/internal/config"
	"musitify/internal/handler"
	"musitify/internal/service"
	"musitify/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Println(err)
		os.Exit(1)
	}
}

func run() error {
	// All timestamps are millis since epoch, UTC.
	time.Local = time.UTC

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return err
	}

	authSvc := auth.New(db, auth.Options{AllowSignup: cfg.AllowSignup})
	go cleanupSessions(ctx, authSvc)

	mux := http.NewServeMux()
	handler.Register(mux, service.New(db.Library()), authSvc, handler.Options{TrustProxy: cfg.TrustProxy})

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler.Logging(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	errc := make(chan error, 1)
	go func() {
		log.Printf("listening on %s (signup %s)", cfg.Addr, map[bool]string{true: "open", false: "closed"}[cfg.AllowSignup])
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// cleanupSessions deletes expired device sessions once an hour.
func cleanupSessions(ctx context.Context, a *auth.Service) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := a.CleanupExpired(ctx); err != nil {
			if ctx.Err() == nil {
				log.Printf("session cleanup: %v", err)
			}
		} else if n > 0 {
			log.Printf("session cleanup: removed %d expired sessions", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

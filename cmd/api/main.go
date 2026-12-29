package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var databaseURL string
	if path := os.Getenv("DATABASE_URL_FILE"); path != "" {
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		databaseURL = strings.TrimSpace(string(content))
		if databaseURL == "" {
			return errors.New("DATABASE_URL_FILE is empty")
		}
	}

	// An empty URL lets pgx use the standard PG* environment variables in development.
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer db.Close()

	r := chi.NewRouter()
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	frontendOrigin := os.Getenv("FRONTEND_ORIGIN")
	login, err := loginEnvironment(frontendOrigin)
	if err != nil {
		return err
	}
	if err = configureLogin(ctx, r, db, login, &http.Client{Timeout: 6 * time.Second}); err != nil {
		return err
	}
	if login.Issuer == "" {
		// Let the configured frontend distinguish an unconfigured installation from an expired session.
		disabled := individualLogin{config: login}
		r.Method(http.MethodGet, "/auth/session", disabled.origins(http.NotFoundHandler()))
	}
	mountDemo(ctx, r, db, frontendOrigin)
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" && origin == frontendOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	server := &http.Server{
		Addr:              ":8080",
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("HTTP listening on %s", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

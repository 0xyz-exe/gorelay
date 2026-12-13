package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/0xyz-exe/gorelay/internal/httpapi"
	signatureutil "github.com/0xyz-exe/gorelay/internal/signature"
	"github.com/0xyz-exe/gorelay/internal/store"
	"github.com/0xyz-exe/gorelay/internal/worker"
)

func signature(secret []byte, timestamp string, body []byte) string {
	return signatureutil.Sign(secret, timestamp, body)
}
func verifySignature(secret []byte, timestamp string, body []byte, supplied string, now time.Time, tolerance time.Duration) error {
	return signatureutil.Verify(secret, timestamp, body, supplied, now, tolerance)
}

func bootstrap() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dsn, key, name := os.Getenv("DATABASE_URL"), os.Getenv("GORELAY_BOOTSTRAP_API_KEY"), os.Getenv("GORELAY_BOOTSTRAP_TENANT")
	if dsn == "" || key == "" || name == "" {
		return errors.New("DATABASE_URL, GORELAY_BOOTSTRAP_API_KEY and GORELAY_BOOTSTRAP_TENANT are required")
	}
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		return err
	}
	_, err = db.BootstrapTenant(ctx, name, []byte(key))
	return err
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "bootstrap" {
		if err := bootstrap(); err != nil {
			fmt.Fprintln(os.Stderr, "bootstrap failed")
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dsn := os.Getenv("DATABASE_URL")
	keyHex := os.Getenv("GORELAY_ENCRYPTION_KEY")
	if dsn == "" || keyHex == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL and GORELAY_ENCRYPTION_KEY are required")
		os.Exit(1)
	}
	secretKey, err := store.ParseEncryptionKey(keyHex)
	if err != nil {
		fmt.Fprintln(os.Stderr, "GORELAY_ENCRYPTION_KEY must contain a 32-byte hex key")
		os.Exit(1)
	}
	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	db, err := store.Open(dbCtx, dsn)
	if err == nil {
		err = db.Migrate(dbCtx)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "database initialization failed")
		os.Exit(1)
	}
	defer db.Close()
	maxAttempts := 8
	if raw := os.Getenv("GORELAY_MAX_ATTEMPTS"); raw != "" {
		if n, e := strconv.Atoi(raw); e == nil && n > 0 && n <= 100 {
			maxAttempts = n
		} else {
			fmt.Fprintln(os.Stderr, "invalid GORELAY_MAX_ATTEMPTS")
			os.Exit(1)
		}
	}

	if key, name := os.Getenv("GORELAY_BOOTSTRAP_API_KEY"), os.Getenv("GORELAY_BOOTSTRAP_TENANT"); key != "" || name != "" {
		if key == "" || name == "" {
			fmt.Fprintln(os.Stderr, "bootstrap tenant and key must both be set")
			os.Exit(1)
		}
		if _, err = db.BootstrapTenant(ctx, name, []byte(key)); err != nil {
			fmt.Fprintln(os.Stderr, "initial tenant setup failed")
			os.Exit(1)
		}
	}
	workerService := &worker.Worker{Repo: db, EncryptionKey: secretKey, MaxAttempts: maxAttempts}
	go func() {
		if e := workerService.Run(ctx); e != nil && !errors.Is(e, context.Canceled) {
			fmt.Fprintln(os.Stderr, "delivery worker stopped")
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if db.Ping(ctx) != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	apiHandler := httpapi.New(db, secretKey)
	mux.Handle("/v1/", apiHandler)
	mux.Handle("/", apiHandler)
	addr := os.Getenv("GORELAY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Fprintf(os.Stderr, "GoRelay HTTP listening on %s\n", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "http server failed")
		os.Exit(1)
	}
}

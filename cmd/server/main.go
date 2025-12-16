package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"FinanceX/internal/api"
	"FinanceX/internal/store"
	"github.com/DataDog/dd-trace-go/v2/ddtrace/tracer"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	cfg := api.Config{JWTSecret: os.Getenv("JWT_SECRET"), MetricsToken: os.Getenv("METRICS_TOKEN"), Tracing: os.Getenv("DD_TRACE_ENABLED") == "true"}
	if len(cfg.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	db, err := store.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = store.Migrate(db); err != nil {
		return err
	}
	if cfg.Tracing {
		if err = tracer.Start(tracer.WithService("financex")); err != nil {
			return err
		}
		defer tracer.Stop()
		if err = api.InstrumentDB(db); err != nil {
			return err
		}
	}
	app, err := api.New(db, cfg)
	if err != nil {
		return err
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	srv := &http.Server{Addr: addr, Handler: app.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	go func() { slog.Info("FinanceX listening", "address", addr); errs <- srv.ListenAndServe() }()
	select {
	case err = <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

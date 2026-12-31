// Command lb runs the HTTP load balancer.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"loadbalancer/internal/admin"
	"loadbalancer/internal/backend"
	"loadbalancer/internal/balancer"
	"loadbalancer/internal/config"
	"loadbalancer/internal/health"
	"loadbalancer/internal/pool"
	"loadbalancer/internal/proxy"
)

func main() {
	cfgPath := flag.String("config", "config.json", "path to the JSON config file")
	debug := flag.Bool("debug", false, "log every failed health check")
	flag.Parse()

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))

	if err := run(*cfgPath, log); err != nil {
		log.Error("load balancer stopped", "err", err)
		os.Exit(1)
	}
}

func run(cfgPath string, log *slog.Logger) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}

	backends := make([]*backend.Backend, 0, len(cfg.Backends))
	for _, raw := range cfg.Backends {
		b, err := backend.New(raw)
		if err != nil {
			return err
		}
		backends = append(backends, b)
	}

	strategy, err := balancer.New(cfg.Strategy)
	if err != nil {
		return err
	}

	p := pool.New(backends)
	handler := proxy.New(p, strategy, cfg.MaxRetries, log)
	checker := health.New(p, health.Config{
		Path:               cfg.HealthCheck.Path,
		Interval:           cfg.HealthCheck.Interval.Duration,
		Timeout:            cfg.HealthCheck.Timeout.Duration,
		UnhealthyThreshold: cfg.HealthCheck.UnhealthyThreshold,
		HealthyThreshold:   cfg.HealthCheck.HealthyThreshold,
	}, log)

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithCancel(sigCtx)
	defer cancel()

	servers := []*http.Server{
		{Addr: cfg.Listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second},
		{Addr: cfg.AdminListen, Handler: admin.NewMux(p, handler, strategy.Name()), ReadHeaderTimeout: 10 * time.Second},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		checker.Run(ctx)
	}()

	errCh := make(chan error, len(servers))
	for _, srv := range servers {
		go func() {
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("server on %s: %w", srv.Addr, err)
			}
		}()
	}

	log.Info("load balancer started",
		"listen", cfg.Listen,
		"admin", cfg.AdminListen,
		"strategy", strategy.Name(),
		"backends", len(backends))

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case runErr = <-errCh:
	}
	cancel() // stops the health checkers

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	for _, srv := range servers {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("shutdown", "addr", srv.Addr, "err", err)
		}
	}
	wg.Wait()
	return runErr
}

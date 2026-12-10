// Command pulseboard runs the local project, ticket, time and analytics app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"pulseboard/internal/server"
	"pulseboard/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pulseboard:", err)
		os.Exit(1)
	}
}

func defaultDataDir() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "pulseboard")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, ".local", "share", "pulseboard")
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8787", "listen address (keep it on loopback: there is no login)")
	data := flag.String("data", defaultDataDir(), "data directory")
	seed := flag.Bool("seed", false, "fill an empty database with demo data")
	dev := flag.String("dev", "", "project root: serve templates and static files from disk (development)")
	verbose := flag.Bool("v", false, "debug logging")
	flag.Parse()

	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return fmt.Errorf("bad -addr: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("refusing to listen on a non-loopback address: the app has no authentication")
	}

	lvl := slog.LevelInfo
	if *verbose {
		lvl = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))

	if err := os.MkdirAll(*data, 0o700); err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(*data, "pulseboard.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if *seed {
		if err := db.SeedDemo(42); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(db, log, devConfig(*dev)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("pulseboard running", "url", "http://"+*addr, "data", *data)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// devConfig serves the UI from the source tree when -dev is set.
func devConfig(root string) server.Dev {
	if root == "" {
		return server.Dev{}
	}
	return server.Dev{
		Static:      os.DirFS(filepath.Join(root, "internal", "web", "static")),
		TemplateDir: filepath.Join(root, "internal", "ui", "templates"),
	}
}

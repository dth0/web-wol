// Command web-wol serves a web UI for waking machines with Wake-on-LAN.
//
// Configuration comes from the environment:
//
//	WOL_ADDR      listen address (default ":8080")
//	WOL_DB        SQLite database file (default "web-wol.db")
//	WOL_USERNAME  with WOL_PASSWORD, enables basic auth
//	WOL_PASSWORD
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dth0/web-wol/internal/store"
	"github.com/dth0/web-wol/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := cmp.Or(os.Getenv("WOL_ADDR"), ":8080")
	username, password := os.Getenv("WOL_USERNAME"), os.Getenv("WOL_PASSWORD")
	if (username == "") != (password == "") {
		return errors.New("set both WOL_USERNAME and WOL_PASSWORD, or neither")
	}
	if username == "" {
		slog.Warn("authentication is disabled; set WOL_USERNAME and WOL_PASSWORD to enable it")
	}

	st, err := store.Open(ctx, cmp.Or(os.Getenv("WOL_DB"), "web-wol.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	srv := &http.Server{
		Addr:              addr,
		Handler:           web.New(st, username, password).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", addr)

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

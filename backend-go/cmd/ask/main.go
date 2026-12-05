// Command ask runs the ASK v2 API and background workers.
package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/Suthidakhr/ASK/backend-go/internal/config"
	"github.com/Suthidakhr/ASK/backend-go/internal/httpapi"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore default handling so a second Ctrl-C/SIGTERM
	// force-quits during the up-to-20 s drain.
	context.AfterFunc(ctx, stop)
	err := run(ctx, os.Stdout)
	stop()
	if err != nil {
		logx.New(os.Stdout, slog.LevelInfo).Error("service failed", logx.KeyErr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, stdout io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := logx.New(stdout, cfg.LogLevel)
	logger.Info("service configured",
		logx.KeyPort, cfg.Port,
		logx.KeyLogLevel, strings.ToLower(cfg.LogLevel.String()),
	)

	srv := httpapi.NewServer(httpapi.NewHandler(logger, cfg.AllowedOrigins), logger)
	ln, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(cfg.Port)))
	if err != nil {
		return err // already reads "listen tcp :8000: bind: address already in use"
	}
	logger.Info("http server started", logx.KeyAddr, ln.Addr().String())

	return httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout)
}

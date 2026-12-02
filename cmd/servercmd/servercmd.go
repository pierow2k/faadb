// Package servercmd implements the faadb server command and manages the HTTP server lifecycle.
package servercmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/server"
	"github.com/spf13/cobra"
)

const (
	defaultServerAddress  = "0.0.0.0"
	defaultServerPort     = "8080"
	defaultTrustedProxies = "none"
	// gracefulShutdownTimeout is how long in-flight requests may finish before forced closure.
	gracefulShutdownTimeout = 10 * time.Second
	// idleTimeout limits the wait for another request on a keep-alive connection.
	idleTimeout = 30 * time.Second
	// readHeaderTimeout limits how long clients can take to send request headers.
	readHeaderTimeout = 5 * time.Second
	// readTimeout is the default deadline for reading a request, including its body.
	readTimeout = 10 * time.Second
	// writeTimeout is the default deadline for writing a response.
	writeTimeout = 10 * time.Second
)

// config stores the network settings and database override for one server command.
type config struct {
	dbPath         string
	debugMode      bool
	readTimeout    time.Duration
	serverAddress  string
	serverPort     string
	trustedProxies string
	writeTimeout   time.Duration
}

// New returns a server command with independent flag values. It uses
// logger for startup and shutdown and handles SIGINT and SIGTERM while running.
// logger must be non-nil.
func New(logger *slog.Logger) *cobra.Command {
	var cfg config

	command := &cobra.Command{
		Use:   "server",
		Short: "Starts the faadb HTTP API server",
		Long: `The server command starts the faadb HTTP API server.

The server provides a RESTful interface for network lookup operations. It supports
configurable bind address, port, and timeout settings. Trusted proxy configuration
is available for proper client IP extraction when deployed behind a reverse proxy.

The server handles graceful shutdown on SIGINT and SIGTERM signals, allowing
in-flight requests to complete before terminating.`,
		Example: `  faadb server
  faadb server --port 80
  faadb server --address 192.168.1.20 --port 443
  faadb server --trust 192.168.1.0/24,10.0.0.0/8
  faadb server --trust none
  faadb server --debug
  faadb server --read-timeout 30s --write-timeout 30s
`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			databasePath, err := faafile.ResolveDatabasePath(cfg.dbPath, cmd.Flags().Changed("db"))
			if err != nil {
				return fmt.Errorf("select API database: %w", err)
			}

			return cfg.run(ctx, logger, databasePath)
		},
	}

	command.Flags().StringVar(&cfg.dbPath, "db", "",
		"SQLite database path (default: faadb/faa_reg.sqlite under your user configuration directory)")
	command.Flags().StringVarP(&cfg.serverAddress, "address", "a", defaultServerAddress, "Server address.")
	command.Flags().BoolVarP(&cfg.debugMode, "debug", "d", false, "Run server in debug mode.")
	command.Flags().StringVarP(&cfg.serverPort, "port", "p", defaultServerPort, "Server port.")
	command.Flags().DurationVarP(&cfg.readTimeout, "read-timeout", "r", readTimeout, "Read timeout.")
	command.Flags().StringVarP(
		&cfg.trustedProxies, "trust", "t", defaultTrustedProxies, "Comma-separated trusted proxy IPs or CIDRs, or none.",
	)
	command.Flags().DurationVarP(&cfg.writeTimeout, "write-timeout", "w", writeTimeout, "Write timeout.")

	return command
}

// run serves the API for databasePath until ctx is canceled or the listener fails.
// On cancellation it drains active requests up to the shutdown deadline,
// then waits for the serving goroutine to exit.
func (cfg config) run(ctx context.Context, logger *slog.Logger, databasePath string) error {
	if ctx.Err() != nil {
		return nil
	}

	router := server.New(cfg.debugMode, databasePath)

	if err := server.SetTrustedProxies(router, cfg.trustedProxies); err != nil {
		logger.ErrorContext(ctx, "trusted proxy configuration failed", "error", err)

		return fmt.Errorf("trusted proxy configuration failed: %w", err)
	}

	addr := net.JoinHostPort(cfg.serverAddress, cfg.serverPort)
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		IdleTimeout:       idleTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       cfg.readTimeout,
		WriteTimeout:      cfg.writeTimeout,
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return nil
		}

		return fmt.Errorf("failed to start server: %w", err)
	}

	logger.InfoContext(ctx, "server", "address", addr)

	serverErr := make(chan error, 1)
	go func() { serverErr <- srv.Serve(listener) }()

	select {
	case err := <-serverErr:
		return serveError(err)
	case <-ctx.Done():
		logger.InfoContext(ctx, "shutting down server", "reason", context.Cause(ctx))
	}

	// Give in-flight requests a fresh deadline after the serving context is canceled.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gracefulShutdownTimeout)
	defer cancel()

	//nolint:errcheck
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()

		<-serverErr

		return fmt.Errorf("server shutdown failed: %w", err)
	}

	return serveError(<-serverErr)
}

// serveError treats normal HTTP server closure as a successful exit.
func serveError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return fmt.Errorf("server failed: %w", err)
}

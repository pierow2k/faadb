// Package servercmd handles the server sub-command for the faadb application.
// It starts a gin HTTP server to respond to API requests.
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

// Server configuration defaults and timeout values.
const (
	defaultServerAddress    = "0.0.0.0"
	defaultServerPort       = "8080"
	defaultTrustedProxies   = "none"
	gracefulShutdownTimeout = 10 * time.Second
	idleTimeout             = 30 * time.Second
	readHeaderTimeout       = 5 * time.Second
	readTimeout             = 10 * time.Second
	writeTimeout            = 10 * time.Second
)

// config holds the application configuration populated from command-line flags.
type config struct {
	dbPath         string        // Path to the registration SQLite database
	debugMode      bool          // Run gin in debug mode
	readTimeout    time.Duration // Timeout for reading entire request
	serverAddress  string        // Server address
	serverPort     string        // Server port
	trustedProxies string        // Trusted proxy CIDRs/IPs
	writeTimeout   time.Duration // Timeout for writing response
}

// New constructs the server command with its own flags.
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

func (cfg config) run(ctx context.Context, logger *slog.Logger, databasePath string) error {
	if ctx.Err() != nil {
		return nil
	}

	// Initialize and configure the Gin engine with API endpoints.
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

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gracefulShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()

		<-serverErr

		return fmt.Errorf("server shutdown failed: %w", err)
	}

	return serveError(<-serverErr)
}

func serveError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return fmt.Errorf("server failed: %w", err)
}

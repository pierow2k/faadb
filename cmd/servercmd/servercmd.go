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

// cfg is the global configuration instance for the application.
var cfg config

// ServerCmd is the server sub-command for the faadb application.
var ServerCmd = &cobra.Command{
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
	RunE: runFunction,
}

// init registers command-line flags for the server command.
func init() {
	ServerCmd.Flags().StringVar(&cfg.dbPath, "db", faafile.DefaultDatabasePath, "Path to the registration SQLite database")
	ServerCmd.Flags().StringVarP(&cfg.serverAddress, "address", "a", defaultServerAddress, "Server address.")
	ServerCmd.Flags().BoolVarP(&cfg.debugMode, "debug", "d", false, "Run server in debug mode.")
	ServerCmd.Flags().StringVarP(&cfg.serverPort, "port", "p", defaultServerPort, "Server port.")
	ServerCmd.Flags().DurationVarP(&cfg.readTimeout, "read-timeout", "r", readTimeout, "Read timeout.")
	ServerCmd.Flags().StringVarP(
		&cfg.trustedProxies, "trust", "t", defaultTrustedProxies, "Comma-separated trusted proxy IPs or CIDRs, or none.",
	)
	ServerCmd.Flags().DurationVarP(&cfg.writeTimeout, "write-timeout", "w", writeTimeout, "Write timeout.")
}

// runFunction executes the server command logic. It initializes the HTTP
// server, configures graceful shutdown handling, and blocks until a
// termination signal is received or the server fails to start.
func runFunction(_ *cobra.Command, _ []string) error {
	// Initialize and configure the Gin engine with API endpoints.
	router := server.New(cfg.debugMode, cfg.dbPath)

	if err := server.SetTrustedProxies(router, cfg.trustedProxies); err != nil {
		slog.Error("trusted proxy configuration failed", "error", err)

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

	// Use a buffered channel to allow the goroutine to exit without blocking
	// if the caller is not reading from the channel.
	serverErr := make(chan error, 1)

	go func() {
		slog.Info("server", "address", addr)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Block until a signal is received or the server fails to start.
	select {
	case err := <-serverErr:
		return fmt.Errorf("failed to start server: %w", err)
	case sig := <-quit:
		slog.Info("shutting down server", "signal", sig)
	}

	ctx, cancel := context.WithTimeout(context.Background(), gracefulShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("server shutdown failed: %w", err)
	}

	return nil
}

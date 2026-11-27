// Command unbound-exporter exports Unbound DNS resolver statistics to
// Prometheus.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const version = "2.0.0"

type config struct {
	client  *client
	prefix  string
	listen  string
	timeout time.Duration
}

var validPrefix = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

func env(getenv func(string) string, key, fallback string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return fallback
}

func listenAddress(getenv func(string) string) string {
	return net.JoinHostPort(env(getenv, "LISTEN_ADDRESS", "0.0.0.0"), env(getenv, "LISTEN_PORT", "9167"))
}

func loadConfig(getenv func(string) string) (*config, error) {
	host := env(getenv, "UNBOUND_HOST", "127.0.0.1")
	c := &client{network: "tcp", address: net.JoinHostPort(host, env(getenv, "UNBOUND_PORT", "8953"))}

	ca, cert, key := getenv("UNBOUND_CA"), getenv("UNBOUND_CERT"), getenv("UNBOUND_KEY")
	if strings.HasPrefix(host, "/") {
		c.network, c.address = "unix", host
	}
	// Certificates apply to sockets as well: Unbound expects TLS on them when
	// the first control-interface is an IP address and control-use-cert is on.
	switch {
	case ca != "" && cert != "" && key != "":
		tlsConfig, err := loadTLS(ca, cert, key)
		if err != nil {
			return nil, fmt.Errorf("load certificates: %w", err)
		}
		c.tls = tlsConfig
	case ca != "" || cert != "" || key != "":
		return nil, errors.New("set all of UNBOUND_CA, UNBOUND_CERT and UNBOUND_KEY, or none")
	}

	prefix := env(getenv, "METRICS_PREFIX", "unbound")
	if !validPrefix.MatchString(prefix) {
		return nil, fmt.Errorf("invalid METRICS_PREFIX %q", prefix)
	}
	seconds, err := strconv.Atoi(env(getenv, "TIMEOUT", "10"))
	if err != nil || seconds <= 0 {
		return nil, errors.New("TIMEOUT must be a positive number of seconds")
	}
	return &config{c, prefix, listenAddress(getenv), time.Duration(seconds) * time.Second}, nil
}

func (cfg *config) collect(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	// stats_noreset leaves Unbound's counters untouched.
	reply, err := cfg.client.command(ctx, "stats_noreset")
	if err != nil {
		return "", err
	}
	return render(cfg.prefix, reply)
}

func (cfg *config) test(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	_, err := cfg.client.command(ctx, "status")
	return err
}

func (cfg *config) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		metrics, err := cfg.collect(r.Context())
		if err != nil {
			// A non-200 status makes Prometheus mark the target as down.
			log.Printf("collect: %v", err)
			http.Error(w, "cannot collect Unbound statistics", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		io.WriteString(w, metrics)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if err := cfg.test(r.Context()); err != nil {
			log.Printf("health: %v", err)
			http.Error(w, "ERROR", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "OK")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!DOCTYPE html><html><head><title>Unbound Exporter</title></head><body><h1>Unbound Prometheus Exporter</h1><p><a href="/metrics">Metrics</a> | <a href="/health">Health</a></p></body></html>`)
	})
	return mux
}

func serve(cfg *config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := &http.Server{
		Addr:              cfg.listen,
		Handler:           cfg.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      cfg.timeout + 10*time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("unbound-exporter %s listening on %s, Unbound at %s (tls: %t)",
		version, cfg.listen, cfg.client.address, cfg.client.tls != nil)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

// healthcheck queries the running server; the container image has no shell or
// HTTP client to do it.
func healthcheck(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	switch host {
	case "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %s", resp.Status)
	}
	return nil
}

func run(command string) error {
	switch command {
	case "version":
		fmt.Println("Unbound Exporter v" + version)
		return nil
	case "healthcheck":
		return healthcheck(listenAddress(os.Getenv))
	case "serve", "collect", "test":
	default:
		return fmt.Errorf("unknown command %q (use serve, collect, test, healthcheck or version)", command)
	}

	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	switch command {
	case "collect":
		metrics, err := cfg.collect(context.Background())
		if err != nil {
			return err
		}
		fmt.Print(metrics)
	case "test":
		if err := cfg.test(context.Background()); err != nil {
			return fmt.Errorf("cannot connect to Unbound: %w", err)
		}
		log.Print("SUCCESS: connected to Unbound")
	default:
		return serve(cfg)
	}
	return nil
}

func main() {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if err := run(command); err != nil {
		log.Fatal(err)
	}
}

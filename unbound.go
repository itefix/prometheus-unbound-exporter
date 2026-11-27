package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
)

// maxResponse bounds how much is read from the control connection.
const maxResponse = 16 << 20

// client talks to Unbound's remote control interface.
type client struct {
	network string      // "tcp" or "unix"
	address string      // host:port or socket path
	tls     *tls.Config // nil when control-use-cert is "no"
}

// command sends one remote control command and returns the full reply.
func (c *client) command(ctx context.Context, cmd string) (string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, c.network, c.address)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return "", err
		}
	}
	if c.tls != nil {
		conn = tls.Client(conn, c.tls)
	}

	// "UBCT" is the protocol magic, "1" the protocol version.
	if _, err := fmt.Fprintf(conn, "UBCT1 %s\n", cmd); err != nil {
		return "", fmt.Errorf("send %q: %w", cmd, err)
	}
	reply, err := io.ReadAll(io.LimitReader(conn, maxResponse))
	if err != nil {
		return "", fmt.Errorf("read reply to %q: %w", cmd, err)
	}
	switch {
	case len(reply) == 0:
		return "", fmt.Errorf("empty reply to %q", cmd)
	case strings.HasPrefix(string(reply), "error"):
		return "", fmt.Errorf("unbound: %s", strings.TrimSpace(string(reply)))
	}
	return string(reply), nil
}

// loadTLS builds the TLS configuration from the files written by
// unbound-control-setup: the server certificate and the control certificate
// and key.
func loadTLS(caFile, certFile, keyFile string) (*tls.Config, error) {
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("no certificate found in %s", caFile)
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{pair},
		// Unbound's certificates carry no usable host name, so the built-in
		// verification is replaced by VerifyConnection below, which still
		// requires the peer to chain to the configured server certificate.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("server sent no certificate")
			}
			intermediates := x509.NewCertPool()
			for _, cert := range cs.PeerCertificates[1:] {
				intermediates.AddCert(cert)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{
				Roots:         roots,
				Intermediates: intermediates,
				KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
			})
			return err
		},
	}, nil
}

package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"
)

// ProbeConfig contains the HTTPS readiness URL and the probe's TLS file paths.
type ProbeConfig struct {
	URL      *url.URL
	CAFile   string
	CertFile string
	KeyFile  string
}

// ProbeReadiness requires a verified HTTPS handshake that uses the probe's client certificate.
func ProbeReadiness(ctx context.Context, config ProbeConfig) error {
	caPEM, err := os.ReadFile(config.CAFile)
	if err != nil {
		return fmt.Errorf("read probe server CA bundle: %w", err)
	}
	roots, err := parseTLSAuthorities(caPEM)
	if err != nil {
		return fmt.Errorf("load probe server CA bundle: %w", err)
	}
	certificate, err := tls.LoadX509KeyPair(config.CertFile, config.KeyFile)
	if err != nil {
		return fmt.Errorf("load probe client key pair: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, config.URL.String(), nil)
	if err != nil {
		return err
	}
	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: roots.pool()},
		ForceAttemptHTTP2: true,
	}
	transport.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		// Track selection per handshake, not across transport retries.
		tlsConfig := transport.TLSClientConfig.Clone()
		presented := false
		tlsConfig.GetClientCertificate = func(request *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if err := request.SupportsCertificate(&certificate); err != nil {
				return nil, fmt.Errorf("server cannot use the configured probe certificate: %w", err)
			}
			presented = true
			return &certificate, nil
		}
		conn, err := (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if !presented {
			_ = conn.Close()
			return nil, errors.New("TLS server did not request a client certificate")
		}
		return conn, nil
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request Flashlight readiness: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("Flashlight readiness returned HTTP %d, want 204", response.StatusCode)
	}
	return nil
}

package httpserver

import (
	"context"
	"crypto/tls"
	"fmt"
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

// ProbeReadiness performs one verified mTLS request against the readiness endpoint.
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
		TLSClientConfig: &tls.Config{
			RootCAs:      roots.pool(),
			Certificates: []tls.Certificate{certificate},
		},
		ForceAttemptHTTP2: true,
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

package httpserver

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
)

func backgroundListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func backgroundSecurity(t *testing.T) (Config, *http.Client) {
	t.Helper()
	start, end := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	authority := tlsTestCertificate(t, start, end, x509.ExtKeyUsageAny, true)
	server := tlsTestIssuedCertificate(t, start, end, x509.ExtKeyUsageServerAuth, false, &authority)
	identity := &url.URL{Scheme: "spiffe", Host: "apps", Path: "/metrics"}
	client := tlsTestIssuedCertificate(t, start, end, x509.ExtKeyUsageClientAuth, false, &authority, identity)
	c := tlsTestFiles(t, server, authority.cert)
	c.MetricsClientURIs = []string{identity.String()}
	cert, err := tls.X509KeyPair(client.cert, client.key)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(authority.certificate)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}}}
	t.Cleanup(transport.CloseIdleConnections)
	return c, &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

func TestBackgroundMetricsOnly(t *testing.T) {
	l := backgroundListener(t)
	m := operations.New()
	settings, client := backgroundSecurity(t)
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := ServeBackground(ctx, l, settings, m.Handler(), func(job context.Context) error {
		m.Attempt()
		for _, request := range []struct {
			method, path string
			status       int
		}{
			{"GET", "/metrics", http.StatusOK},
			{"GET", "/readyz", http.StatusNotFound},
			{"GET", "/livez", http.StatusNotFound},
			{"POST", "/metrics", http.StatusMethodNotAllowed},
		} {
			req, err := http.NewRequestWithContext(job, request.method, "https://"+l.Addr().String()+request.path, nil)
			if err != nil {
				return err
			}
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				return err
			}
			if res.StatusCode != request.status {
				return fmt.Errorf("%s %s returned %s", request.method, request.path, res.Status)
			}
			if request.status == http.StatusOK && !strings.Contains(string(body), "flashlight_projection_attempts_total 1\n") {
				return errors.New("missing reconciliation counter")
			}
		}
		cancel()
		if !errors.Is(job.Err(), context.Canceled) {
			return errors.New("parent cancellation did not reach worker")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("listener still open after shutdown: %v", err)
	}
}

func TestBackgroundListenerFailurePreservesWorkerOutcome(t *testing.T) {
	l := backgroundListener(t)
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	settings, _ := backgroundSecurity(t)
	err := ServeBackground(ctx, l, settings, http.NotFoundHandler(), func(job context.Context) error {
		// Force Accept to fail while the worker has an Apply in flight.
		if err := l.Close(); err != nil {
			return err
		}
		<-job.Done()
		if !errors.Is(job.Err(), context.Canceled) || ctx.Err() != nil {
			return errors.New("listener failure did not cancel the worker")
		}
		return document.ErrUnknownCommit
	})
	if !errors.Is(err, net.ErrClosed) || !errors.Is(err, document.ErrUnknownCommit) {
		t.Fatalf("lost listener failure or worker outcome: %v", err)
	}
}

func TestBackgroundMetricsRequiresGrantAndClientCertificate(t *testing.T) {
	l := backgroundListener(t)
	settings, client := backgroundSecurity(t)
	settings.MetricsClientURIs = nil
	err := ServeBackground(t.Context(), l, settings, http.NotFoundHandler(), func(job context.Context) error {
		endpoint := "https://" + l.Addr().String() + "/metrics"
		response, err := client.Get(endpoint)
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			return fmt.Errorf("no metrics grant returned %d", response.StatusCode)
		}
		tr := client.Transport.(*http.Transport).Clone()
		tr.TLSClientConfig.Certificates = nil
		defer tr.CloseIdleConnections()
		anonymous := &http.Client{Transport: tr, Timeout: 5 * time.Second}
		if response, err := anonymous.Get(endpoint); err == nil {
			response.Body.Close()
			return errors.New("anonymous metrics handshake succeeded")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

package management

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const serviceAccount = "/var/run/secrets/kubernetes.io/serviceaccount/"

func podDiscovery(selector string) (roster, error) {
	ns, err := os.ReadFile(serviceAccount + "namespace")
	if err != nil {
		return nil, err
	}
	ca, err := os.ReadFile(serviceAccount + "ca.crt")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid Kubernetes trust bundle")
	}
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	endpoint := "https://kubernetes.default.svc/api/v1/namespaces/" + url.PathEscape(strings.TrimSpace(string(ns))) + "/pods?limit=256&labelSelector=" + url.QueryEscape(selector)
	return func(ctx context.Context) ([]string, error) {
		// Reread the projected ServiceAccount token to support rotation.
		token, err := os.ReadFile(serviceAccount + "token")
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		resp, err := client.Do(req)
		if err != nil {
			var network *net.OpError
			if errors.As(err, &network) {
				return nil, fmt.Errorf("%w: list worker Pods: %w", errRetry, err)
			}
			return nil, err
		}
		defer resp.Body.Close()
		return readRoster(resp.StatusCode, resp.Body)
	}, nil
}

func readRoster(status int, r io.Reader) ([]string, error) {
	switch {
	case status == http.StatusOK:
		return readyWorkers(r)
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return nil, fmt.Errorf("%w: list worker Pods: HTTP %d", errRetry, status)
	default:
		return nil, fmt.Errorf("list worker Pods: HTTP %d", status)
	}
}

// Never treat a failed, truncated or paginated observation as a scale-down.
func readyWorkers(r io.Reader) ([]string, error) {
	const limit = 8 << 20
	var pods struct {
		Kind     string
		Metadata struct{ Continue, ResourceVersion string }
		Items    []struct {
			Metadata struct {
				UID               string
				DeletionTimestamp *string
			}
			Status struct {
				Phase      string
				Conditions []struct{ Type, Status string }
			}
		}
	}
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit || json.Unmarshal(body, &pods) != nil || pods.Kind != "PodList" || pods.Metadata.ResourceVersion == "" || pods.Metadata.Continue != "" || pods.Items == nil || len(pods.Items) > 256 {
		return nil, errors.New("invalid or incomplete Kubernetes Pod list")
	}
	var result []string
	for _, p := range pods.Items {
		if p.Metadata.UID == "" {
			return nil, errors.New("missing Pod UID")
		}
		if p.Metadata.DeletionTimestamp != nil || p.Status.Phase != "Running" {
			continue
		}
		for _, cond := range p.Status.Conditions {
			if cond.Type == "Ready" && cond.Status == "True" {
				result = append(result, p.Metadata.UID)
				break
			}
		}
	}
	return result, nil
}

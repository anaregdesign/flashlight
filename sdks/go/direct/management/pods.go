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
		return discoverPages(func(tokenAfter string) (*podPage, error) {
			// Reread the projected ServiceAccount token to support rotation.
			token, err := os.ReadFile(serviceAccount + "token")
			if err != nil {
				return nil, err
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"&continue="+url.QueryEscape(tokenAfter), nil)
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
			return podResponse(resp.StatusCode, resp.Body)
		})
	}, nil
}

func podResponse(status int, r io.Reader) (*podPage, error) {
	switch {
	case status == http.StatusOK:
		return decodePage(r)
	case status == http.StatusGone || status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return nil, fmt.Errorf("%w: list worker Pods: HTTP %d", errRetry, status)
	default:
		return nil, fmt.Errorf("list worker Pods: HTTP %d", status)
	}
}

type podPage struct {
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

func decodePage(r io.Reader) (*podPage, error) {
	const limit = 8 << 20
	var pods podPage
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit || json.Unmarshal(body, &pods) != nil || pods.Kind != "PodList" || pods.Metadata.ResourceVersion == "" || len(pods.Metadata.Continue) > 4096 || pods.Items == nil || len(pods.Items) > 256 {
		return nil, errors.New("invalid or incomplete Kubernetes Pod list")
	}
	return &pods, nil
}

// A continuation authorizes one page in the same discovery snapshot.
// On expiry discard the entire observation, including any positive prefix.
func discoverPages(fetch func(string) (*podPage, error)) ([]string, error) {
	var result []string
	var version, token string
	seen := map[string]bool{}
	tokens := map[string]bool{}
	remaining := 1 << 20
	for {
		page, err := fetch(token)
		if err != nil {
			return nil, err
		}
		if page == nil || page.Metadata.ResourceVersion == "" || version != "" && page.Metadata.ResourceVersion != version {
			return nil, errors.New("inconsistent Kubernetes snapshot")
		}
		version = page.Metadata.ResourceVersion
		for _, p := range page.Items {
			id := p.Metadata.UID
			remaining -= len(id) + 16
			if remaining < 0 || id == "" || len(id) > 128 || seen[id] {
				return nil, errors.New("invalid, duplicate or over-budget Pod UID")
			}
			seen[id] = true
			if p.Metadata.DeletionTimestamp != nil || p.Status.Phase != "Running" {
				continue
			}
			for _, cond := range p.Status.Conditions {
				if cond.Type == "Ready" && cond.Status == "True" {
					result = append(result, id)
					break
				}
			}
		}
		token = page.Metadata.Continue
		if token == "" {
			return result, nil
		}
		remaining -= len(token) + 16
		if remaining < 0 || tokens[token] {
			return nil, errors.New("invalid or over-budget Pod continuation")
		}
		tokens[token] = true
	}
}

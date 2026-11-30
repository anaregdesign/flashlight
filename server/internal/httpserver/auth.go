package httpserver

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"connectrpc.com/connect"
)

type clientAuth struct {
	roots         *x509.CertPool
	document      map[string]struct{}
	metrics       map[string]struct{}
	adminReader   map[string]struct{}
	adminOperator map[string]struct{}
}

func loadClientAuth(config Config) (*clientAuth, error) {
	if config.ClientCAFile == "" && len(config.DocumentClientURIs) == 0 && len(config.MetricsClientURIs) == 0 &&
		len(config.AdminReaderClientURIs) == 0 && len(config.AdminOperatorClientURIs) == 0 {
		return nil, nil
	}
	if config.TLSCertFile == "" || config.ClientCAFile == "" || len(config.DocumentClientURIs) == 0 {
		return nil, errors.New("mTLS requires server TLS, a client CA bundle, and at least one document client URI")
	}
	auth := &clientAuth{}
	seen := make(map[string]struct{})
	for _, role := range []struct {
		name string
		uris []string
		set  *map[string]struct{}
	}{
		{"document", config.DocumentClientURIs, &auth.document},
		{"metrics", config.MetricsClientURIs, &auth.metrics},
		{"admin reader", config.AdminReaderClientURIs, &auth.adminReader},
		{"admin operator", config.AdminOperatorClientURIs, &auth.adminOperator},
	} {
		identities, err := parseClientURIs(role.uris)
		if err != nil {
			return nil, fmt.Errorf("%s client URI: %w", role.name, err)
		}
		for uri := range identities {
			if _, exists := seen[uri]; exists {
				return nil, errors.New("client URI allowlists must be disjoint")
			}
			seen[uri] = struct{}{}
		}
		*role.set = identities
	}
	caPEM, err := os.ReadFile(config.ClientCAFile)
	if err != nil {
		return nil, fmt.Errorf("read client CA bundle: %w", err)
	}
	roots, err := parseClientCAs(caPEM)
	if err != nil {
		return nil, fmt.Errorf("load client CA bundle: %w", err)
	}
	auth.roots = roots
	return auth, nil
}

func parseClientURIs(values []string) (map[string]struct{}, error) {
	identities := make(map[string]struct{}, len(values))
	for _, value := range values {
		uri, err := url.Parse(value)
		if err != nil || !uri.IsAbs() || uri.String() != value {
			return nil, errors.New("client identity must be an absolute URI in its certificate form")
		}
		identities[value] = struct{}{}
	}
	return identities, nil
}

func parseClientCAs(data []byte) (*x509.CertPool, error) {
	const certStart = "-----BEGIN CERTIFICATE-----"
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, errors.New("client CA bundle is empty")
	}
	roots := x509.NewCertPool()
	for len(data) != 0 {
		block, remaining := pem.Decode(data)
		// Decode can skip invalid blocks when searching for a later valid block.
		// Require each block to start at the current position and decode once.
		if block == nil || block.Type != "CERTIFICATE" || !bytes.HasPrefix(data, []byte(certStart)) ||
			bytes.Contains(data[len(certStart):len(data)-len(remaining)], []byte("-----BEGIN ")) {
			return nil, errors.New("client CA bundle must contain only PEM certificates")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse client CA certificate: %w", err)
		}
		if !certificate.IsCA || (certificate.KeyUsage != 0 && certificate.KeyUsage&x509.KeyUsageCertSign == 0) {
			return nil, errors.New("client CA bundle contains a certificate that cannot sign certificates")
		}
		roots.AddCert(certificate)
		data = bytes.TrimSpace(remaining)
	}
	return roots, nil
}

func (a *clientAuth) tlsConfig(certificate tls.Certificate) *tls.Config {
	config := &tls.Config{Certificates: []tls.Certificate{certificate}}
	if a != nil {
		config.ClientAuth = tls.RequireAndVerifyClientCert
		config.ClientCAs = a.roots
	}
	return config
}

func (a *clientAuth) protectDocument(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if clientIdentityAllowed(r, a.document) {
			next.ServeHTTP(w, r)
			return
		}
		denyRPCClient(w, r, "client identity is not authorized for the Document API")
	})
}

type adminActorKey struct{}

// AdminActor returns the verified operator URI authorized at the HTTP boundary.
func AdminActor(ctx context.Context) string {
	actor, _ := ctx.Value(adminActorKey{}).(string)
	return actor
}

func (a *clientAuth) protectAdmin(next http.Handler, readProcedure func(string) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a != nil {
			if identity := allowedClientIdentity(r, a.adminOperator); identity != "" {
				ctx := context.WithValue(r.Context(), adminActorKey{}, identity)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			if readProcedure != nil && readProcedure(r.URL.Path) && clientIdentityAllowed(r, a.adminReader) {
				next.ServeHTTP(w, r)
				return
			}
		}
		denyRPCClient(w, r, "client identity is not authorized for this Admin API operation")
	})
}

var clientErrorWriter = connect.NewErrorWriter()

func denyRPCClient(w http.ResponseWriter, r *http.Request, message string) {
	closeEarlyHTTP1(w, r)
	if clientErrorWriter.IsSupported(r) {
		_ = clientErrorWriter.Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New(message)))
		return
	}
	http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
}

func (a *clientAuth) protectMetrics(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	return protectClientRoute(next, a.metrics)
}

func (a *clientAuth) protectHealth(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	return protectClientRoute(next, a.document, a.metrics)
}

func protectClientRoute(next http.Handler, roles ...map[string]struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !clientIdentityAllowed(r, roles...) {
			closeEarlyHTTP1(w, r)
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIdentityAllowed(request *http.Request, roles ...map[string]struct{}) bool {
	return allowedClientIdentity(request, roles...) != ""
}

func allowedClientIdentity(request *http.Request, roles ...map[string]struct{}) string {
	if request.TLS == nil || len(request.TLS.VerifiedChains) == 0 || len(request.TLS.VerifiedChains[0]) == 0 {
		return ""
	}
	// A verified chain starts with the peer leaf. Other certificates in the
	// chain and HTTP headers do not establish a client identity.
	for _, uri := range request.TLS.VerifiedChains[0][0].URIs {
		identity := uri.String()
		for _, role := range roles {
			if _, ok := role[identity]; ok {
				return identity
			}
		}
	}
	return ""
}

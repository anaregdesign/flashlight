package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"connectrpc.com/connect"
)

type clientAuthOptions struct {
	caFile       string
	documentURIs []string
	metricsURIs  []string
}

type clientAuth struct {
	roots    *x509.CertPool
	document map[string]struct{}
	metrics  map[string]struct{}
}

func (o *clientAuthOptions) bindFlags(flags *flag.FlagSet) {
	flags.Func("tls-client-ca", "PEM CA bundle used to verify TLS clients", func(path string) error {
		if path == "" {
			return errors.New("client CA file path is empty")
		}
		o.caFile = path
		return nil
	})
	flags.Func("tls-document-client-uri", "Exact URI SAN allowed to use the Document API (repeatable)", func(uri string) error {
		o.documentURIs = append(o.documentURIs, uri)
		return nil
	})
	flags.Func("tls-metrics-client-uri", "Exact URI SAN allowed to scrape metrics (repeatable)", func(uri string) error {
		o.metricsURIs = append(o.metricsURIs, uri)
		return nil
	})
}

func (o clientAuthOptions) load(serverTLS bool) (*clientAuth, error) {
	if o.caFile == "" && len(o.documentURIs) == 0 && len(o.metricsURIs) == 0 {
		return nil, nil
	}
	if !serverTLS || o.caFile == "" || len(o.documentURIs) == 0 {
		return nil, errors.New("mTLS requires -tls-cert, -tls-key, -tls-client-ca, and at least one -tls-document-client-uri")
	}
	documents, err := parseClientURIs(o.documentURIs)
	if err != nil {
		return nil, fmt.Errorf("-tls-document-client-uri: %w", err)
	}
	metrics, err := parseClientURIs(o.metricsURIs)
	if err != nil {
		return nil, fmt.Errorf("-tls-metrics-client-uri: %w", err)
	}
	for uri := range metrics {
		if _, ok := documents[uri]; ok {
			return nil, errors.New("document and metrics client URI allowlists must be disjoint")
		}
	}
	caPEM, err := os.ReadFile(o.caFile)
	if err != nil {
		return nil, fmt.Errorf("read client CA bundle: %w", err)
	}
	roots, err := parseClientCAs(caPEM)
	if err != nil {
		return nil, fmt.Errorf("load client CA bundle: %w", err)
	}
	return &clientAuth{roots: roots, document: documents, metrics: metrics}, nil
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

func (a *clientAuth) tlsConfig() *tls.Config {
	if a == nil {
		return nil
	}
	return &tls.Config{
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  a.roots,
	}
}

func (a *clientAuth) protectDocument(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	writer := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if clientIdentityAllowed(r, a.document) {
			next.ServeHTTP(w, r)
			return
		}
		closeEarlyHTTP1(w, r)
		if writer.IsSupported(r) {
			_ = writer.Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New("client identity is not authorized for the Document API")))
			return
		}
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	})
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
	if request.TLS == nil || len(request.TLS.VerifiedChains) == 0 || len(request.TLS.VerifiedChains[0]) == 0 {
		return false
	}
	// A verified chain starts with the peer leaf. Other certificates in the
	// chain and HTTP headers do not establish a client identity.
	for _, uri := range request.TLS.VerifiedChains[0][0].URIs {
		identity := uri.String()
		for _, role := range roles {
			if _, ok := role[identity]; ok {
				return true
			}
		}
	}
	return false
}

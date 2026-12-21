package httpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

const tlsReloadInterval = 5 * time.Second

type tlsRevision [3][sha256.Size]byte

type tlsSnapshot struct {
	revision          tlsRevision
	http1             *tls.Config
	http2             *tls.Config
	serverChain       []*x509.Certificate
	clientAuthorities tlsAuthorities
}

type tlsFiles struct {
	certFile     string
	keyFile      string
	clientCAFile string
	active       atomic.Pointer[tlsSnapshot]

	// The watcher is the sole writer after startup. Handshakes only see active.
	observedRevision tlsRevision
	candidate        *tlsSnapshot
	candidateErr     error
}

func newTLSFiles(config Config) (*tlsFiles, error) {
	files := &tlsFiles{
		certFile:     config.TLSCertFile,
		keyFile:      config.TLSKeyFile,
		clientCAFile: config.ClientCAFile,
	}
	if _, err := files.reload(time.Now()); err != nil {
		return nil, err
	}
	return files, nil
}

func (f *tlsFiles) configForServer(server *http.Server) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			active := f.active.Load()
			// ServeTLS configures HTTP/2 before accepting any connections.
			if _, enabled := server.TLSNextProto["h2"]; enabled {
				return active.http2, nil
			}
			return active.http1, nil
		},
	}
}

func (f *tlsFiles) watch(ctx context.Context) {
	ticker := time.NewTicker(tlsReloadInterval)
	defer ticker.Stop()
	var lastError string
	var lastRejected tlsRevision
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			changed, err := f.reload(time.Now())
			if err != nil {
				if lastError != err.Error() || lastRejected != f.observedRevision {
					lastError, lastRejected = err.Error(), f.observedRevision
					slog.Warn("TLS credential reload rejected", "error", err)
				}
				continue
			}
			lastError = ""
			if changed {
				leaf := f.candidate.serverChain[0]
				slog.Info("TLS credentials reloaded", "server_serial", leaf.SerialNumber.String(), "server_not_after", leaf.NotAfter)
			}
		}
	}
}

func (f *tlsFiles) reload(now time.Time) (bool, error) {
	certPEM, err := os.ReadFile(f.certFile)
	if err != nil {
		return false, fmt.Errorf("read TLS server certificate: %w", err)
	}
	keyPEM, err := os.ReadFile(f.keyFile)
	if err != nil {
		return false, fmt.Errorf("read TLS server private key: %w", err)
	}
	caPEM, err := os.ReadFile(f.clientCAFile)
	if err != nil {
		return false, fmt.Errorf("read client CA bundle: %w", err)
	}
	revision := tlsRevision{sha256.Sum256(certPEM), sha256.Sum256(keyPEM), sha256.Sum256(caPEM)}
	if active := f.active.Load(); active != nil && active.revision == revision {
		return false, nil
	}
	if revision != f.observedRevision {
		f.observedRevision = revision
		f.candidate, f.candidateErr = f.parse(revision, certPEM, keyPEM, caPEM)
	}
	if f.candidateErr != nil {
		return false, f.candidateErr
	}
	for _, certificate := range f.candidate.serverChain {
		if now.Before(certificate.NotBefore) {
			return false, errors.New("TLS server certificate chain is not yet valid")
		}
		if now.After(certificate.NotAfter) {
			return false, errors.New("a TLS server certificate in the chain has expired")
		}
	}
	if authorities := f.candidate.clientAuthorities; !slices.ContainsFunc(authorities, func(certificate *x509.Certificate) bool {
		return !now.Before(certificate.NotBefore) && !now.After(certificate.NotAfter)
	}) {
		return false, errors.New("client CA bundle has no currently valid CA certificate")
	}
	f.active.Store(f.candidate)
	return true, nil
}

func (f *tlsFiles) parse(revision tlsRevision, certPEM, keyPEM, caPEM []byte) (*tlsSnapshot, error) {
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, errors.New("invalid TLS server certificate or private key")
	}
	if certificate.Leaf == nil {
		// GODEBUG=x509keypairleaf=0 disables retaining the parsed leaf.
		certificate.Leaf, err = x509.ParseCertificate(certificate.Certificate[0])
		if err != nil {
			return nil, errors.New("invalid TLS server certificate")
		}
	}
	chain := []*x509.Certificate{certificate.Leaf}
	for _, der := range certificate.Certificate[1:] {
		issuer, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, errors.New("invalid certificate in TLS server chain")
		}
		if !canSignCertificates(issuer) {
			return nil, errors.New("TLS server chain contains an issuer that cannot sign certificates")
		}
		if err := chain[len(chain)-1].CheckSignatureFrom(issuer); err != nil {
			return nil, errors.New("TLS server chain issuer does not sign the preceding certificate")
		}
		chain = append(chain, issuer)
	}
	leaf := certificate.Leaf
	if (len(leaf.ExtKeyUsage) != 0 || len(leaf.UnknownExtKeyUsage) != 0) &&
		!slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) &&
		!slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return nil, errors.New("TLS server certificate does not allow server authentication")
	}
	authorities, err := parseTLSAuthorities(caPEM)
	if err != nil {
		return nil, fmt.Errorf("load client CA bundle: %w", err)
	}
	http1 := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    authorities.pool(),
		Certificates: []tls.Certificate{certificate},
		NextProtos:   []string{"http/1.1"},
		// A new connection presents the current certificate and verifies its peer
		// against the current CA bundle, even if the client caches sessions.
		SessionTicketsDisabled: true,
	}
	http2 := http1.Clone()
	http2.NextProtos = []string{"h2", "http/1.1"}
	return &tlsSnapshot{
		revision:          revision,
		http1:             http1,
		http2:             http2,
		serverChain:       chain,
		clientAuthorities: authorities,
	}, nil
}

type tlsAuthorities []*x509.Certificate

func (authorities tlsAuthorities) pool() *x509.CertPool {
	pool := x509.NewCertPool()
	for _, authority := range authorities {
		pool.AddCert(authority)
	}
	return pool
}

func parseTLSAuthorities(data []byte) (tlsAuthorities, error) {
	const certStart = "-----BEGIN CERTIFICATE-----"
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, errors.New("CA bundle is empty")
	}
	var authorities tlsAuthorities
	for len(data) != 0 {
		block, remaining := pem.Decode(data)
		// Decode can skip invalid blocks when searching for a later valid block.
		// Require each block to start at the current position and decode once.
		if block == nil || block.Type != "CERTIFICATE" || !bytes.HasPrefix(data, []byte(certStart)) ||
			bytes.Contains(data[len(certStart):len(data)-len(remaining)], []byte("-----BEGIN ")) {
			return nil, errors.New("CA bundle must contain only PEM certificates")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("invalid CA certificate")
		}
		if !canSignCertificates(certificate) {
			return nil, errors.New("CA bundle contains a certificate that cannot sign certificates")
		}
		authorities = append(authorities, certificate)
		data = bytes.TrimSpace(remaining)
	}
	return authorities, nil
}

func canSignCertificates(certificate *x509.Certificate) bool {
	return certificate.IsCA && (certificate.KeyUsage == 0 || certificate.KeyUsage&x509.KeyUsageCertSign != 0)
}

// ProductTrust restricts a shared listener's verified chains to roots in the
// Flashlight bundle. The TLS handshake has already checked signatures, client
// usage and validity. Match the DER of a trust anchor, never a subject name.
func ProductTrust(path string) (func(*tls.ConnectionState) bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read client CA bundle: %w", err)
	}
	roots, err := parseTLSAuthorities(data)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if !slices.ContainsFunc(roots, func(c *x509.Certificate) bool { return !now.Before(c.NotBefore) && !now.After(c.NotAfter) }) {
		return nil, errors.New("client CA bundle has no currently valid CA certificate")
	}
	return func(s *tls.ConnectionState) bool {
		if s == nil || s.Version < tls.VersionTLS13 || len(s.VerifiedChains) == 0 || len(s.VerifiedChains[0]) == 0 {
			return false
		}
		leaf := s.VerifiedChains[0][0]
		for _, chain := range s.VerifiedChains {
			if len(chain) < 2 || chain[0] != leaf {
				continue
			}
			for _, root := range roots {
				if root.Equal(chain[len(chain)-1]) {
					return true
				}
			}
		}
		return false
	}, nil
}

package httpserver

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTLSFilesKeepActiveCredentialsWhenReplacementIsInvalid(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	authority := tlsTestCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageAny, true)
	expiredAuthority := tlsTestCertificate(t, now.Add(-2*time.Hour), now.Add(-time.Hour), x509.ExtKeyUsageAny, true)
	unrelatedAuthority := tlsTestCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageAny, true)
	valid := tlsTestIssuedCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageServerAuth, false, &authority)
	expired := tlsTestCertificate(t, now.Add(-2*time.Hour), now.Add(-time.Hour), x509.ExtKeyUsageServerAuth, false)
	clientOnly := tlsTestCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageClientAuth, false)
	leafFromExpiredAuthority := tlsTestIssuedCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageServerAuth, false, &expiredAuthority)
	serverChain := func(leaf tlsTestPair, issuer []byte) tlsTestPair {
		return tlsTestPair{cert: bytes.Join([][]byte{leaf.cert, issuer}, nil), key: leaf.key}
	}
	validChain := serverChain(valid, authority.cert)
	overlappingBundle := bytes.Join([][]byte{authority.cert, expiredAuthority.cert}, nil)
	config := tlsTestFiles(t, validChain, overlappingBundle)
	files, err := newTLSFiles(config)
	if err != nil {
		t.Fatal(err)
	}
	active := files.active.Load()
	malformedIssuer := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid")})
	for _, test := range []struct {
		name string
		pair tlsTestPair
		ca   []byte
		want string
	}{
		{"mismatched key", tlsTestPair{cert: valid.cert, key: expired.key}, authority.cert, "invalid TLS server certificate or private key"},
		{"invalid CA", valid, []byte("invalid"), "load client CA bundle"},
		{"empty CA", valid, []byte{}, "CA bundle is empty"},
		{"missing CA", valid, nil, "read client CA bundle"},
		{"expired CA", valid, expiredAuthority.cert, "no currently valid CA certificate"},
		{"expired server certificate", expired, authority.cert, "has expired"},
		{"client-only server certificate", clientOnly, authority.cert, "does not allow server authentication"},
		{"expired server issuer", serverChain(leafFromExpiredAuthority, expiredAuthority.cert), authority.cert, "has expired"},
		{"malformed server issuer", serverChain(valid, malformedIssuer), authority.cert, "invalid certificate in TLS server chain"},
		{"server issuer cannot sign", serverChain(valid, clientOnly.cert), authority.cert, "issuer that cannot sign certificates"},
		{"unrelated server issuer", serverChain(valid, unrelatedAuthority.cert), authority.cert, "issuer does not sign the preceding certificate"},
	} {
		t.Run(test.name, func(t *testing.T) {
			writeTLSFixture(t, config, test.pair, test.ca)
			changed, err := files.reload(now)
			if err == nil || !strings.Contains(err.Error(), test.want) || changed || files.active.Load() != active {
				t.Fatalf("reload = %t, %v; active changed = %t", changed, err, files.active.Load() != active)
			}
			writeTLSFixture(t, config, validChain, overlappingBundle)
			changed, err = files.reload(now)
			if err != nil || changed || files.active.Load() != active {
				t.Fatalf("reload of restored active files = %t, %v; active changed = %t", changed, err, files.active.Load() != active)
			}
		})
	}
}

func TestTLSFilesActivateUnchangedReplacementWhenItBecomesValid(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	valid := tlsTestCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageServerAuth, false)
	future := tlsTestCertificate(t, now.Add(time.Minute), now.Add(time.Hour), x509.ExtKeyUsageServerAuth, false)
	authority := tlsTestCertificate(t, now.Add(-time.Hour), now.Add(time.Hour), x509.ExtKeyUsageAny, true)
	futureAuthority := tlsTestCertificate(t, now.Add(2*time.Minute), now.Add(time.Hour), x509.ExtKeyUsageAny, true)
	config := tlsTestFiles(t, valid, authority.cert)
	files, err := newTLSFiles(config)
	if err != nil {
		t.Fatal(err)
	}
	active := files.active.Load()
	writeTLSFixture(t, config, future, futureAuthority.cert)
	changed, err := files.reload(now)
	if err == nil || !strings.Contains(err.Error(), "not yet valid") || changed || files.active.Load() != active {
		t.Fatalf("reload of future certificate = %t, %v; active changed = %t", changed, err, files.active.Load() != active)
	}
	candidate := files.candidate
	changed, err = files.reload(now.Add(time.Minute))
	if err == nil || !strings.Contains(err.Error(), "no currently valid CA certificate") || changed || files.active.Load() != active {
		t.Fatalf("reload at server NotBefore = %t, %v; active changed = %t", changed, err, files.active.Load() != active)
	}
	changed, err = files.reload(now.Add(2 * time.Minute))
	if err != nil || !changed || files.active.Load() != candidate || candidate == active {
		t.Fatalf("reload at CA NotBefore = %t, %v; active changed = %t", changed, err, files.active.Load() != active)
	}
	changed, err = files.reload(now.Add(3 * time.Minute))
	if err != nil || changed || files.active.Load() != candidate {
		t.Fatalf("reload of unchanged files = %t, %v", changed, err)
	}
}

type tlsTestPair struct {
	cert        []byte
	key         []byte
	certificate *x509.Certificate
	privateKey  ed25519.PrivateKey
}

func tlsTestCertificate(t *testing.T, notBefore, notAfter time.Time, usage x509.ExtKeyUsage, isCA bool) tlsTestPair {
	t.Helper()
	return tlsTestIssuedCertificate(t, notBefore, notAfter, usage, isCA, nil)
}

func tlsTestIssuedCertificate(t *testing.T, notBefore, notAfter time.Time, usage x509.ExtKeyUsage, isCA bool, issuer *tlsTestPair, uris ...*url.URL) tlsTestPair {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		BasicConstraintsValid: true,
		IsCA:                  isCA,
		ExtKeyUsage:           []x509.ExtKeyUsage{usage},
		URIs:                  uris,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	parent, signer := template, private
	if issuer != nil {
		parent, signer = issuer.certificate, issuer.privateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, public, signer)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tlsTestPair{
		cert:        pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		key:         pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
		certificate: certificate,
		privateKey:  private,
	}
}

func tlsTestFiles(t *testing.T, pair tlsTestPair, authority []byte) Config {
	t.Helper()
	dir := t.TempDir()
	config := Config{
		TLSCertFile: filepath.Join(dir, "cert.pem"),
		TLSKeyFile:  filepath.Join(dir, "key.pem"),
	}
	if authority != nil {
		config.ClientCAFile = filepath.Join(dir, "ca.pem")
	}
	writeTLSFixture(t, config, pair, authority)
	return config
}

func writeTLSFixture(t *testing.T, config Config, pair tlsTestPair, authority []byte) {
	t.Helper()
	for path, data := range map[string][]byte{
		config.TLSCertFile:  pair.cert,
		config.TLSKeyFile:   pair.key,
		config.ClientCAFile: authority,
	} {
		if path == "" {
			continue
		}
		if data == nil {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

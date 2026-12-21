package command

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// No listener is needed. Construction validates the role and stays lazy.
func TestHitchClientRoles(t *testing.T) {
	for _, mode := range []config.HitchMode{config.Direct, config.Gateway} {
		for _, role := range []string{"coordinator", "client", "operator"} {
			t.Run(string(mode)+"/"+role, func(t *testing.T) {
				settings := credentials(t, role)
				settings.Mode = mode
				if mode == config.Direct {
					settings.Seeds = []hitch.SeedStore{
						{StoreID: 1, Origin: "https://one:8443"},
						{StoreID: 2, Origin: "https://two:8443"},
						{StoreID: 3, Origin: "https://three:8443"},
					}
				} else {
					settings.Endpoint = "https://gateway:8443"
				}
				client, err := NewHitch(settings)
				wantData := mode == config.Direct && role == "coordinator" || mode == config.Gateway && role == "client"
				if (err == nil) != wantData || (client != nil) != wantData {
					t.Fatalf("data client created=%t, error=%v", client != nil, err)
				}
				if client != nil {
					client.Close()
				}
				admin, err := OpenAdmin(settings)
				wantAdmin := role == "operator"
				if (err == nil) != wantAdmin || (admin != nil) != wantAdmin {
					t.Fatalf("operator client created=%t, error=%v", admin != nil, err)
				}
				if admin != nil {
					admin.Close()
				}
			})
		}
	}
}

func credentials(t *testing.T, role string) config.Namespace {
	t.Helper()
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		URIs:     []*url.URL{{Scheme: "hitch", Host: role, Path: "/test"}},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, leaf, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, kind string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := write("client.pem", "CERTIFICATE", cert)
	return config.Namespace{CertificateFile: path, CAFile: path, KeyFile: write("key.pem", "PRIVATE KEY", der)}
}

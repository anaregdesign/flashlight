package command

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func OpenHitch(settings config.Database) (*hitch.Client, *hitch.Keyspace, error) {
	cert, err := tls.LoadX509KeyPair(settings.CertificateFile, settings.KeyFile)
	if err != nil {
		return nil, nil, fmt.Errorf("load Hitch coordinator certificate: %w", err)
	}
	pem, err := os.ReadFile(settings.CAFile)
	if err != nil {
		return nil, nil, fmt.Errorf("load Hitch Store trust bundle: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, nil, errors.New("Hitch Store trust bundle contains no certificates")
	}
	client, err := hitch.NewClient(hitch.Config{
		SeedStores: settings.Seeds, Credentials: hitch.Credentials{Certificate: cert, RootCAs: roots},
		OperationTimeout: settings.OperationTimeout,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("configure Hitch client: %w", err)
	}
	space, err := client.Keyspace(settings.Keyspace)
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	return client, space, nil
}

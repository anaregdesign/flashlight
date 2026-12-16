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

func hitchConfig(settings config.Database) (hitch.Config, error) {
	cert, err := tls.LoadX509KeyPair(settings.CertificateFile, settings.KeyFile)
	if err != nil {
		return hitch.Config{}, fmt.Errorf("load Hitch client certificate: %w", err)
	}
	pem, err := os.ReadFile(settings.CAFile)
	if err != nil {
		return hitch.Config{}, fmt.Errorf("load Hitch Store trust bundle: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return hitch.Config{}, errors.New("Hitch Store trust bundle contains no certificates")
	}
	return hitch.Config{
		SeedStores: settings.Seeds, Credentials: hitch.Credentials{Certificate: cert, RootCAs: roots},
		OperationTimeout: settings.OperationTimeout,
	}, nil
}

func OpenAdmin(settings config.Database) (*hitch.MessagingAdmin, error) {
	cfg, err := hitchConfig(settings)
	if err != nil {
		return nil, err
	}
	return hitch.NewMessagingAdmin(cfg)
}

func NewHitch(settings config.Database) (*hitch.Client, error) {
	cfg, err := hitchConfig(settings)
	if err != nil {
		return nil, err
	}
	client, err := hitch.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("configure Hitch client: %w", err)
	}
	return client, nil
}

func OpenHitch(settings config.Database) (*hitch.Client, *hitch.Keyspace, error) {
	client, err := NewHitch(settings)
	if err != nil {
		return nil, nil, err
	}
	space, err := client.Keyspace(settings.Keyspace)
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	return client, space, nil
}

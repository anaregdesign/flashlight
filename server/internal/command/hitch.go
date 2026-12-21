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

// Both data and operator clients resolve the configured transport here.
// Constructors enforce the distinct mTLS roles. No client can fall back
// to a different endpoint or role on a connection or authorization error.
func open[T any](settings config.Namespace, direct func(hitch.DirectConfig) (*T, error), gateway func(hitch.GatewayConfig) (*T, error)) (*T, error) {
	cert, err := tls.LoadX509KeyPair(settings.CertificateFile, settings.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load Hitch client certificate: %w", err)
	}
	pem, err := os.ReadFile(settings.CAFile)
	if err != nil {
		return nil, fmt.Errorf("load Hitch trust bundle: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("Hitch trust bundle contains no certificates")
	}
	credentials := hitch.Credentials{Certificate: cert, RootCAs: roots}
	switch settings.Mode {
	case config.Direct:
		return direct(hitch.DirectConfig{SeedStores: settings.Seeds, Credentials: credentials, OperationTimeout: settings.OperationTimeout})
	case config.Gateway:
		return gateway(hitch.GatewayConfig{Endpoint: settings.Endpoint, Credentials: credentials, OperationTimeout: settings.OperationTimeout})
	default:
		return nil, errors.New("unknown Hitch connection mode")
	}
}

func OpenAdmin(settings config.Namespace) (*hitch.MessagingAdmin, error) {
	return open(settings, hitch.NewDirectMessagingAdmin, hitch.NewGatewayMessagingAdmin)
}

func NewHitch(settings config.Namespace) (*hitch.Client, error) {
	return open(settings, hitch.NewDirectClient, hitch.NewGatewayClient)
}

func OpenHitch(settings config.Namespace) (*hitch.Client, *hitch.Keyspace, error) {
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

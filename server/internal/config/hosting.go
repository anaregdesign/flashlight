package config

import (
	"errors"
	"github.com/anaregdesign/flashlight/sdks/go"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

// Product holds a validated product snapshot. Only the standalone Server can
// supply a dedicated listener with its own rotating client trust bundle.
type Product struct {
	settings   Server
	access     *httpserver.Access
	standalone bool
	open       OpenNamespaces
}

type OpenNamespaces func(Server) ([]hitchstore.Keyspace, func(), error)

func LoadHosted(lookup Lookup) (Product, error) {
	if lookup == nil {
		return Product{}, errors.New("configuration lookup required")
	}
	settings, err := loadServer(lookup, false)
	if err != nil {
		return Product{}, err
	}
	access, err := httpserver.NewAccess(settings.HTTP)
	if err != nil {
		return Product{}, err
	}
	return Product{settings: settings, access: access}, nil
}

func Standalone(s Server, listener *httpserver.Server) Product {
	return Product{settings: s, access: listener.Access(), standalone: true}
}

func WithNamespaces(p Product, open OpenNamespaces) Product {
	p.open = open
	return p
}

func WithWorkloads(p Product, workloads Workloads) Product {
	p.settings.Workloads = workloads
	return p
}

func Unpack(p Product) (Server, *httpserver.Access, bool, OpenNamespaces) {
	return p.settings, p.access, p.standalone, p.open
}

// Keyspaces returns the exact storage reservations before opening any clients.
func (p Product) Keyspaces() []string { return NamespaceKeyspaces(p.settings.Namespaces) }

// NamespaceKeyspaces returns storage reservations for validated Namespace names.
func NamespaceKeyspaces(names []string) []string {
	keys := make([]string, len(names))
	for i, name := range names {
		keys[i], _ = sdk.NamespaceKeyspace(name)
	} // validated by parseNamespaces
	return keys
}

// ClientCAFile names the inbound client trust bundle for the host's listener.
func (p Product) ClientCAFile() string { return p.settings.HTTP.ClientCAFile }

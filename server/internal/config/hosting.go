package config

import (
	"errors"
	"slices"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

// Product holds a validated product snapshot. Only the standalone Server can
// supply a dedicated listener with its own rotating client trust bundle.
type Product struct {
	settings   Server
	access     *httpserver.Access
	standalone bool
	open       OpenDatabases
}

type OpenDatabases func(Server) ([]hitchstore.Keyspace, func(), error)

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

func WithDatabases(p Product, open OpenDatabases) Product {
	p.open = open
	return p
}

func Unpack(p Product) (Server, *httpserver.Access, bool, OpenDatabases) {
	return p.settings, p.access, p.standalone, p.open
}

// Keyspaces returns an independent copy of the registered database names.
func (p Product) Keyspaces() []string { return slices.Clone(p.settings.Databases) }

// ClientCAFile names the inbound client trust bundle for the host's listener.
func (p Product) ClientCAFile() string { return p.settings.HTTP.ClientCAFile }

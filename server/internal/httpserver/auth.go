package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

type ChangeBinding struct {
	URI   string `json:"uri"`
	Group string `json:"group"`
}

type callerKey struct{}

// Caller returns the identity established by ProtectDocument.
func Caller(ctx context.Context) string {
	id, _ := ctx.Value(callerKey{}).(string)
	return id
}

// Callers lists the authorized document principals and optional change Groups.
func (a *Access) Callers() map[string]string {
	callers := make(map[string]string, len(a.document))
	for id := range a.document {
		callers[id] = a.groups[id]
	}
	return callers
}

type Access struct {
	trusted  func(*tls.ConnectionState) bool
	groups   map[string]string
	document map[string]struct{}
	metrics  map[string]struct{}
	probe    map[string]struct{}
}

func NewAccess(config Config) (*Access, error) {
	if config.ClientCAFile == "" || len(config.DocumentClientURIs) == 0 {
		return nil, errors.New("mTLS requires a client CA bundle, and at least one document client URI")
	}
	auth := &Access{}
	seen := make(map[string]struct{})
	for _, role := range []struct {
		name string
		uris []string
		set  *map[string]struct{}
	}{
		{"document", config.DocumentClientURIs, &auth.document},
		{"metrics", config.MetricsClientURIs, &auth.metrics},
		{"probe", config.ProbeClientURIs, &auth.probe},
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
	auth.groups = make(map[string]string)
	for _, b := range config.ChangeGroups {
		if _, ok := auth.document[b.URI]; !ok || !document.ValidMessagingName(b.Group) || b.Group == document.ProjectionGroup || auth.groups[b.URI] != "" {
			return nil, errors.New("each change group requires a unique document client URI and a valid, non-reserved group")
		}
		auth.groups[b.URI] = b.Group
	}
	return auth, nil
}

func parseClientURIs(values []string) (map[string]struct{}, error) {
	identities := make(map[string]struct{}, len(values))
	for _, value := range values {
		uri, err := url.Parse(value)
		if err != nil || !validClientURI(uri) || uri.String() != value {
			return nil, errors.New("client identity must be an absolute URI with a host, without credentials, wildcard, query or fragment")
		}
		identities[value] = struct{}{}
	}
	return identities, nil
}

func validClientURI(uri *url.URL) bool {
	return uri != nil && uri.IsAbs() && uri.Hostname() != "" && uri.User == nil &&
		!uri.ForceQuery && uri.RawQuery == "" && uri.Fragment == "" && !strings.ContainsAny(uri.Host+uri.Path, "*")
}

// Only the verified peer leaf identifies a caller. Never select one of several
// URI SANs based on which grant the current handler requires.
func clientIdentity(state *tls.ConnectionState) string {
	if state == nil || len(state.VerifiedChains) == 0 || len(state.VerifiedChains[0]) == 0 {
		return ""
	}
	leaf := state.VerifiedChains[0][0]
	if leaf == nil || len(leaf.URIs) != 1 || !validClientURI(leaf.URIs[0]) {
		return ""
	}
	return leaf.URIs[0].String()
}

func (a *Access) ProtectDocument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri := a.identity(r.TLS)
		if uri == "" {
			denyRPCClient(w, r, connect.CodeUnauthenticated, http.StatusUnauthorized)
			return
		}
		if _, ok := a.document[uri]; !ok {
			denyRPCClient(w, r, connect.CodePermissionDenied, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, uri)))
	})
}

var clientErrorWriter = connect.NewErrorWriter()

func denyRPCClient(w http.ResponseWriter, r *http.Request, code connect.Code, status int) {
	closeEarlyHTTP1(w, r)
	if clientErrorWriter.IsSupported(r) {
		_ = clientErrorWriter.Write(w, r, connect.NewError(code, errors.New(http.StatusText(status))))
		return
	}
	http.Error(w, http.StatusText(status), status)
}

func (a *Access) ProtectMetrics(next http.Handler) http.Handler {
	return a.protectRoute(next, a.metrics)
}

func (a *Access) protectHealth(next http.Handler) http.Handler {
	return a.protectRoute(next, a.document, a.metrics, a.probe)
}

func (a Access) Restrict(trust func(*tls.ConnectionState) bool) *Access {
	a.trusted = trust
	return &a
}
func (a *Access) identity(state *tls.ConnectionState) string {
	if a.trusted != nil && !a.trusted(state) {
		return ""
	}
	return clientIdentity(state)
}

func Unavailable(w http.ResponseWriter, r *http.Request) {
	denyRPCClient(w, r, connect.CodeUnavailable, http.StatusServiceUnavailable)
}

func (a *Access) protectRoute(next http.Handler, roles ...map[string]struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity := a.identity(r.TLS)
		if identity != "" {
			for _, role := range roles {
				if _, ok := role[identity]; ok {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		status := http.StatusForbidden
		if identity == "" {
			status = http.StatusUnauthorized
		}
		closeEarlyHTTP1(w, r)
		http.Error(w, http.StatusText(status), status)
	})
}

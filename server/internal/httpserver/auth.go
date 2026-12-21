package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

type ChangeBinding struct {
	URI   string `json:"uri"`
	Group string `json:"group"`
}

type callerKey struct{}

const publicCaller = "anonymous"

// Caller returns the identity established by protectDocument.
func Caller(ctx context.Context) string {
	id, _ := ctx.Value(callerKey{}).(string)
	return id
}

// Callers lists the authorized document principals and optional change Groups.
func (s *Server) Callers() map[string]string {
	if s.auth == nil {
		return map[string]string{publicCaller: ""}
	}
	callers := make(map[string]string, len(s.auth.document))
	for id := range s.auth.document {
		callers[id] = s.auth.groups[id]
	}
	return callers
}

type clientAuth struct {
	groups   map[string]string
	document map[string]struct{}
	metrics  map[string]struct{}
	probe    map[string]struct{}
}

func loadClientAuth(config Config) (*clientAuth, error) {
	if config.ClientCAFile == "" && len(config.DocumentClientURIs) == 0 && len(config.MetricsClientURIs) == 0 &&
		len(config.ProbeClientURIs) == 0 && len(config.ChangeGroups) == 0 {
		return nil, nil
	}
	if config.TLSCertFile == "" || config.ClientCAFile == "" || len(config.DocumentClientURIs) == 0 {
		return nil, errors.New("mTLS requires server TLS, a client CA bundle, and at least one document client URI")
	}
	auth := &clientAuth{}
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
		if err != nil || !uri.IsAbs() || uri.String() != value {
			return nil, errors.New("client identity must be an absolute URI in its certificate form")
		}
		identities[value] = struct{}{}
	}
	return identities, nil
}

func (a *clientAuth) protectDocument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri := publicCaller
		if a != nil {
			uri = allowedClientIdentity(r, a.document)
			if uri == "" {
				denyRPCClient(w, r, "client identity is not authorized for the Document API")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, uri)))
	})
}

var clientErrorWriter = connect.NewErrorWriter()

func denyRPCClient(w http.ResponseWriter, r *http.Request, message string) {
	closeEarlyHTTP1(w, r)
	if clientErrorWriter.IsSupported(r) {
		_ = clientErrorWriter.Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New(message)))
		return
	}
	http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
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
	return protectClientRoute(next, a.document, a.metrics, a.probe)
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
	return allowedClientIdentity(request, roles...) != ""
}

func allowedClientIdentity(request *http.Request, roles ...map[string]struct{}) string {
	if request.TLS == nil || len(request.TLS.VerifiedChains) == 0 || len(request.TLS.VerifiedChains[0]) == 0 {
		return ""
	}
	// A verified chain starts with the peer leaf. Other certificates in the
	// chain and HTTP headers do not establish a client identity.
	for _, uri := range request.TLS.VerifiedChains[0][0].URIs {
		identity := uri.String()
		for _, role := range roles {
			if _, ok := role[identity]; ok {
				return identity
			}
		}
	}
	return ""
}

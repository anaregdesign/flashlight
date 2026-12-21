package httpserver

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

func TestClientURIGrants(t *testing.T) {
	const valid = "spiffe://apps/billing"
	if grants, err := parseClientURIs([]string{valid}); err != nil || len(grants) != 1 {
		t.Fatalf("valid grant returned %v, %v", grants, err)
	}
	for _, grant := range []string{
		"", "relative", "urn:billing", "spiffe://:443/billing", "spiffe://user@apps/billing",
		"spiffe://apps/*", "spiffe://apps/%2A", "spiffe://*.apps/billing", valid + "?",
		valid + "?id=1", valid + "#fragment", valid + "%zz", valid + " ",
	} {
		if _, err := parseClientURIs([]string{valid, grant}); err == nil {
			t.Errorf("accepted invalid grant %q", grant)
		}
	}
}

func TestChangeGroupRejectsInvalidBindings(t *testing.T) {
	const client = "spiffe://apps/billing"
	const metrics = "spiffe://apps/metrics"
	if _, err := loadClientAuth(Config{ChangeGroups: []ChangeBinding{{URI: client, Group: "billing"}}}); err == nil {
		t.Fatal("accepted a change group without mTLS")
	}
	for name, bindings := range map[string][]ChangeBinding{
		"reserved worker":  {{URI: client, Group: document.ProjectionGroup}},
		"empty group":      {{URI: client}},
		"invalid group":    {{URI: client, Group: "two words"}},
		"missing URI":      {{Group: "billing"}},
		"unlisted client":  {{URI: "spiffe://apps/other", Group: "billing"}},
		"metrics identity": {{URI: metrics, Group: "billing"}},
		"ambiguous URI":    {{URI: client, Group: "billing"}, {URI: client, Group: "audit"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadClientAuth(Config{
				TLSCertFile: "server.pem", TLSKeyFile: "key.pem", ClientCAFile: "ca.pem",
				DocumentClientURIs: []string{client}, MetricsClientURIs: []string{metrics},
				ChangeGroups: bindings,
			})
			if err == nil {
				t.Fatalf("accepted bindings %+v", bindings)
			}
		})
	}
}

func TestChangeGroupComesOnlyFromVerifiedDocumentLeaf(t *testing.T) {
	const bound = "spiffe://apps/billing"
	const unbound = "spiffe://apps/reader"
	auth, err := loadClientAuth(Config{
		TLSCertFile: "server.pem", TLSKeyFile: "key.pem", ClientCAFile: "ca.pem",
		DocumentClientURIs: []string{bound, unbound},
		ChangeGroups:       []ChangeBinding{{URI: bound, Group: "billing"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cert := func(identity string) *x509.Certificate {
		uri, err := url.Parse(identity)
		if err != nil {
			t.Fatal(err)
		}
		return &x509.Certificate{URIs: []*url.URL{uri}}
	}
	for _, tc := range []struct {
		name       string
		leaf       string
		verified   bool
		wantStatus int
		wantGroup  string
	}{
		{"bound", bound, true, http.StatusNoContent, "billing"},
		{"document access only", unbound, true, http.StatusNoContent, ""},
		{"unknown identity", "spiffe://apps/unknown", true, http.StatusForbidden, ""},
		{"unverified identity", bound, false, http.StatusUnauthorized, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://flashlight.test/", nil)
			chain := []*x509.Certificate{cert(tc.leaf), cert(bound)}
			req.TLS = &tls.ConnectionState{PeerCertificates: chain}
			if tc.verified {
				req.TLS.VerifiedChains = [][]*x509.Certificate{chain}
			}
			req.Header.Set("X-Flashlight-Change-Group", "forged")
			var got string
			h := auth.protectDocument(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = (&Server{auth: auth}).Callers()[Caller(r.Context())]
				w.WriteHeader(http.StatusNoContent)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus || got != tc.wantGroup {
				t.Fatalf("document status %d, group %q, want %d and %q", rec.Code, got, tc.wantStatus, tc.wantGroup)
			}
		})
	}
}

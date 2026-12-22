# Flashlight Go SDK

Use Remote with Flashlight Server `v0.21.0` or [Direct](direct/) in a trusted process. Both use the same [Client API and contract](contract.md). The SDK imports the matching Protobuf module and exposes document fields, query operands and commit error details through package `sdk`.

## Install

```sh
go get github.com/anaregdesign/flashlight/sdks/go@v0.17.0
```

To upgrade, change the final path component of each Flashlight Go SDK import from `/sdk` to `/sdks/go`. Calls such as `sdk.NewClient` keep the same package name. Run `go mod tidy` and test the application after updating imports. Go releases use the GitHub tag prefix `sdks/go/v`.

## Read a document

Configure an [mTLS HTTP client](../../docs/mutual-tls.md#go-sdk) with a Document client certificate and the Flashlight server CA. Use an HTTPS URL, select a registered namespace and pass a context with a deadline to each unary call.

```go
package example

import (
	"context"
	"net/http"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func readUser(ctx context.Context, httpClient *http.Client, baseURL string) (sdk.Document, error) {
	db := sdk.NewClient(httpClient, baseURL).Namespace("blog")
	return db.Get(ctx, sdk.Key{Collection: "users", ID: "001"}, sdk.DocumentMask{"name"})
}
```

For updates, use the [write and query examples](../../docs/service-client-release.md#write-and-patch-with-json). Reconcile an uncertain commit before submitting another write. For [change streams](../../docs/changes.md#consume-changes), acknowledge a delivery only after its effects are durable.

## Select a document for cleanup

In a collection enabled for [Document TTL](../../docs/document-ttl.md),
use `op, err = op.WithTTL(deadline)` on a full Put before `Apply` or
returning it from a transaction. Supply an exact microsecond timestamp.
Reads include the optional `Document.ExpireTime` even with an empty mask.
Replacing the document without a deadline removes the selection. A patch
keeps it. Applications still enforce access deadlines.

## Develop from a checkout

Run `go test -race ./...` from `sdks/go/` to test against the local Protobuf module. Run `GOWORK=off go test -race ./...` to test the pinned dependency used by applications.

## Change positions (FL-PROJ-SCALE-01)

A reader selects a zero-based partition in its Namespace. The transport
accepts indices 0 through 131071, derived from the 1 MiB layout budget
and one 64-bit guard per position. The Server still checks the actual
Topic count and caller grants. An ACK uses exactly the same Namespace,
consumer and partition as the frame. A reader does not need assignment
management permissions. See [Flashlight #148](https://github.com/anaregdesign/flashlight/issues/148).

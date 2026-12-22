# Service client setup

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Use the [module and image versions](../README.md#go-module-releases) for this release. See the [release notes](https://github.com/anaregdesign/flashlight/releases) for other versions.

Install the SDK in your application's Go module and pull the Server image for the examples below.

```sh
go get github.com/anaregdesign/flashlight/sdks/go@v0.17.0
image=ghcr.io/anaregdesign/flashlight:v0.21.0
docker pull "$image"
```

Import `github.com/anaregdesign/flashlight/sdks/go` in Go. The SDK selects `github.com/anaregdesign/flashlight/pb` v0.12.0. Use [SDK aliases](database-design.md#go-sdk-types) for field values, query operands and error details. To check the published modules, run `GOWORK=off go test ./...` in the application module without local replacements.

The Server image includes all [six commands](admin.md). Use matching binaries for initialization, serving, probes, projection workers, Group management and rebuilds. This release uses manifest version 5 without [Document TTL](document-ttl.md) or 6 with it. The expiry index below illustrates application-owned deletion. An ordinary timestamp field never enables automatic cleanup.

## Start the Server with an expiry index

Skip this build if you pulled the Server image above. To test a source checkout, build a local image.

```sh
image=flashlight:local
docker build --tag "$image" .
```

Provision a [Hitch cluster](configuration.md#hitch-connection) and reserve a fresh, empty Keyspace. Grant the service principal access on every Store, for example `HITCH_STORE_KEYSPACE_GRANTS=coordinator/server=flashlight.authrecords`. In Direct mode, ensure all advertised origins are reachable from the Docker network (`hitch-network` below). Write the following to `hitch.env`.

```dotenv
FLASHLIGHT_NAMESPACE=authrecords
FLASHLIGHT_NAMESPACES=["authrecords"]
FLASHLIGHT_HITCH_MODE=direct
FLASHLIGHT_HITCH_SEEDS=1=https://store-1:8443,2=https://store-2:8443,3=https://store-3:8443
FLASHLIGHT_HITCH_CA_FILE=/hitch-tls/ca.pem
FLASHLIGHT_HITCH_CERT_FILE=/hitch-tls/coordinator.pem
FLASHLIGHT_HITCH_KEY_FILE=/hitch-tls/coordinator-key.pem
```

For Gateway mode use the following complete `hitch.env` instead. Give the `server` client access to `authrecords` on each Gateway, as in the [principal mapping example](hitch.md#authorize-the-route). Only the Gateway endpoint must be reachable from `hitch-network`.

```dotenv
FLASHLIGHT_NAMESPACE=authrecords
FLASHLIGHT_NAMESPACES=["authrecords"]
FLASHLIGHT_HITCH_MODE=gateway
FLASHLIGHT_HITCH_ENDPOINT=https://gateway:8443
FLASHLIGHT_HITCH_CA_FILE=/hitch-tls/ca.pem
FLASHLIGHT_HITCH_CERT_FILE=/hitch-tls/client.pem
FLASHLIGHT_HITCH_KEY_FILE=/hitch-tls/client-key.pem
```

Mount only the selected client certificate, its key and the corresponding server CA from `./hitch-tls`. Declare the expiry index when initializing. Store `expiry_ms` as an `integer_value` in Unix milliseconds. See [secondary index semantics](query.md#declare-indexes-at-initialization).

```sh
docker run --rm --entrypoint /usr/local/bin/flashlight-init \
  --network hitch-network --env-file hitch.env \
  --mount "type=bind,source=$(pwd)/hitch-tls,target=/hitch-tls,readonly" \
  --env 'FLASHLIGHT_INDEXES=[{"collection":"auth_records","name":"by_expiry","fields":[{"path":["expiry_ms"],"type":"int64"}]}]' \
  "$image"
```

Place the server certificate, server key, and client CA bundle in `./tls`. The server certificate must cover `localhost` for the example endpoint. Issue a Document certificate with the service URI as its only URI SAN. Keep the private key with the application. Give container UID `65532` read access to the mounted files. Use the [mTLS HTTP client](mutual-tls.md#go-sdk) for `https://localhost:8080`.

```sh
docker run -d --name flashlight \
  --network hitch-network --env-file hitch.env \
  --publish 127.0.0.1:8080:8080 \
  --mount "type=bind,source=$(pwd)/hitch-tls,target=/hitch-tls,readonly" \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/server-key.pem \
  --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/client-ca.pem \
  --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://example.internal/services/auth"]' \
  "$image"
```

The Server opens the existing manifest and index. No local data volume or separate index build is needed.

## Write and patch with JSON

Select the namespace with `client := connection.Namespace("authrecords")` after creating an SDK client. Pass a JSON object string to `client.Put` for an insert or full replacement. Pass a JSON object string and a field mask to `client.Patch` to update selected paths. For an SDK mask, use dot-separated paths such as `profile.name`. A selected path missing from the patch body is deleted. Pass an existence or update-time precondition, or `nil` for an unconditional write. [Field path syntax](database-design.md#field-masks)

The SDK accepts one UTF-8 JSON object and returns `INVALID_ARGUMENT` for malformed input, duplicate keys, or trailing values before sending a request. The SDK converts the object to a typed `sdk.MapValue` for `Apply`. Direct ConnectRPC clients supply that typed message, including when they use ProtoJSON for transport.

```go
package example

import (
	"context"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func suspendAccount(ctx context.Context, client *sdk.Namespace, account sdk.Document) (time.Time, error) {
	return client.Patch(ctx, account.Key, `{"active":false}`, sdk.DocumentMask{"active"}, sdk.UpdatedAt(account.UpdateTime))
}
```

The SDK converts integer literals to signed 64-bit values when they fit, then to unsigned 64-bit values when possible. Fractions, exponent notation, and integers outside those ranges become exact decimals. JSON strings remain strings, including date and timestamp text.

## Write typed values

Use `sdk.TypedPutOperation` or `sdk.TypedPatchOperation` with a `*sdk.MapValue` to select exact types, including `sdk.Date` and `sdk.Timestamp`. Choose a concrete `sdk.Value_*` variant for each field. This example inserts an indexed expiration time and stores an explicit null for the last use.

```go
package example

import (
	"context"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func createGrant(ctx context.Context, client *sdk.Namespace, id sdk.ID, expiry time.Time) (*time.Time, error) {
	key := sdk.Key{Collection: "auth_records", ID: id}
	body := &sdk.MapValue{Fields: map[string]*sdk.Value{
		"expiry_ms": {Kind: &sdk.Value_IntegerValue{IntegerValue: expiry.UnixMilli()}},
		"last_use":  {Kind: &sdk.Value_NullValue{NullValue: sdk.NullValue_NULL_VALUE_NULL}},
	}}
	return client.Apply(ctx, sdk.TypedPutOperation(key, body, sdk.Exists(false)))
}
```

For partial updates, handle the error from `sdk.TypedPatchOperation` before passing its operation to `client.Apply`.

## Query and apply update-time checks

Read one bounded page of records with `expiry_ms` strictly below the supplied cutoff. For additional pages, use `NextPageToken` with the same index and cutoff until the token is empty, even when a page is short. The application enforces expiration and uses each result's `UpdateTime` when deleting a record. [Query ranges and pagination](query.md#run-a-query)

```go
package example

import (
	"context"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func expiringRecords(ctx context.Context, client *sdk.Namespace, beforeMillis int64, pageToken string) (sdk.Page, error) {
	return client.Query(ctx, sdk.Query{
		Collection: "auth_records",
		Index:      "by_expiry",
		NextRange:  &sdk.Range{Upper: &sdk.Scalar{Value: &sdk.Scalar_IntegerValue{IntegerValue: beforeMillis}}},
		PageSize:   25,
		PageToken:  pageToken,
		Mask:       sdk.DocumentMask{"expiry_ms"},
	})
}
```

Use `client.BatchGet` to read the account, OAuth client, and grant; the observations need not come from one snapshot. A result with a nil `Document` represents a missing key. After validating their state, guard all three observations while consuming the grant and inserting the new token record. A successful guarded Apply validates the observations together. Supply distinct keys and a JSON object string for the token body.

```go
package example

import (
	"context"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func consumeGrant(ctx context.Context, client *sdk.Namespace, account, oauthClient, grant sdk.Document, tokenID sdk.ID, tokenBodyJSON string) (*time.Time, error) {
	tokenKey := sdk.Key{Collection: "auth_records", ID: tokenID}
	put, err := sdk.PutOperation(tokenKey, tokenBodyJSON, sdk.Exists(false))
	if err != nil {
		return nil, err
	}
	return client.Apply(ctx,
		sdk.CheckOperation(account.Key, sdk.UpdatedAt(account.UpdateTime)),
		sdk.CheckOperation(oauthClient.Key, sdk.UpdatedAt(oauthClient.UpdateTime)),
		sdk.DeleteOperation(grant.Key, sdk.UpdatedAt(grant.UpdateTime)),
		put,
	)
}
```

`Check` leaves the checked document and its timestamps intact. Use a timestamp only with its original key and namespace history. It increases across deletion and recreation on that key. Different keys may have equal or out-of-order timestamps. An update-time check returns `NOT_FOUND` for a missing document and `ABORTED` for a stale time. Either result leaves the entire batch unapplied. `Apply` returns the time assigned to all Put operations in the batch, or `nil` when the batch contains no Puts.

## Consume document changes

The expiry index above is synchronous. To consume changes or move index maintenance to a worker, [provision a feed](changes.md#provision-the-feed) before initialization of a fresh Keyspace. Use [Watch or manual streaming](changes.md#consume-changes) with a Group-bound mTLS certificate. `client.Watch` acknowledges the full range after all handlers return success. `client.WatchChanges` exposes frames for explicit `AckChanges` calls. Both paths can redeliver events. For indexes declared asynchronous, see [Query and Count](changes.md#query-and-count). Use a synchronous index when delayed visibility would break expiry processing.

## Run an optimistic transaction

Use `client.RunTransaction` when a decision depends on the state of up to 32 distinct, known keys. The initial `BatchGet` can read different committed cuts, and the encoded reply must fit the 4 MiB response limit. The callback receives the results in key order and can return one write per declared key. Build writes using `PutOperation`, `PatchOperation`, or `DeleteOperation`, and handle errors from the first two. The SDK validates every observation together in one atomic `Apply`. This also applies when the callback returns no writes: checks are submitted for all keys. For missing keys, the check validates current absence, not that no intervening create and delete occurred. Transactions do not support range reads or prevent phantoms.

The callback can run up to five times after definite stale observations. Keep it free of external side effects, and do not treat unvalidated observations or a callback error as a successful read-only transaction. An uncertain commit ends the transaction; reconcile before resubmitting. The [Hitch transaction budget](database-design.md#storage-engine-boundary) also applies. The returned update time is shared by every Put, and the return value is `nil` if no Put committed on success.

For a known group of contended keys, create a shared limiter with `sdk.NewTransactionLimiter(client, maxConcurrent)` and call its `RunTransaction` method from goroutines that target the group. Each transaction holds a slot until completion, and the original context deadline includes the wait for a slot and any retries. Allocate separate limiters for unrelated key groups. Each limiter coordinates transactions that use its instance in the same process. Keep the callback independent of other transactions through the same limiter.

This transaction suspends an active account when a separate approval document authorizes the change.

```go
package example

import (
	"context"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func suspendAfterApproval(ctx context.Context, client *sdk.Namespace, accountKey, approvalKey sdk.Key) (*time.Time, error) {
	return client.RunTransaction(ctx, []sdk.Key{accountKey, approvalKey}, func(_ context.Context, results []sdk.BatchGetResult) ([]sdk.Operation, error) {
		account, approval := results[0].Document, results[1].Document
		if account == nil || approval == nil || !account.Fields["active"].GetBooleanValue() || !approval.Fields["approved"].GetBooleanValue() {
			return nil, nil
		}
		patch, err := sdk.PatchOperation(accountKey, `{"active":false}`, sdk.DocumentMask{"active"}, nil)
		if err != nil {
			return nil, err
		}
		return []sdk.Operation{patch}, nil
	})
}
```

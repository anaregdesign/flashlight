# Service client setup

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Use matching Flashlight Server, Protobuf, and SDK versions. The examples use the Server image and Go workspace from the same checkout.

To import an unreleased SDK from a separate Go module, add its module and the Flashlight `pb` and `sdk` modules to a Go workspace. Run this from a directory without an existing `go.work` file.

```sh
go work init /path/to/consumer /path/to/flashlight/pb /path/to/flashlight/sdk
```

## Start the Server and build the expiry index

For a fresh database, initialize the volume and start the Server with Admin RPCs enabled. Create the index over Admin RPC while the Server is running. Store `expiry_ms` as an `integer_value` in Unix milliseconds. [Secondary index semantics](query.md#create-and-maintain-an-index)

```sh
image=flashlight:local
docker build --tag "$image" .
docker volume create flashlight-data

docker run --rm --entrypoint /usr/local/bin/flashlight-init \
  --mount type=volume,source=flashlight-data,target=/data \
  "$image"
```

Place the server certificate, server key, and client CA bundle in `./tls`. The server certificate must cover `localhost` for the example endpoint. Issue separate client certificates and keys for the configured service and Admin operator URIs. Give container UID `65532` read access to its mounted TLS files. Use the mTLS HTTP client from the Go SDK example for `https://localhost:8080`. [Mutual TLS setup](mutual-tls.md#go-sdk)

```sh
docker run -d --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount type=volume,source=flashlight-admin,target=/admin \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/server-key.pem \
  --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/client-ca.pem \
  --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://example.internal/services/auth"]' \
  --env 'FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS=["spiffe://example.internal/admin/operator"]' \
  --env FLASHLIGHT_ADMIN_DIR=/admin \
  "$image"
```

From a shell with the `admin_rpc` function and operator credentials, start the index job and wait for `GetOperation` to report `OPERATION_STATE_SUCCEEDED`. Use an independent archive mount for production backup. [Admin RPC examples](admin.md#inspect-the-service-and-run-maintenance)

```sh
response=$(admin_rpc StartIndexCreation '{
  "requestId":"create-auth-expiry-v1",
  "index":{"collection":"auth_records","name":"by_expiry","fields":[
    {"path":["expiry_ms"],"type":"INDEX_FIELD_TYPE_INT64"}
  ]}
}')
operation_id=$(printf '%s\n' "$response" | jq -er '.operation.id')
admin_rpc GetOperation "$(jq -nc --arg id "$operation_id" '{operationId: $id}')"
```

## Query and apply update-time checks

Read one bounded page of records with `expiry_ms` strictly below the supplied cutoff. For additional pages, use `NextPageToken` with the same index and cutoff. The application enforces expiration and uses each result's `UpdateTime` when deleting a record. [Query ranges and pagination](query.md#run-a-query)

```go
import (
	"context"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdk"
)

func expiringRecords(ctx context.Context, client *sdk.Client, beforeMillis int64, pageToken string) (sdk.Page, error) {
	return client.Query(ctx, sdk.Query{
		Collection: "auth_records",
		Index:      "by_expiry",
		NextRange:  &flashlightv1.Range{Upper: &flashlightv1.Scalar{Value: &flashlightv1.Scalar_IntegerValue{IntegerValue: beforeMillis}}},
		PageSize:   25,
		PageToken:  pageToken,
		Select:     sdk.DocumentMask{"expiry_ms"},
	})
}
```

Use `client.BatchGet` to read the account, OAuth client, and grant from one snapshot. A result with a nil `Document` represents a missing key. After validating their state, guard the account and client while consuming the grant and inserting the new token record. Supply distinct keys and a typed Protobuf `MapValue` for the token body.

```go
func consumeGrant(ctx context.Context, client *sdk.Client, account, oauthClient, grant sdk.Document, tokenID sdk.ID, tokenBody *flashlightv1.MapValue) ([]time.Time, error) {
	tokenKey := sdk.Key{Collection: "auth_records", ID: tokenID}
	return client.Apply(ctx,
		sdk.CheckOperation(account.Key, sdk.UpdatedAt(account.UpdateTime)),
		sdk.CheckOperation(oauthClient.Key, sdk.UpdatedAt(oauthClient.UpdateTime)),
		sdk.DeleteOperation(grant.Key, sdk.UpdatedAt(grant.UpdateTime)),
		sdk.PutOperation(tokenKey, sdk.NewPut(tokenBody, sdk.Exists(false))),
	)
}
```

`Check` leaves the checked document and its timestamps intact. An update-time check returns `NOT_FOUND` for a missing document and `ABORTED` for a stale time. Either result leaves the entire batch unapplied. Only `Put` operations return new update times, in request order.

## Run an optimistic transaction

Use `client.RunTransaction` when writes depend on the current state of up to 32 distinct, known keys. Each attempt reads those keys from one snapshot. The callback receives the results in key order and can return one `PutOperation` or `DeleteOperation` per declared key. The SDK guards every key in the same atomic `Apply`, including keys the callback only reads. A callback that returns no writes completes using the snapshot alone.

The callback can run up to five times if another writer changes a guarded key. Keep it free of external side effects. A callback error or an uncertain commit result ends the transaction. The returned update times follow the callback's `Put` order.

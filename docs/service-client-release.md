# Service client release v0.2.0

Use the matching Flashlight artifacts for service-client mTLS, indexed `Query`, and `CheckRevision` guards in atomic `Apply` batches.

| Artifact | Version |
| --- | --- |
| Protobuf contract and generated Connect client | `pb/v0.2.0` |
| Go SDK | `sdk/v0.2.0` |
| Server Go module | `server/v0.2.0` |
| Server container image | `ghcr.io/anaregdesign/flashlight:v0.2.0` |

From a new directory, pin the SDK and Protobuf dependencies in a standalone Go module.

```sh
GOWORK=off go mod init example.com/flashlight-consumer
GOWORK=off go get github.com/anaregdesign/flashlight/sdk@v0.2.0 \
  github.com/anaregdesign/flashlight/pb@v0.2.0
```

## Start the Server and build the expiry index

For a fresh database, initialize the volume and create the index before starting the Server. To create an index on an existing database, stop the Server first. Store `expiry_ms` as a JSON integer in Unix milliseconds. [Secondary index semantics](query.md#create-and-maintain-an-index)

```sh
image=ghcr.io/anaregdesign/flashlight:v0.2.0
docker pull "$image"
docker volume create flashlight-data

docker run --rm \
  --mount type=volume,source=flashlight-data,target=/data \
  --env FLASHLIGHT_OPERATION=init \
  "$image"

docker run --rm \
  --mount type=volume,source=flashlight-data,target=/data \
  --env FLASHLIGHT_OPERATION=index-create \
  --env FLASHLIGHT_INDEX_COLLECTION=auth_records \
  --env FLASHLIGHT_INDEX_NAME=by_expiry \
  --env 'FLASHLIGHT_INDEX_FIELDS=[{"path":["expiry_ms"],"type":"int64"}]' \
  "$image"
```

Place the server certificate, server key, and client CA bundle in `./tls`. For this local example, the server certificate covers `localhost`. Issue the service's client certificate with the URI SAN configured below. Give the container UID `65532` read access to its mounted TLS files and give the service client its own certificate, key, and server CA bundle. Reuse the mTLS HTTP client from the Go SDK example for `https://localhost:8080`. [Mutual TLS setup](mutual-tls.md#go-sdk)

```sh
docker run -d --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/server-key.pem \
  --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/client-ca.pem \
  --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://example.internal/services/auth"]' \
  "$image"
```

## Query and apply revision guards

Read one bounded page of records with `expiry_ms` strictly below the supplied cutoff. For additional pages, use `NextPageToken` with the same index and cutoff. The application enforces expiration and uses each result's revision when deleting a record. [Query ranges and pagination](query.md#run-a-query)

```go
import (
	"context"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdk"
)

func expiringRecords(ctx context.Context, client *sdk.Client, beforeMillis int64, pageToken string) (*flashlightv1.QueryResponse, error) {
	return client.Query(ctx, &flashlightv1.QueryRequest{
		Collection: "auth_records",
		Index:      "by_expiry",
		NextRange:  &flashlightv1.Range{Upper: &flashlightv1.Scalar{Value: &flashlightv1.Scalar_Int64Value{Int64Value: beforeMillis}}},
		PageSize:   25,
		PageToken:  pageToken,
	})
}
```

Use `client.Get` to read the account, OAuth client, and grant. After validating their state, guard the account and client while consuming the grant and inserting the new token record. Supply distinct keys and a JSON object for `tokenJSON`.

```go
func consumeGrant(ctx context.Context, client *sdk.Client, account, oauthClient, grant *flashlightv1.Document, tokenID string, tokenJSON []byte) (*flashlightv1.ApplyResponse, error) {
	check := func(doc *flashlightv1.Document) *flashlightv1.Operation {
		return &flashlightv1.Operation{
			Key: doc.GetKey(),
			Change: &flashlightv1.Operation_CheckRevision{CheckRevision: &flashlightv1.CheckRevision{
				ExpectedRevision: doc.GetRevision(),
			}},
		}
	}
	return client.Apply(ctx, check(account), check(oauthClient), &flashlightv1.Operation{
		Key: grant.GetKey(),
		Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{
			ExpectedRevision: grant.GetRevision(),
		}},
	}, &flashlightv1.Operation{
		Key: &flashlightv1.DocumentKey{Collection: "auth_records", Id: tokenID},
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
			JsonBody:  tokenJSON,
			Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}},
		}},
	})
}
```

`CheckRevision` keeps the checked document, revision, and index entries intact. A missing document returns `NOT_FOUND`, and a stale revision returns `ABORTED`. Either result leaves the entire batch unapplied. Only `Put` operations return fresh revisions, in request order.

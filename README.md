# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC. Flint is the first client.

## Quick start

Use Go 1.26.0 or later. Start Flashlight with a dedicated data directory whose parent exists.

```sh
go run ./cmd/flashlight -data ./flashlight-data
```

Flashlight listens on `127.0.0.1:8080` by default. Set `-listen` to change the address. A listener outside numeric loopback requires `-tls-cert` and `-tls-key`. Restrict access to authorized application hosts on a private network. The service relies on the deployment to control access.

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `List` | Read one page of a collection in ID order. |
| `Write` | Apply conditional creates, replacements, and deletes in one durable batch. Replacements and deletes require the current revision. |

Go clients can import `github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect`. In Connect JSON requests, `jsonBody` contains base64-encoded JSON bytes. This example stores `{"active":true}` and reads it back.

```sh
curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Write \
  -H 'Content-Type: application/json' \
  --data '{"operations":[{"key":{"collection":"accounts","id":"example"},"create":{"jsonBody":"eyJhY3RpdmUiOnRydWV9"}}]}'

curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Get \
  -H 'Content-Type: application/json' \
  --data '{"key":{"collection":"accounts","id":"example"}}'
```

## Development

Use Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

```sh
buf lint
buf format --diff --exit-code
buf generate
go mod tidy -diff
go vet ./...
go test -race ./...
go build ./...
```

[CI](.github/workflows/ci.yml) runs these checks on pull requests and pushes to `main`. It also checks that regenerating the Protobuf code leaves the checked-in files unchanged.

## Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and Flint integration. The [implementation plan](docs/implementation-plan.md) covers offline recovery tools, Flint integration, and the milestones leading to leaderless high availability.

## Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.

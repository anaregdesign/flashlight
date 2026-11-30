# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC. Flint is the first client.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go client with `Get`, `List`, and `Write` methods. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Quick start

Use Go 1.26.0 or later. Install Flashlight and start the service with a dedicated data directory whose parent exists.

```sh
go install github.com/anaregdesign/flashlight/server/cmd/flashlight@v0.0.0
flashlight -data ./flashlight-data
```

Flashlight listens on `127.0.0.1:8080` by default. Set `-listen` to change the address. A listener outside numeric loopback requires `-tls-cert` and `-tls-key`. Restrict access to authorized application hosts on a private network. The service relies on the deployment to control access.

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `List` | Read one page of a collection in ID order. |
| `Write` | Apply conditional creates, replacements, and deletes in one durable batch. Replacements and deletes require the current revision. |

Go clients can import `github.com/anaregdesign/flashlight/sdk` or use the ConnectRPC bindings in `pb` directly. In Connect JSON requests, `jsonBody` contains base64-encoded JSON bytes. This example stores `{"active":true}` and reads it back.

```sh
curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Write \
  -H 'Content-Type: application/json' \
  --data '{"operations":[{"key":{"collection":"accounts","id":"example"},"create":{"jsonBody":"eyJhY3RpdmUiOnRydWV9"}}]}'

curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Get \
  -H 'Content-Type: application/json' \
  --data '{"key":{"collection":"accounts","id":"example"}}'
```

## Go module releases

Each Go module has its own version tags and installation command.

| Module | Initial tag | Installation |
| --- | --- | --- |
| `pb` | `pb/v0.0.0` | `go get github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect@v0.0.0` |
| `sdk` | `sdk/v0.0.0` | `go get github.com/anaregdesign/flashlight/sdk@v0.0.0` |
| `server` | `server/v0.0.0` | `go install github.com/anaregdesign/flashlight/server/cmd/flashlight@v0.0.0` |

For a new API version, release `pb` first and pin that version in the SDK and server before tagging them. The [release workflow](.github/workflows/release-go.yml) checks the tagged source and builds or installs the published module in a fresh Go module before creating a GitHub Release. Go resolves the version from the Git tag, so verify the source before pushing it.

## Development

Run the server from a checkout with `go -C server run ./cmd/flashlight -data ../flashlight-data`. Use Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

```sh
(cd pb && buf lint && buf format --diff --exit-code && buf generate)
go test -race ./pb/... ./sdk/... ./server/...
go build ./pb/... ./sdk/... ./server/...
```

[CI](.github/workflows/ci.yml) runs these checks on pull requests and pushes to `main`. It checks each Go module independently and verifies that regeneration leaves the checked-in files unchanged.

## Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and Flint integration. The [implementation plan](docs/implementation-plan.md) covers offline recovery tools, Flint integration, and the milestones leading to leaderless high availability.

## License

Flashlight and its `pb`, `sdk`, and `server` modules are licensed under the [MIT License](LICENSE).

## Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.

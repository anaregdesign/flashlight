# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC. Flint is the first client.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go SDK module for the client-facing API. The generated client under `pb/` is the current entry point for Go clients. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Quick start

Use Go 1.26.0 or later. Start Flashlight with a dedicated data directory whose parent exists.

```sh
go -C server run ./cmd/flashlight -data ../flashlight-data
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

## Go Protobuf releases

The generated messages and ConnectRPC bindings are published from the standalone `github.com/anaregdesign/flashlight/pb` module. For example, install the Connect client at version `v0.1.0` with this command after publishing that version.

```sh
go get github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect@v0.1.0
```

To publish a stable Go module version, push an annotated tag of the form `pb/v0.X.Y` or `pb/v1.X.Y` on a verified commit from `main`.

```sh
git fetch origin main
git tag -a pb/v0.1.0 FETCH_HEAD -m 'Release Flashlight Protobuf Go v0.1.0'
git push origin refs/tags/pb/v0.1.0
```

The [release workflow](.github/workflows/release-go-proto.yml) checks the tagged source and builds the tagged package in a fresh Go module before creating the GitHub Release. Go resolves the version from the Git tag. Check the source and generated files before pushing because Go clients can resolve the tag while the workflow runs.

## Development

Use Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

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

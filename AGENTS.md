# Flashlight repository instructions

## Compatibility and naming

- Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases. Public APIs, RPC and Protobuf contracts, SDKs, configuration, on-disk formats, and backup formats may change in every release.
- Remove compatibility-only code, including aliases, adapters, fallback codecs, and automatic migrations.
- Name handwritten packages, files, types, functions, tests and examples by purpose. Omit release and format numbers from their names. Keep release tags, dependency pins, protocol constants and format checks explicit.
- Use only the `flashlight.v1` Protobuf namespace for now. Update it in place. Keep the generated package names and RPC paths. In handwritten Go, import Flashlight messages as `pb` and the generated Connect bindings as `pbconnect`.
- Choose the simplest correct interface and data model for current requirements. Make breaking changes when they improve the design.
- Require a valid Flashlight manifest in a dedicated Hitch Keyspace and use the current Flashlight codec when accessing records. Keep data transfer between releases explicit and preserve the source.

## Command boundary

- Keep `server/cmd/` focused on environment configuration, explicit dependency assembly, resource ownership, output, and process signals and exits. The `flashlight` binary always serves. Keep initialization in its dedicated command. Serve anonymous probes only on the private health listener.
- Define environment settings with typed readers in `server/internal/config`. Launch the commands without arguments. Keep the configuration reference and Docker defaults aligned with the schema.
- Keep listener TLS, probes and process shutdown in the Server. Share product settings, trust checks and resource ownership through `server/hosting`. Keep Document RPC admission, per-call deadlines and measurement in `sdks/go/direct`. Keep Protobuf conversion and RPC transport rules in `sdks/go/direct/internal/connectapi`.
- Keep document behavior in `sdks/go/direct/document` and Keyspace initialization and persistence in `sdks/go/direct/hitchstore`.

## Hitch storage boundary

- Keep document semantics, Query and secondary index rules, and storage orchestration in Flashlight. Use the public Hitch SDK for persistent reads and guarded atomic writes. Do not access Tarp or Hitch Store internals from Flashlight.
- Reject any atomic request that does not fit one Hitch transaction. Never replay an unknown commit outcome. Do not promise a shared read snapshot across Hitch shard reads or pagination.
- When Flashlight needs a missing Hitch capability or identifies a Hitch performance gap, open or reuse an Issue in [Hitch](https://github.com/anaregdesign/hitch/issues) and link it from the originating Flashlight Issue. Describe the required behavior or performance target, affected Store and SDK versions, and reproduction details where available.
- See the [storage engine boundary](docs/database-design.md#storage-engine-boundary) for ownership and performance triage.

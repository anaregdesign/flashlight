# Flashlight service contract

## Scope

Flashlight stores documents and serves queries and change feeds. The application decides which documents and fields a user may access.

[Issue #139](https://github.com/anaregdesign/flashlight/issues/139) tracks the authentication change and documentation checks.

## Common glossary

The [Go SDK glossary](../sdks/go/contract.md#glossary) defines Client,
Direct, Remote and trusted host. The [environment](environment.md) defines
the product prefix and setting scope. [Authentication](authentication.md#glossary)
defines the application identity and grant. [Prometheus](prometheus.md)
defines handler and admission measurements. [Document and namespace design](database-design.md) and the [storage glossary](storage-contracts.md#glossary) cover product terms.

The [hosting glossary](hosting.md#glossary) defines the host and shared service boundary.

## Requirements

| IDs | Contract | Responsibility |
| --- | --- | --- |
| FL-NS-01 to FL-NS-05 | [Namespace](namespace.md) | Resolve an explicit Namespace, isolate data and share projection capacity. |
| FL-HOST-01 to FL-HOST-06 | [Hosting](hosting.md) | Load and mount the authenticated Document API and its metrics. Drain the Runtime before releasing storage. |
| TTL-01 to TTL-04 | [Document TTL](document-ttl.md) | Select disposable data explicitly, fence renewal and delete in bounded passes. |
| GO-01 to GO-06 | [Go SDK](../sdks/go/contract.md) | Bind the caller and execution route. Share behavior across Direct and Remote. |
| CFG-01 to CFG-07 | [Environment](environment.md) | Load and validate the command settings before startup. |
| AUTH-01 to AUTH-03 | [Authentication](authentication.md) | Bind one verified URI SAN to exact grants. Leave user authorization to the application. |
| MET-01 to MET-04 | [Prometheus](prometheus.md) | Prefix product metrics and separate RPC observations from admission. |
| OPS-01 to OPS-02 | [Health probes](prometheus.md#health-probes) | Check liveness and readiness on the private HTTP listener. |
| DOC-01 to DOC-03 | [Verification](verification.md) | Keep the contract, checks and README navigable in the same order across products. |



## Accepted and rejected examples

- **Accepted** — A Document caller reads a registered Namespace. A metrics caller scrapes the Server.
- **Rejected** — A metrics identity cannot read a document. A change request cannot select a Group reserved for projections.

See the [identity examples](authentication.md#accepted-and-rejected-examples)
for missing credentials and ambiguous names.

## Verification

The [verification record](verification.md) maps the requirements to Lean
claims, executable tests, assumptions and remaining limits.

## Migration

Use only fresh, explicitly initialized Keyspaces. RPCs and metrics require mTLS even on loopback. Configure a nonempty
`FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` list. Use disjoint Document and metrics identities. Move probes to the [private HTTP listener](configuration.md#private-http-probes). Background
metrics require the same incoming TLS files when enabled. Supply a client
certificate through the existing SDK transport. See [mTLS setup](mutual-tls.md)
and [operations](operations.md).

See [configuration](configuration.md) for the generated settings reference
and [Prometheus](prometheus.md) for dashboard changes.

## Product contract

Read [document and transaction behavior](database-design.md), [queries](query.md)
and [change feeds](changes.md) before configuring a caller. A change Group
must be bound to the authenticated Document URI. The [storage contracts](storage-contracts.md)
specify Apply, delivery and admission. [Assignment](assignment.md),
[projection](projection-engine.md), [governor](governor.md) and
[rebuild](rebuild.md) describe the background work.

# Flashlight repository instructions

## Compatibility before v1

- Flashlight provides no backward compatibility guarantees for any `v0.*.*` release. Public APIs, RPC contracts, and on-disk formats may change between any two v0 releases.
- Remove code that exists solely for backward compatibility when you find it. Avoid adding compatibility aliases, adapters, and fallback paths.
- Choose the simplest correct interface and data model for current requirements. Make breaking changes when they improve the design.
- Reject unsupported on-disk formats before modifying data.

## Tarp storage boundary

- Keep document semantics, Query and secondary index rules, and storage orchestration in Flashlight. Use Tarp for ordered key-value storage, atomic durable batches, snapshots, recovery, compaction, and backup and restore.
- When Flashlight needs a missing Tarp capability or identifies a Tarp performance gap, open or reuse an Issue in [Tarp](https://github.com/anaregdesign/tarp/issues) and link it from the originating Flashlight Issue. Describe the required behavior or performance target and include the affected Tarp version and reproduction details where available.
- See the [storage engine boundary](docs/database-design.md#storage-engine-boundary) for ownership and performance triage.

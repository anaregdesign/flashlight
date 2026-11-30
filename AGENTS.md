# Flashlight repository instructions

## Compatibility before v1

- Flashlight provides no backward compatibility guarantees for any `v0.*.*` release. Public APIs, RPC contracts, and on-disk formats may change between any two v0 releases.
- Remove code that exists solely for backward compatibility when you find it. Avoid adding compatibility aliases, adapters, and fallback paths.
- Choose the simplest correct interface and data model for current requirements. Make breaking changes when they improve the design.
- Reject unsupported on-disk formats before modifying data.

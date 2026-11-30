# Flashlight Single-Node Plan

The [database specification](database-design.md) defines the contract. Track the work and its acceptance criteria in GitHub Issues.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Verify the current API, SDK, and storage design against the acceptance criteria for that release.

| Order | Issue | Verification |
| --- | --- | --- |
| 1 | [Document API and SDK](https://github.com/anaregdesign/flashlight/issues/8) | Verify typed reads, JSON `Put` and `Patch` in the SDK, and atomic `Apply` over Connect. |
| 2 | [Uncertain commits and restart](https://github.com/anaregdesign/flashlight/issues/9) | Verify that an unhealthy handle is fenced and acknowledged batches survive process termination. |
| 3 | [Backup, verification, and restore](https://github.com/anaregdesign/flashlight/issues/10) | Restore a verified backup into a new directory and verify the recovered state. |
| 4 | [Automatic compaction](https://github.com/anaregdesign/flashlight/issues/11) | Verify automatic reclamation under churn and data survival through full compaction. |
| 5 | [Constructor injection](https://github.com/anaregdesign/flashlight/issues/15) | Exercise the assembled service over Connect and verify it releases storage on startup errors and shutdown. |
| 6 | [Online maintenance and recovery commands](https://github.com/anaregdesign/flashlight/issues/38) | Verify Admin jobs against a serving database and exercise the dedicated tools from the released image. |

# Flashlight Single-Node Plan

The [database specification](database-design.md) defines the contract. Track the work and its acceptance criteria in GitHub Issues.

| Order | Issue | Verification |
| --- | --- | --- |
| 1 | [Document API and SDK](https://github.com/anaregdesign/flashlight/issues/8) | Verify `Get`, `List`, `Put`, `Delete`, and `Apply` through the SDK and Connect. |
| 2 | [Uncertain commits and restart](https://github.com/anaregdesign/flashlight/issues/9) | Verify that an unhealthy handle is fenced and acknowledged batches survive process termination. |
| 3 | [Offline backup, verification, and restore](https://github.com/anaregdesign/flashlight/issues/10) | Restore a verified backup into a new directory and verify the recovered state. |
| 4 | [Automatic and offline compaction](https://github.com/anaregdesign/flashlight/issues/11) | Verify automatic reclamation under churn and the offline maintenance path. |
| 5 | [Constructor injection](https://github.com/anaregdesign/flashlight/issues/15) | Exercise the assembled service over Connect and verify it releases storage on startup errors and shutdown. |

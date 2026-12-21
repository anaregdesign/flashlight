# Administration

Flashlight ships six commands in the Server image. [Choose Direct or Gateway](hitch.md) for every command except the HTTPS probe. All read their settings from the [environment](configuration.md); there is no Flashlight Admin RPC.

| Command | Responsibility |
| --- | --- |
| `flashlight` | Open every registered, initialized Hitch Keyspace and serve the Document API. |
| `flashlight-init` | Validate the index and change feed definitions and install a manifest in a new, empty Keyspace. |
| `flashlight-probe` | Check the Server's authenticated HTTPS readiness. |
| `flashlight-project` | Consume a fixed partition or the current managed assignment and reconcile asynchronous covering rows and counts. |
| `flashlight-manage` | [Provision external Groups and reconcile projection assignments](managed.md) using a separate operator credential. |
| `flashlight-rebuild` | Sweep current primaries and deletion markers for all asynchronous indexes. |

## Initialize and change indexes

Set `FLASHLIGHT_NAMESPACE` to one namespace name for each initializer, manager and rebuild command. Register its name in the Server’s and projection worker’s `FLASHLIGHT_NAMESPACES` array after initialization. Reserve a Keyspace in your deployment configuration and exclude all non-Flashlight writers. Run the initializer with the same Hitch connection settings as the Server and the desired `FLASHLIGHT_INDEXES` and optional `FLASHLIGHT_CHANGES`. Provision the [Hitch Topic and Groups](changes.md#provision-the-feed) before bootstrap. It refuses any live record, including a manifest, and guards the manifest creation against a second initializer. If the operation outcome is uncertain, check whether the intended Keyspace opens and has the expected catalog before attempting another initialization. Do not clear the namespace to make an initialization succeed.

The [index catalog](query.md#declare-indexes-at-initialization) and feed are fixed at initialization.

## Maintain and recover storage

Manage capacity, replication, reclamation, and online backup and restore through Hitch. Use separate privileged Hitch operator credentials. Keep administrative keys out of data processes. Flashlight supplies the application-level checks after recovery. See [Hitch maintenance](operations.md#online-backup) and [restore and cutover](operations.md#restore-drill-and-cutover).

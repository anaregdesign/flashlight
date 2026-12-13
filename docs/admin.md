# Administration

Flashlight ships three commands in the Server image. All read their settings from the [environment](configuration.md); there is no Flashlight Admin RPC.

| Command | Responsibility |
| --- | --- |
| `flashlight` | Open an initialized Hitch Keyspace and serve the Document API. |
| `flashlight-init` | Validate the index definitions and install a manifest in a new, empty Keyspace. |
| `flashlight-probe` | Check the Server's authenticated HTTPS readiness. |

## Initialize and change indexes

Reserve a Keyspace in your deployment configuration and exclude all non-Flashlight writers. Run the initializer with the same Hitch connection settings as the Server and the desired `FLASHLIGHT_INDEXES`. It refuses any live record, including a manifest, and guards the manifest creation against a second initializer. If the operation outcome is uncertain, check whether the intended Keyspace opens and has the expected catalog before attempting another initialization. Do not clear the namespace to make an initialization succeed.

The [index catalog](query.md#declare-indexes-at-initialization) is fixed at initialization. To add, change, or remove an index, initialize a separate Keyspace, transfer documents with typed writes, verify the new Query results, and cut over. There is no live index inspection, rebuild, or drop endpoint. Keep the deployed catalog with the configuration used to initialize it.

## Replace an older format

Stop source writes and keep the matching source binary, data and verified backup. Initialize an empty target Keyspace with the required indexes. Read live documents with the old release and copy their typed fields through Put using the new release. Compare counts, keys, typed values and representative Query results before switching clients. The target builds new covering rows and timestamps. Discard cached timestamps, transactions and pagination tokens. Keep the source isolated. After accepting target writes, reconcile them before any rollback. Never edit an old manifest in place or point mixed releases at the same Keyspace.

## Maintain and recover storage

Manage capacity, replication, reclamation, and online backup and restore through Hitch. Use separate privileged Hitch operator credentials, not the Flashlight coordinator identity. Flashlight supplies the application-level checks after recovery. See [Hitch maintenance](operations.md#online-backup) and [restore and cutover](operations.md#restore-drill-and-cutover).

An embedded Tarp release's Admin RPCs, commands, data directories, and archives belong to that release. Retain the old binaries and verified backups for any source you still need; never mount or modify them as part of Hitch initialization.

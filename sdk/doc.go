// Package sdk provides a Go client for the Flashlight document database.
//
// Select a database with [Client.Database] before issuing operations.
// [Database.Put], [Database.Patch], [PutOperation], and [PatchOperation] accept a
// single JSON object as a string. Malformed JSON, duplicate keys, and trailing
// values return INVALID_ARGUMENT before an RPC is sent. Integer literals use
// int64 when possible, then uint64. Other number literals use exact decimals.
// JSON strings remain strings.
//
// [DocumentMask] uses Firestore-style field paths such as "profile.name" and
// "metadata.`risk.score`" for reads and patches.
//
// Reads return [Document] values with typed Protobuf fields. Use
// [TypedPutOperation] or [TypedPatchOperation] in [Database.Apply] when fields
// need an explicit type such as a calendar date or timestamp.
//
// Flashlight maintains no backward compatibility in any v0.*.* release,
// including patch releases. Use matching SDK, Protobuf, and Server versions.
package sdk

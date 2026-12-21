// Package sdk provides a Go client for the Flashlight document namespace.
//
// Select a namespace with [Client.Namespace] before issuing operations.
// [Namespace.Put], [Namespace.Patch], [PutOperation], and [PatchOperation] accept a
// single JSON object as a string. Malformed JSON, duplicate keys, and trailing
// values return INVALID_ARGUMENT before an RPC is sent. Integer literals use
// int64 when possible, then uint64. Other number literals use exact decimals.
// JSON strings remain strings.
//
// [DocumentMask] uses Firestore-style field paths such as "profile.name" and
// "metadata.`risk.score`" for reads and patches.
//
// Reads return [Document] values with typed Protobuf fields. Pass a [MapValue]
// to [TypedPutOperation] or [TypedPatchOperation] for fields with an explicit
// type such as [Date] or [Timestamp]. Build index predicates with [Scalar]
// and [Range]. These types and the Value_* and Scalar_* oneof variants are
// aliases of the generated Go types. Applications can import just this package
// or use existing generated values directly, without conversion or copying.
//
// Flashlight maintains no backward compatibility in any v0.*.* release,
// including patch releases. Use the Server and SDK pair listed in the release
// notes. The SDK selects its Protobuf module version.
package sdk

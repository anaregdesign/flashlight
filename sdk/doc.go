// Package sdk provides a Go client for the Flashlight document database.
// Put, Patch, and their batch operations accept JSON objects as strings.
// Reads return typed Protobuf values. Use TypedPutOperation or
// TypedPatchOperation to write explicit calendar dates and timestamps.
//
// Flashlight maintains no backward compatibility in any v0.*.* release,
// including patch releases. Use matching SDK, Protobuf, and Server versions.
package sdk

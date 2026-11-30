package config

import "errors"

// Operation is the process's startup action.
type Operation string

const (
	OperationServe        Operation = "serve"
	OperationInit         Operation = "init"
	OperationBackup       Operation = "backup"
	OperationVerifyBackup Operation = "verify-backup"
	OperationRestore      Operation = "restore"
	OperationCompact      Operation = "compact"
	OperationIndexCreate  Operation = "index-create"
	OperationIndexList    Operation = "index-list"
	OperationIndexRebuild Operation = "index-rebuild"
	OperationIndexDrop    Operation = "index-drop"
)

func parseOperation(raw string) (Operation, error) {
	operation := Operation(raw)
	switch operation {
	case OperationServe, OperationInit, OperationBackup, OperationVerifyBackup, OperationRestore, OperationCompact,
		OperationIndexCreate, OperationIndexList, OperationIndexRebuild, OperationIndexDrop:
		return operation, nil
	default:
		return "", errors.New("must be serve, init, backup, verify-backup, restore, compact, index-create, index-list, index-rebuild, or index-drop")
	}
}

func LoadOperation(lookup Lookup) (Operation, error) {
	env := environment{lookup: lookup}
	value := read(&env, startupOperation)
	return value, env.err
}

package config

import (
	"errors"
	"fmt"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

// An operator and a data client must never share a set of credentials.
func (env *environment) checkCredentials(cert variable[string]) {
	if cert.name == operatorCert.name {
		env.reject(hitchCert.name, "a management process")
		env.reject(hitchKey.name, "a management process")
	} else {
		env.reject(operatorCert.name, "a data client")
		env.reject(operatorKey.name, "a data client")
	}
}

func (env *environment) reject(name, scope string) {
	if _, set := env.lookup(name); set && env.err == nil {
		env.err = fmt.Errorf("%s must be unset in %s", name, scope)
	}
}

func (c Repair) validate() error {
	if c.CheckpointFile == "" && (c.RunID != "" || c.Resume) || c.CheckpointFile != "" && !document.ValidMessagingName(c.RunID) {
		return errors.New("checkpointing and resume require both FLASHLIGHT_REBUILD_CHECKPOINT_FILE and a valid FLASHLIGHT_REBUILD_RUN_ID")
	}
	return nil
}

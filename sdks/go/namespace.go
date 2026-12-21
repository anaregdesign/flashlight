package sdk

import (
	"errors"
	"regexp"
)

const keyspacePrefix = "flashlight."

var namespaceSyntax = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// NamespaceKeyspace resolves the product's sole storage declaration.
// A logical name is always explicit, even with a single registration.
func NamespaceKeyspace(name string) (string, error) {
	if len(keyspacePrefix)+len(name) > 64 || !namespaceSyntax.MatchString(name) {
		return "", errors.New("invalid Flashlight Namespace")
	}
	return keyspacePrefix + name, nil
}

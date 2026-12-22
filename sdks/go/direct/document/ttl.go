package document

import "fmt"

// ValidateTTL checks the immutable collection policy before provisioning and
// whenever the manifest is opened.
func ValidateTTL(collections []string) error {
	seen := make(map[string]bool, len(collections))
	for _, name := range collections {
		if !validName(name, MaxCollectionBytes) || seen[name] {
			return fmt.Errorf("expected distinct valid Document TTL collections: %w", ErrInvalidArgument)
		}
		seen[name] = true
	}
	return nil
}

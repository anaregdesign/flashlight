//go:build !linux && !darwin

package tarpstore

import "github.com/anaregdesign/tarp"

type filesystemID struct{}

func readFilesystemSpace(string) (filesystemSpace, error) {
	return filesystemSpace{}, tarp.ErrUnsupportedPlatform
}

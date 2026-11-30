package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveAdminDirectory(adminDir, dataDir string) (string, error) {
	adminPath, adminInfo, err := inspectDirectory(adminDir)
	if err != nil {
		return "", fmt.Errorf("resolve FLASHLIGHT_ADMIN_DIR: %w", err)
	}
	dataPath, dataInfo, err := inspectDirectory(dataDir)
	if err != nil {
		return "", fmt.Errorf("resolve FLASHLIGHT_DATA_DIR: %w", err)
	}
	if os.SameFile(adminInfo, dataInfo) || directoryContains(adminPath, dataPath) || directoryContains(dataPath, adminPath) {
		return "", errors.New("FLASHLIGHT_ADMIN_DIR must be separate from the database directory")
	}
	return adminPath, nil
}

func inspectDirectory(path string) (string, os.FileInfo, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", nil, err
	}
	file, err := os.Stat(canonical)
	if err != nil {
		return "", nil, err
	}
	if !file.IsDir() {
		return "", nil, errors.New("path must be an existing directory")
	}
	return canonical, file, nil
}

func directoryContains(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

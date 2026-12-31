package kind

import (
	"fmt"
	"os"
	"path/filepath"
)

// ResolveCommand resolves a regular runner file inside the plugin directory.
func ResolveCommand(sourcePath, command string) (string, error) {
	if command == "" {
		return "", fmt.Errorf("plugin has empty backend command")
	}
	if sourcePath == "" {
		return "", fmt.Errorf("plugin source directory is required")
	}
	root, err := filepath.Abs(sourcePath)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(command) {
		if !filepath.IsLocal(command) {
			return "", fmt.Errorf("plugin command must be inside its directory")
		}
		command = filepath.Join(root, command)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	command, err = filepath.EvalSymlinks(command)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, command)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return "", fmt.Errorf("plugin command must be inside its directory")
	}
	info, err := os.Stat(command)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("plugin command must be a regular file")
	}
	return command, nil
}

package plugin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Installer handles downloading and installing plugins.
type Installer struct {
	// Plugin install directory
	TargetDir string
}

// NewInstaller creates a plugin installer.
func NewInstaller(targetDir string) *Installer {
	return &Installer{TargetDir: targetDir}
}

// Install installs a plugin from a source string.
// Supported sources:
//   - Local path: ./my-plugin or /path/to/plugin
//   - Git repo: github.com/user/repo or https://github.com/user/repo.git
//   - Binary URL: https://example.com/plugin-binary
func (inst *Installer) Install(source string) error {
	if err := os.MkdirAll(inst.TargetDir, 0755); err != nil {
		return fmt.Errorf("create plugin dir: %w", err)
	}

	// Determine source type
	switch {
	case strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://"):
		return inst.installFromURL(source)
	case strings.Contains(source, "/") && strings.Contains(source, "."):
		// Might be a git repo
		return inst.installFromGit(source)
	default:
		// Local path
		return inst.installFromLocal(source)
	}
}

func (inst *Installer) installFromLocal(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("local plugin: %w", err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("local plugin: not a regular file: %s", path)
	}

	// Check executable bit
	if info.Mode()&0111 == 0 {
		return fmt.Errorf("local plugin: not executable: %s", path)
	}

	// Copy to plugins directory
	name := filepath.Base(path)
	target := filepath.Join(inst.TargetDir, name)

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read plugin: %w", err)
	}

	if err := os.WriteFile(target, data, info.Mode()); err != nil {
		return fmt.Errorf("write plugin: %w", err)
	}

	fmt.Printf("Installed plugin %s from %s\n", name, path)
	return nil
}

func (inst *Installer) installFromGit(source string) error {
	// Parse source to get repo URL and optional subpath
	repoURL := source
	if !strings.HasPrefix(repoURL, "https://") && !strings.HasPrefix(repoURL, "git@") {
		repoURL = "https://" + repoURL
	}

	// Clone into temp directory
	tmpDir, err := os.MkdirTemp("", "cog-plugin-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	cmd := exec.Command("git", "clone", "--depth", "1", repoURL, tmpDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git clone %s: %w\n%s", repoURL, err, string(output))
	}

	// Try to build if it's a Go plugin
	goModPath := filepath.Join(tmpDir, "go.mod")
	if _, err := os.Stat(goModPath); err == nil {
		buildCmd := exec.Command("go", "build", "-o", filepath.Join(inst.TargetDir, filepath.Base(source)))
		buildCmd.Dir = tmpDir
		if output, err := buildCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go build: %w\n%s", err, string(output))
		}
	} else {
		// Look for pre-built binary
		entries, _ := os.ReadDir(tmpDir)
		for _, e := range entries {
			if !e.IsDir() && e.Name() != "go.mod" && e.Name() != "go.sum" {
				data, _ := os.ReadFile(filepath.Join(tmpDir, e.Name()))
				target := filepath.Join(inst.TargetDir, e.Name())
				os.WriteFile(target, data, 0755)
				fmt.Printf("Installed plugin %s\n", e.Name())
				return nil
			}
		}
	}

	return nil
}

func (inst *Installer) installFromURL(url string) error {
	// Download binary from URL
	cmd := exec.Command("curl", "-fsSL", "-o", filepath.Join(inst.TargetDir, filepath.Base(url)), url)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("download %s: %w\n%s", url, err, string(output))
	}
	return nil
}

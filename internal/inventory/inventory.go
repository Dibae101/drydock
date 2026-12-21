// Package inventory discovers project marker filenames without opening their contents.
package inventory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxDepth = 4
const maxEntries = 1500

type Marker struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}
type Report struct {
	Mode      string   `json:"mode"`
	Markers   []Marker `json:"markers"`
	Ignored   int      `json:"ignored"`
	Visited   int      `json:"visited"`
	Truncated bool     `json:"truncated"`
}

var stop = errors.New("inventory entry limit reached")

func Inspect(root string) (Report, error) {
	r := Report{Mode: "read-only-filename-inventory", Markers: make([]Marker, 0)}
	if root == "" {
		return r, errors.New("a project directory is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return r, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return r, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return r, errors.New("project root must be a real directory")
	}
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if r.Visited >= maxEntries {
			r.Truncated = true
			return stop
		}
		r.Visited++
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := strings.ToLower(e.Name())
		// Names of excluded entries are never included in the report.
		if e.Type()&os.ModeSymlink != 0 || sensitive(name) {
			r.Ignored++
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			if len(strings.Split(rel, string(filepath.Separator))) >= maxDepth {
				r.Truncated = true
				r.Ignored++
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			r.Ignored++
			return nil
		}
		if kind := marker(name); kind != "" {
			r.Markers = append(r.Markers, Marker{filepath.ToSlash(rel), kind})
		}
		return nil
	})
	if err != nil && !errors.Is(err, stop) {
		return r, fmt.Errorf("inspect project: %w", err)
	}
	sort.Slice(r.Markers, func(i, j int) bool { return r.Markers[i].Path < r.Markers[j].Path })
	return r, nil
}
func sensitive(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", ".ssh", ".aws", ".drydock", "node_modules", "vendor", ".venv", "venv", "secrets", "credentials", "build", "dist", "target":
		return true
	}
	return strings.HasPrefix(name, ".env") || strings.HasSuffix(name, ".pem") ||
		strings.HasSuffix(name, ".key") || strings.HasSuffix(name, ".p12") || strings.HasSuffix(name, ".pfx")
}
func marker(name string) string {
	switch name {
	case "dockerfile", "containerfile":
		return "container-build"
	case "compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml":
		return "compose"
	case "go.mod", "go.work":
		return "go"
	case "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock":
		return "javascript"
	case "pyproject.toml", "requirements.txt", "pipfile":
		return "python"
	case "cargo.toml":
		return "rust"
	case "pom.xml", "build.gradle", "build.gradle.kts":
		return "jvm"
	case "jenkinsfile":
		return "jenkins"
	case "makefile":
		return "make"
	}
	if strings.HasPrefix(name, "dockerfile.") {
		return "container-build"
	}
	return ""
}

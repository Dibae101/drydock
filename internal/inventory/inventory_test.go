package inventory

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInspectDoesNotFollowLinksOrRevealSensitiveNames(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("contents should never be inventoried"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "Dockerfile"))
	write(filepath.Join(root, "api", "pyproject.toml"))
	write(filepath.Join(root, "compose.yaml"))
	write(filepath.Join(root, ".env.private"))
	write(filepath.Join(root, "node_modules", "compose.yaml"))
	write(filepath.Join(outside, "Jenkinsfile"))
	if err := os.Symlink(outside, filepath.Join(root, "external")); err != nil {
		t.Fatal(err)
	}
	r, err := Inspect(root)
	want := []Marker{{"Dockerfile", "container-build"}, {"api/pyproject.toml", "python"}, {"compose.yaml", "compose"}}
	if err != nil || !reflect.DeepEqual(r.Markers, want) || r.Ignored != 3 {
		t.Fatal("unexpected inventory", r, err)
	}
	if _, err = Inspect(filepath.Join(root, "external")); err == nil {
		t.Fatal("accepted linked root")
	}
}
func TestDepthLimitIsVisible(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b", "c", "d")
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "go.mod"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Inspect(root)
	if err != nil || !r.Truncated || len(r.Markers) != 0 {
		t.Fatal(r, err)
	}
}

package sourcebuild

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

type entry struct {
	name, body string
	mode       os.FileMode
}

func sourceZIP(t *testing.T, v []entry) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range v {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestAssembleStaticDeterministicAndDoesNotCopyDocs(t *testing.T) {
	rev := strings.Repeat("a", 40)
	a := []entry{{"f/index.html", "<h1>Hello</h1>", 0644}, {"f/assets/main.css", "p{color:black}", 0644}, {"f/README.md", "operator documentation", 0644}}
	x, err := AssembleStaticArchive(sourceZIP(t, a), rev)
	if err != nil {
		t.Fatal(err)
	}
	a[0], a[2] = a[2], a[0]
	y, err := AssembleStaticArchive(sourceZIP(t, a), rev)
	if err != nil || x.Digest != y.Digest || !bytes.Equal(x.Tar, y.Tar) || len(x.Files) != 2 {
		t.Fatalf("archive mismatch: %v", err)
	}
	r := tar.NewReader(bytes.NewReader(x.Tar))
	for _, want := range []string{"site/assets/main.css", "site/index.html"} {
		h, err := r.Next()
		if err != nil || h.Name != want || h.Mode != 0444 {
			t.Fatalf("asset: %v %v", h, err)
		}
	}
}
func TestAssembleStaticRejectsUnsupportedAndConflictingInputs(t *testing.T) {
	base := entry{"f/index.html", "<p>ready</p>", 0644}
	for _, e := range []entry{
		{"f/../../escape.html", "bad", 0644}, {"f/start.py", "print(1)", 0644}, {"f/.env", "hidden", 0644},
		{"f/asset.css", "/outside", os.ModeSymlink | 0777}, {"f/INDEX.HTML", "collision", 0644}, {"f/index.html/a.css", "conflict", 0644},
		{"else/style.css", "bad root", 0644}, {"f/large.js", strings.Repeat("x", maxFile+1), 0644},
	} {
		if _, err := AssembleStaticArchive(sourceZIP(t, []entry{base, e}), strings.Repeat("a", 40)); err == nil {
			t.Fatalf("unexpected acceptance of %s", e.name)
		}
	}
}

func TestAssembleStaticRejectsCaseAliasedDirectories(t *testing.T) {
	for _, second := range []entry{
		{"f/assets/logo.svg", "<svg/>", 0644},
		{"f/assets/", "", os.ModeDir | 0755},
	} {
		entries := []entry{
			{"f/index.html", "<p>ready</p>", 0644},
			{"f/Assets/main.css", "p{color:black}", 0644},
			second,
		}
		for range 2 {
			if _, err := AssembleStaticArchive(sourceZIP(t, entries), strings.Repeat("a", 40)); err == nil || !strings.Contains(err.Error(), "differ only by case") {
				t.Fatalf("expected directory spelling conflict for %s: %v", second.name, err)
			}
			entries[1], entries[2] = entries[2], entries[1]
		}
	}
}

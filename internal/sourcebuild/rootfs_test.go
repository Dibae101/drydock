package sourcebuild

import (
	"archive/tar"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestStaticRootFSUsesOnlyPinnedRuntimeAndReviewedAssets(t *testing.T) {
	// Minimal synthetic ELF header, never executed. The real runtime is
	// cross-built and tested separately from this filesystem-assembly test.
	runtime := make([]byte, 64)
	copy(runtime, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(runtime[16:], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(runtime[18:], uint16(elf.EM_X86_64))
	binary.LittleEndian.PutUint32(runtime[20:], 1)
	binary.LittleEndian.PutUint16(runtime[52:], 64)
	z := sourceZIP(t, []entry{
		{"f/index.html", "<p>ready</p>", 0644},
		{"f/README.md", "not served", 0644},
	})
	rev := strings.Repeat("b", 40)
	if _, err := AssembleStaticRootFS(z, rev, runtime, strings.Repeat("f", 64)); err == nil {
		t.Fatal("wrong runtime digest accepted")
	}
	one, err := AssembleStaticRootFS(z, rev, runtime, hash(runtime))
	if err != nil {
		t.Fatal(err)
	}
	two, err := AssembleStaticRootFS(z, rev, runtime, hash(runtime))
	if err != nil || !bytes.Equal(one.Tar, two.Tar) || one.RootFSDigest != hash(two.Tar) {
		t.Fatalf("non-reproducible root filesystem: %v", err)
	}
	r := tar.NewReader(bytes.NewReader(one.Tar))
	for _, want := range []struct {
		name string
		mode int64
	}{{"drydock-static-serve", 0555}, {"site/index.html", 0444}} {
		h, err := r.Next()
		if err != nil || h.Name != want.name || h.Mode != want.mode {
			t.Fatalf("unexpected entry: %v %v", h, err)
		}
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatalf("unexpected extra entry: %v", err)
	}
}

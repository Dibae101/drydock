// Package sourcebuild produces deterministic input for supported build adapters.
// Static assembly inspects and copies web assets; it does not execute source,
// fetch dependencies, create an image, or deploy anything.
package sourcebuild

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
)

const maxArchive = 16 << 20
const maxFile = 4 << 20
const maxFiles = 256

var cleanPath = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*){0,11}$`)
var gitRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)
var assetTypes = map[string]bool{".html": true, ".css": true, ".js": true, ".mjs": true, ".map": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true, ".woff": true, ".woff2": true, ".ttf": true, ".svg": true}

type Artifact struct {
	Revision, Digest, IndexDigest string
	Files                         []string
	Tar                           []byte
}
type staticFile struct {
	name string
	data []byte
}

func AssembleStaticArchive(data []byte, revision string) (Artifact, error) {
	if len(data) == 0 || len(data) > maxArchive || !gitRevision.MatchString(revision) {
		return Artifact{}, errors.New("a bounded archive and exact reviewed commit are required")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Artifact{}, err
	}
	if len(archive.File) > maxFiles {
		return Artifact{}, errors.New("source archive has too many entries")
	}
	var files []staticFile
	var root, indexDigest string
	total := 0
	seen := map[string]bool{}
	tree := map[string]bool{}
	spellings := map[string]string{}
	for _, entry := range archive.File {
		full := strings.TrimSuffix(entry.Name, "/")
		top, name, exists := strings.Cut(full, "/")
		if top == "" || !cleanPath.MatchString(top) || root != "" && top != root {
			return Artifact{}, errors.New("archive does not have a single source root")
		}
		root = top
		if !exists && entry.FileInfo().IsDir() {
			continue
		}
		if !exists || !cleanPath.MatchString(name) || path.Clean(name) != name || len(name) > 160 {
			return Artifact{}, errors.New("invalid static asset path")
		}
		if !entry.FileInfo().IsDir() && !entry.Mode().IsRegular() {
			return Artifact{}, errors.New("only regular static assets are allowed")
		}
		lower := strings.ToLower(name)
		// A directory may be implicit in a ZIP. Check the spelling of every
		// component so the bundle has the same meaning on macOS and Linux.
		for component := name; component != "."; component = path.Dir(component) {
			folded := strings.ToLower(component)
			if prior, ok := spellings[folded]; ok && prior != component {
				return Artifact{}, errors.New("static asset paths differ only by case")
			}
			spellings[folded] = component
		}
		if _, ok := seen[lower]; ok {
			return Artifact{}, errors.New("duplicate static asset path")
		}
		seen[lower] = true
		if prior, ok := tree[lower]; ok && (!prior || !entry.FileInfo().IsDir()) {
			return Artifact{}, errors.New("static asset path conflicts with a directory")
		}
		tree[lower] = entry.FileInfo().IsDir()
		for dir := path.Dir(lower); dir != "."; dir = path.Dir(dir) {
			if isDir, ok := tree[dir]; ok && !isDir {
				return Artifact{}, errors.New("static asset path conflicts with a file")
			}
			tree[dir] = true
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		// Documentation isn't served by the static adapter.
		switch lower {
		case "readme.md", "readme", "license", "license.md", "license.txt":
			continue
		}
		if !assetTypes[path.Ext(lower)] {
			return Artifact{}, fmt.Errorf("unsupported static source file: %s", name)
		}
		if entry.UncompressedSize64 > maxFile || entry.UncompressedSize64 > uint64(maxArchive-total) {
			return Artifact{}, errors.New("static source exceeds extraction bounds")
		}
		f, err := entry.Open()
		if err != nil {
			return Artifact{}, err
		}
		content, err := io.ReadAll(io.LimitReader(f, maxFile+1))
		_ = f.Close()
		if err != nil || len(content) > maxFile || len(content) > maxArchive-total {
			return Artifact{}, errors.New("static asset exceeds extraction bounds")
		}
		total += len(content)
		if name == "index.html" && len(bytes.TrimSpace(content)) != 0 {
			indexDigest = hash(content)
		}
		files = append(files, staticFile{name, content})
	}
	if indexDigest == "" {
		return Artifact{}, errors.New("static source needs a nonempty root index.html")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	var out bytes.Buffer
	tw := tar.NewWriter(&out)
	names := make([]string, 0, len(files))
	for _, file := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "site/" + file.name, Mode: 0444, Size: int64(len(file.data))}); err != nil {
			return Artifact{}, err
		}
		if _, err := tw.Write(file.data); err != nil {
			return Artifact{}, err
		}
		names = append(names, file.name)
	}
	if err := tw.Close(); err != nil {
		return Artifact{}, err
	}
	return Artifact{revision, hash(out.Bytes()), indexDigest, names, out.Bytes()}, nil
}
func hash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxProjectZIP = 16 << 20
const maxProjectMembers = 1500
const maxPreviewText = 128 << 10
const maxProjectText = 2 << 20

type archiveEntry struct {
	Path      string
	Directory bool
	Text      *string `json:",omitempty"`
}
type archivePreview struct {
	repoReport
	Entries []archiveEntry
}

func registerArchivePreview(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/archive-preview", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) || r.Header.Get("Content-Type") != "application/zip" {
			http.Error(w, "Local workspace request required", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxProjectZIP))
		if err != nil {
			http.Error(w, "ZIP must be 16 MiB or smaller.", http.StatusRequestEntityTooLarge)
			return
		}
		result, err := inspectProjectArchive(body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		conversationJSON(w, result)
	})
}

func inspectProjectArchive(body []byte) (archivePreview, error) {
	fail := func(msg string) (archivePreview, error) { return archivePreview{}, fmt.Errorf("%s", msg) }
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return fail("Choose a valid ZIP archive.")
	}
	if len(z.File) > maxProjectMembers {
		return fail("ZIP contains too many entries (limit: 1,500).")
	}
	out := archivePreview{repoReport: repoReport{Repo: fmt.Sprintf("zip:%x", sha256.Sum256(body))}, Entries: []archiveEntry{}}
	seen := map[string]bool{}
	folderPaths := map[string]bool{}
	manifests := []repoEntry{}
	files, budget := 0, maxProjectText
	for _, f := range z.File {
		n := strings.TrimSuffix(f.Name, "/")
		if n == "." && f.FileInfo().IsDir() {
			continue
		}
		if n == "" || len(n) > 512 || !utf8.ValidString(n) || path.IsAbs(n) || path.Clean(n) != n || n == ".." || strings.HasPrefix(n, "../") || strings.ContainsAny(n, "\\:") || strings.Count(n, "/") > 24 || strings.IndexFunc(n, unicode.IsControl) >= 0 {
			return fail("ZIP contains an unsafe file path.")
		}
		dir := f.FileInfo().IsDir()
		if !dir && !f.Mode().IsRegular() {
			return fail("ZIP contains a link or special file. Repack using regular files only.")
		}
		key := strings.ToLower(n)
		if _, duplicate := seen[key]; duplicate {
			return fail("ZIP contains duplicate paths.")
		}
		seen[key] = dir
		for parent := path.Dir(key); parent != "."; parent = path.Dir(parent) {
			folderPaths[parent] = true
		}
		hidden := false
		for _, part := range strings.Split(strings.ToLower(n), "/") {
			if part == ".git" || part == "__macosx" || part == ".ds_store" {
				hidden = true
				break
			}
		}
		if hidden {
			continue
		}
		entry := archiveEntry{Path: n, Directory: dir}
		if !dir {
			files++
			name := path.Base(n)
			if strings.Contains(n, ".github/workflows/") {
				name = ".github/workflows"
			}
			manifests = append(manifests, repoEntry{Name: name, Type: "file"})
			size := f.UncompressedSize64
			if size <= maxPreviewText && size <= uint64(budget) && f.Flags&1 == 0 {
				reader, openErr := f.Open()
				if openErr == nil {
					data, readErr := io.ReadAll(io.LimitReader(reader, int64(size)+1))
					reader.Close()
					if readErr == nil && uint64(len(data)) == size && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
						str := string(data)
						entry.Text = &str
						budget -= len(data)
					}
				}
			}
		}
		out.Entries = append(out.Entries, entry)
	}
	for n := range folderPaths {
		if dir, exists := seen[n]; exists && !dir {
			return fail("ZIP contains a file and folder with the same path.")
		}
	}
	if files == 0 {
		return fail("ZIP contains no project files.")
	}
	out.Signals, out.NativeTools, out.DockerConfig = repoFacts(manifests, "")
	out.IntegrationTools = repoIntegrations(manifests)
	return out, nil
}

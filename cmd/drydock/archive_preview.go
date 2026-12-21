package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const maxProjectZIP = 16 << 20
const maxProjectMembers = 1500
const maxPreviewText = 128 << 10
const maxProjectText = 2 << 20
const maxExpandedProject = 64 << 20
const maxOpenImports = 12

type archiveEntry struct {
	Path      string
	Directory bool
	Text      *string `json:",omitempty"`
}
type archivePreview struct {
	repoReport
	Entries     []archiveEntry
	ImportID    string `json:",omitempty"`
	LocalFolder string `json:",omitempty"`
}

func registerArchivePreview(mux *http.ServeMux) {
	var mu sync.Mutex
	active := map[string]string{}
	claims := make(chan struct{}, 2)
	mux.HandleFunc("POST /api/archive-preview", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) || r.Header.Get("Content-Type") != "application/zip" {
			http.Error(w, "Local workspace request required", http.StatusForbidden)
			return
		}
		select {
		case claims <- struct{}{}:
			defer func() { <-claims }()
		default:
			http.Error(w, "A ZIP import is busy. Try again.", http.StatusTooManyRequests)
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
		mu.Lock()
		if len(active) >= maxOpenImports {
			mu.Unlock()
			http.Error(w, "Too many local imports are open. Remove an import first.", http.StatusConflict)
			return
		}
		folder, err := os.MkdirTemp("", "drydock-project-")
		if err != nil {
			mu.Unlock()
			http.Error(w, "Drydock could not create a local project folder.", http.StatusInternalServerError)
			return
		}
		id := filepath.Base(folder)
		active[id] = folder
		mu.Unlock()
		if err = unpackProjectArchive(body, result.Entries, folder); err != nil {
			_ = os.RemoveAll(folder)
			mu.Lock()
			delete(active, id)
			mu.Unlock()
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		result.ImportID, result.LocalFolder = id, folder
		conversationJSON(w, result)
	})
	mux.HandleFunc("POST /api/archive-remove", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID string }
		if !decodeLocalJSON(w, r, &req) {
			return
		}
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if folder, ok := active[req.ID]; ok {
			if err := os.RemoveAll(folder); err != nil {
				http.Error(w, "Drydock could not remove the local import.", http.StatusInternalServerError)
				return
			}
			delete(active, req.ID)
		}
		conversationJSON(w, map[string]bool{"Removed": true})
	})
}

// Only paths approved by inspectProjectArchive enter a fresh, private directory.
// Ignore archive permission bits; no imported file is executable.
func unpackProjectArchive(body []byte, entries []archiveEntry, folder string) error {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return fmt.Errorf("Choose a valid ZIP archive.")
	}
	validated := make(map[string]bool, len(entries))
	for _, entry := range entries {
		validated[entry.Path] = true
	}
	remaining := uint64(maxExpandedProject)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !validated[name] {
			continue
		}
		target := filepath.Join(folder, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return fmt.Errorf("Could not create a project subfolder.")
			}
			continue
		}
		if f.UncompressedSize64 > remaining {
			return fmt.Errorf("Expanded project is larger than 64 MiB.")
		}
		if f.Flags&1 != 0 {
			return fmt.Errorf("Encrypted ZIP entries are not supported.")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return fmt.Errorf("Could not create a project subfolder.")
		}
		if err := writeArchiveFile(f, target); err != nil {
			return err
		}
		remaining -= f.UncompressedSize64
	}
	return nil
}

func writeArchiveFile(f *zip.File, target string) error {
	in, err := f.Open()
	if err != nil {
		return fmt.Errorf("A project file could not be read from the ZIP.")
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("A local project file could not be created.")
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || uint64(n) != f.UncompressedSize64 {
		return fmt.Errorf("A project file could not be fully unpacked.")
	}
	return nil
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
	remaining := uint64(maxExpandedProject)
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
			if size > remaining {
				return fail("Expanded project is larger than 64 MiB.")
			}
			remaining -= size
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

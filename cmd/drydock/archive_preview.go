package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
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
const maxOpenImports = 32
const maxSavedArchiveIndex = 16 << 20

var savedArchiveID = regexp.MustCompile("^project-[0-9]{1,16}$")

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
	ArchiveName string `json:",omitempty"`
}

func registerArchivePreview(mux *http.ServeMux) {
	config, err := os.UserConfigDir()
	if err != nil {
		registerArchivePreviewAt(mux, "")
		return
	}
	registerArchivePreviewAt(mux, filepath.Join(config, "Drydock", "project-imports"))
}

func registerArchivePreviewAt(mux *http.ServeMux, root string) {
	var mu sync.Mutex
	claims := make(chan struct{}, 2)
	privateDir := func(p string) bool {
		info, err := os.Lstat(p)
		return err == nil && info.IsDir() && info.Mode().Perm()&0077 == 0
	}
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
		defer mu.Unlock()
		if root == "" || os.MkdirAll(root, 0700) != nil || !privateDir(root) {
			http.Error(w, "Drydock could not open its private project folder.", http.StatusInternalServerError)
			return
		}
		previous, err := os.ReadDir(root)
		if err != nil {
			http.Error(w, "Drydock could not read its project folder.", http.StatusInternalServerError)
			return
		}
		count := 0
		for _, entry := range previous {
			if entry.IsDir() && savedArchiveID.MatchString(entry.Name()) {
				count++
			}
		}
		if count >= maxOpenImports {
			http.Error(w, "The local project import limit has been reached.", http.StatusConflict)
			return
		}
		slot, err := os.MkdirTemp(root, "project-")
		if err != nil {
			http.Error(w, "Drydock could not create a local project folder.", http.StatusInternalServerError)
			return
		}
		saved := false
		defer func() {
			if !saved {
				_ = os.RemoveAll(slot)
			}
		}()
		result.ImportID = filepath.Base(slot)
		result.LocalFolder = filepath.Join(slot, "source")
		name, _ := url.PathUnescape(r.Header.Get("X-Drydock-Archive-Name"))
		name = filepath.Base(strings.TrimSpace(name))
		if len(name) > 256 || name == "." || name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			name = "Imported project.zip"
		}
		result.ArchiveName = name
		if err = os.Mkdir(result.LocalFolder, 0700); err != nil {
			http.Error(w, "Drydock could not create the source folder.", http.StatusInternalServerError)
			return
		}
		if err = unpackProjectArchive(body, result.Entries, result.LocalFolder); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		index, err := json.Marshal(result)
		if err != nil || len(index) > maxSavedArchiveIndex || os.WriteFile(filepath.Join(slot, "preview.json"), index, 0600) != nil {
			http.Error(w, "Drydock could not save the project index.", http.StatusInternalServerError)
			return
		}
		saved = true
		conversationJSON(w, result)
	})
	savedFolder := func(w http.ResponseWriter, r *http.Request) (string, archivePreview, bool) {
		var req struct{ ID string }
		if !decodeLocalJSON(w, r, &req) {
			return "", archivePreview{}, false
		}
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required", http.StatusForbidden)
			return "", archivePreview{}, false
		}
		if !savedArchiveID.MatchString(req.ID) || root == "" {
			http.Error(w, "Invalid saved project.", http.StatusBadRequest)
			return "", archivePreview{}, false
		}
		slot := filepath.Join(root, req.ID)
		if !privateDir(root) || !privateDir(slot) || !privateDir(filepath.Join(slot, "source")) {
			http.Error(w, "The saved ZIP project is no longer available.", http.StatusNotFound)
			return "", archivePreview{}, false
		}
		p := filepath.Join(slot, "preview.json")
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSavedArchiveIndex {
			http.Error(w, "The saved project index is unavailable.", http.StatusNotFound)
			return "", archivePreview{}, false
		}
		data, err := os.ReadFile(p)
		var result archivePreview
		if err != nil || json.Unmarshal(data, &result) != nil || result.ImportID != req.ID || result.LocalFolder != filepath.Join(slot, "source") {
			http.Error(w, "The saved project index is unavailable.", http.StatusNotFound)
			return "", archivePreview{}, false
		}
		return slot, result, true
	}
	mux.HandleFunc("POST /api/archive-load", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if _, result, ok := savedFolder(w, r); ok {
			conversationJSON(w, result)
		}
	})
	mux.HandleFunc("POST /api/archive-remove", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		slot, _, ok := savedFolder(w, r)
		if !ok {
			return
		}
		if err := os.RemoveAll(slot); err != nil {
			http.Error(w, "Drydock could not remove the local import.", http.StatusInternalServerError)
			return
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

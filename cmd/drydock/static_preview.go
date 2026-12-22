package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

const staticPreviewTTL = 20 * time.Minute
const staticPreviewMax = 16 << 20

var staticRef = regexp.MustCompile(`^[0-9a-f]{40}$`)
var staticBranch = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,119}$`)
var staticMIME = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".ico": "image/x-icon",
	".svg": "image/svg+xml", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf",
}

type staticRun struct {
	id     string
	server *http.Server
	timer  *time.Timer
}
type staticPreviewResult struct {
	URL      string
	ID       string
	Files    int
	Revision string
}

func staticArchiveFiles(blob []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
	if err != nil || len(z.File) > 1500 {
		return nil, fmt.Errorf("Invalid or oversized source archive.")
	}
	files := make(map[string][]byte)
	seen := make(map[string]bool)
	wrapper := ""
	var total int64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		parts := strings.Split(name, "/")
		for _, p := range parts {
			if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "\\:\x00") {
				return nil, fmt.Errorf("Unsafe archive path.")
			}
		}
		if wrapper == "" {
			wrapper = parts[0]
		}
		if wrapper != parts[0] {
			return nil, fmt.Errorf("Unexpected source archive layout.")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() || len(parts) < 2 {
			return nil, fmt.Errorf("The source archive contains an unsupported entry.")
		}
		rel := strings.Join(parts[1:], "/")
		key := strings.ToLower(rel)
		if seen[key] {
			return nil, fmt.Errorf("The source archive has duplicate paths.")
		}
		seen[key] = true
		if len(parts) == 2 {
			switch key {
			case "package.json", "composer.json", "manage.py", "pyproject.toml", "requirements.txt", "go.mod", "gemfile", "cargo.toml", "index.php":
				return nil, fmt.Errorf("This project has a build or server runtime. The local runner only supports plain HTML and CSS.")
			}
		}
		hidden := false
		for _, p := range parts[1:] {
			if strings.HasPrefix(p, ".") {
				hidden = true
			}
		}
		if hidden || staticMIME[strings.ToLower(path.Ext(rel))] == "" {
			continue
		}
		if f.UncompressedSize64 > 8<<20 || total+int64(f.UncompressedSize64) > 32<<20 {
			return nil, fmt.Errorf("The expanded static assets exceed the size limit.")
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, (8<<20)+1))
		_ = r.Close()
		if e != nil || uint64(len(b)) != f.UncompressedSize64 {
			return nil, fmt.Errorf("The archive contains an invalid asset.")
		}
		total += int64(len(b))
		files[rel] = b
	}
	if len(files["index.html"]) == 0 {
		return nil, fmt.Errorf("No root index.html was found.")
	}
	return files, nil
}

func staticPage(files map[string][]byte, host, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.Method != "GET" && r.Method != "HEAD") || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if name == "" {
			name = "index.html"
		}
		b, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", staticMIME[strings.ToLower(path.Ext(name))])
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(b))
	})
}

func registerStaticPreview(mux *http.ServeMux, download *http.Client) {
	var mu sync.Mutex
	var current *staticRun
	claim := make(chan struct{}, 1)
	stop := func(id string) {
		mu.Lock()
		defer mu.Unlock()
		if current != nil && current.id == id {
			current.timer.Stop()
			_ = current.server.Close()
			current = nil
		}
	}
	mux.HandleFunc("POST /api/static-preview/start", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct{ URL, Branch, Revision string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		repo, ok := parsePublicRepo(in.URL)
		if !ok || !staticBranch.MatchString(in.Branch) || strings.Contains(in.Branch, "..") ||
			(in.Revision != "" && !staticRef.MatchString(in.Revision)) {
			http.Error(w, "Choose a public GitHub project with a valid branch or revision.", 400)
			return
		}
		select {
		case claim <- struct{}{}:
			defer func() { <-claim }()
		default:
			http.Error(w, "A static preview is already starting.", 429)
			return
		}
		ref := "refs/heads/" + in.Branch
		if in.Revision != "" {
			ref = in.Revision
		}
		// No git, shell, repository submodules, scripts or package installation.
		endpoint := (&url.URL{Scheme: "https", Host: "codeload.github.com", Path: "/" + repo + "/zip/" + ref}).String()
		req, _ := http.NewRequestWithContext(r.Context(), "GET", endpoint, nil)
		resp, err := download.Do(req)
		if err != nil || resp.StatusCode != 200 {
			if resp != nil {
				resp.Body.Close()
			}
			http.Error(w, "GitHub did not return the static source archive. Retry without changing your plan.", 502)
			return
		}
		payload, err := io.ReadAll(io.LimitReader(resp.Body, staticPreviewMax+1))
		resp.Body.Close()
		if err != nil || len(payload) > staticPreviewMax {
			http.Error(w, "The compressed source archive could not be read within 16 MiB.", 422)
			return
		}
		files, err := staticArchiveFiles(payload)
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		var idBytes [16]byte
		if _, err = rand.Read(idBytes[:]); err != nil {
			http.Error(w, "Could not start a preview.", 500)
			return
		}
		id := hex.EncodeToString(idBytes[:])
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			http.Error(w, "Could not open a loopback preview port.", 500)
			return
		}
		host := l.Addr().String()
		prefix := "/drydock-static-preview/" + id + "/"
		srv := &http.Server{Handler: staticPage(files, host, prefix), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
		keep := false
		defer func() {
			if !keep {
				_ = srv.Close()
				_ = l.Close()
			}
		}()
		go func() { _ = srv.Serve(l) }()
		address := "http://" + host + prefix
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		check, _ := http.NewRequestWithContext(ctx, "GET", address, nil)
		got, err := fixedClient(2 * time.Second).Do(check)
		if err != nil {
			http.Error(w, "The loopback HTTP health check failed.", 502)
			return
		}
		checked, err := io.ReadAll(io.LimitReader(got.Body, int64(len(files["index.html"])+1)))
		got.Body.Close()
		if err != nil || got.StatusCode != 200 || !bytes.Equal(checked, files["index.html"]) {
			http.Error(w, "The loopback HTTP check did not return the expected index.html.", 502)
			return
		}
		revision := in.Revision
		if revision == "" {
			if z, e := zip.NewReader(bytes.NewReader(payload), int64(len(payload))); e == nil && staticRef.MatchString(z.Comment) {
				revision = z.Comment
			}
		}
		mu.Lock()
		if current != nil {
			current.timer.Stop()
			_ = current.server.Close()
		}
		current = &staticRun{id: id, server: srv, timer: time.AfterFunc(staticPreviewTTL, func() { stop(id) })}
		mu.Unlock()
		keep = true
		conversationJSON(w, staticPreviewResult{URL: address, ID: id, Files: len(files), Revision: revision})
	})
	mux.HandleFunc("POST /api/static-preview/stop", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct{ ID string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		stop(in.ID)
		conversationJSON(w, struct{ Stopped bool }{true})
	})
}

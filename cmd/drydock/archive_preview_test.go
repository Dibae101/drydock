package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func projectTestZIP(t *testing.T, entries ...[2]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, entry := range entries {
		f, err := w.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestArchivePreviewKeepsProjectTreeAndDetectsManifests(t *testing.T) {
	body := projectTestZIP(t, [2]string{"fixture/app/package.json", "{}"}, [2]string{"fixture/app/src/app.js", "console.log(1)"}, [2]string{"fixture/empty/", ""}, [2]string{"fixture/.git/config", "hidden"}, [2]string{"fixture/large.txt", strings.Repeat("a", maxPreviewText+1)})
	out, err := inspectProjectArchive(body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Repo, "zip:") || len(out.Entries) != 4 || len(out.NativeTools) != 1 || out.NativeTools[0] != "node" {
		t.Fatalf("unexpected project report: %#v", out)
	}
	if out.Entries[1].Text == nil || *out.Entries[1].Text != "console.log(1)" || !out.Entries[2].Directory || out.Entries[3].Text != nil {
		t.Fatal("incorrect archive listing or previews")
	}
}
func TestArchiveRejectsAmbiguousFileTree(t *testing.T) {
	body := projectTestZIP(t, [2]string{"app/source", "text"}, [2]string{"app/source/main.go", "package main"})
	if _, err := inspectProjectArchive(body); err == nil {
		t.Fatal("file/folder collision accepted")
	}
}
func TestArchivePreviewOnlyAcceptsLocalRequests(t *testing.T) {
	mux := http.NewServeMux()
	registerArchivePreviewAt(mux, filepath.Join(t.TempDir(), "imports"))
	body := projectTestZIP(t, [2]string{"Dockerfile", "FROM scratch"})
	for _, tt := range []struct {
		origin string
		want   int
	}{{"http://localhost:8765", 200}, {"https://example.com", 403}} {
		req := httptest.NewRequest("POST", "http://localhost:8765/api/archive-preview", bytes.NewReader(body))
		req.Header.Set("Origin", tt.origin)
		req.Header.Set("Content-Type", "application/zip")
		req.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != tt.want {
			t.Fatalf("got %d want %d: %s", w.Code, tt.want, w.Body.String())
		}
		if w.Code == 200 {
			var out archivePreview
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(out.LocalFolder) })
			data, err := os.ReadFile(filepath.Join(out.LocalFolder, "Dockerfile"))
			if err != nil || string(data) != "FROM scratch" {
				t.Fatal("archive entry was not unpacked")
			}
			file, err := os.Stat(filepath.Join(out.LocalFolder, "Dockerfile"))
			if err != nil || file.Mode().Perm()&0111 != 0 {
				t.Fatal("unpacked file was executable")
			}
			load := localConversationRequest("/api/archive-load", `{"id":"`+out.ImportID+`"}`)
			load.Host = "localhost:8765"
			load.Header.Set("Origin", "http://localhost:8765")
			restored := httptest.NewRecorder()
			mux.ServeHTTP(restored, load)
			if restored.Code != 200 || !strings.Contains(restored.Body.String(), "Dockerfile") {
				t.Fatal("saved project not restorable")
			}
			rm := localConversationRequest("/api/archive-remove", `{"id":"`+out.ImportID+`"}`)
			rm.Host = "localhost:8765"
			rm.Header.Set("Origin", "http://localhost:8765")
			removed := httptest.NewRecorder()
			mux.ServeHTTP(removed, rm)
			if removed.Code != 200 {
				t.Fatal(removed.Body.String())
			}
			if _, err := os.Stat(out.LocalFolder); !os.IsNotExist(err) {
				t.Fatal("unpacked folder was not removed")
			}
		}
	}
}

func TestProjectFileSaveStaysInTheLocalCopy(t *testing.T) {
	mux := http.NewServeMux()
	registerArchivePreviewAt(mux, filepath.Join(t.TempDir(), "imports"))
	upload := httptest.NewRequest(http.MethodPost, "http://localhost:8765/api/archive-preview", bytes.NewReader(projectTestZIP(t, [2]string{"README.md", "original"})))
	upload.Header.Set("Origin", "http://localhost:8765")
	upload.Header.Set("X-Drydock-Conversation", "1")
	upload.Header.Set("Content-Type", "application/zip")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, upload)
	if recorder.Code != 200 {
		t.Fatal(recorder.Body.String())
	}
	var repo archivePreview
	if err := json.Unmarshal(recorder.Body.Bytes(), &repo); err != nil {
		t.Fatal(err)
	}
	request := func(endpoint string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := localConversationRequest(endpoint, string(raw))
		req.Host = "localhost:8765"
		req.Header.Set("Origin", "http://localhost:8765")
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, req)
		return r
	}
	req := map[string]string{"ID": repo.ImportID, "Path": "README.md"}
	read := request("/api/project-file", req)
	var file map[string]string
	if read.Code != 200 || json.Unmarshal(read.Body.Bytes(), &file) != nil || file["Text"] != "original" {
		t.Fatal(read.Body.String())
	}
	req["Version"] = file["Version"]
	req["Text"] = "edited"
	if w := request("/api/project-file/save", req); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(repo.LocalFolder, "README.md"))
	if err != nil || string(data) != "edited" {
		t.Fatalf("local file not saved: %q %v", data, err)
	}
	if w := request("/api/project-file/save", req); w.Code != 409 {
		t.Fatalf("stale overwrite: %d", w.Code)
	}
	req["Path"] = "../outside"
	if w := request("/api/project-file/save", req); w.Code != 422 {
		t.Fatalf("path outside project: %d", w.Code)
	}
}

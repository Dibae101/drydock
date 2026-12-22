package main

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestStaticHandlerServesFilesWithoutDirectoryListing(t *testing.T) {
	h := staticHandler(fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte("<p>ready</p>")},
		"assets/site.css": &fstest.MapFile{Data: []byte("p{color:black}")},
	})
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/", 200, "<p>ready</p>"},
		{"GET", "/assets/site.css", 200, "p{color:black}"},
		{"HEAD", "/", 200, ""},
		{"POST", "/", 405, ""},
		{"GET", "/assets", 404, ""},
		{"GET", "/missing", 404, ""},
	} {
		r := httptest.NewRecorder()
		h(r, httptest.NewRequest(tc.method, tc.path, nil))
		if r.Code != tc.status || tc.status == 200 && r.Body.String() != tc.body {
			t.Errorf("%s %s: status %d, body %q", tc.method, tc.path, r.Code, r.Body.String())
		}
	}
}

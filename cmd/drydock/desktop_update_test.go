package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDesktopWindowRejectsRequestsOutsideItsSession(t *testing.T) {
	previous := desktopSecret
	desktopSecret = strings.Repeat("a", 64)
	defer func() { desktopSecret = previous }()
	handler := webHandler(t.TempDir())
	for _, tt := range []struct {
		host, token string
		want        int
	}{
		{"127.0.0.1:8766", desktopSecret, 200},
		{"127.0.0.1:8766", "", 403},
		{"localhost:8766", desktopSecret, 403},
		{"127.0.0.1:8765", desktopSecret, 403},
		{"elsewhere.example:8766", desktopSecret, 403},
	} {
		q := httptest.NewRequest("GET", "http://"+tt.host+"/", nil)
		q.Header.Set("X-Drydock-Desktop", tt.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, q)
		if w.Code != tt.want {
			t.Fatalf("host %q: got %d, want %d", tt.host, w.Code, tt.want)
		}
	}
}

func TestDesktopUpdateChoosesNewestPublishedDesktopTag(t *testing.T) {
	previous := desktopVersion
	desktopVersion = "0.1.0"
	defer func() { desktopVersion = previous }()
	client := &http.Client{Transport: conversationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.github.com/repos/Dibae101/drydock/releases?per_page=30" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected GitHub request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"tag_name":"v8.0.0"},{"tag_name":"desktop-v9.0.0","draft":true},{"tag_name":"desktop-v0.2.5"},{"tag_name":"desktop-v0.10.0"},{"tag_name":"desktop-v0.1.5","html_url":"https://wrong.example/"}]`))}, nil
	})}
	mux := http.NewServeMux()
	registerDesktopUpdate(mux, client)
	r := httptest.NewRequest("GET", "http://127.0.0.1:8765/api/desktop/update", nil)
	r.Header.Set("X-Drydock-Conversation", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"available":true`) || !strings.Contains(w.Body.String(), `"latest":"desktop-v0.10.0"`) || !strings.Contains(w.Body.String(), "https://github.com/Dibae101/drydock/releases/tag/desktop-v0.10.0") {
		t.Fatalf("unexpected update response: %d %s", w.Code, w.Body.String())
	}
}

func TestWindowsTerminalRejectsUncataloguedCommands(t *testing.T) {
	if _, err := windowsTerminalCommand(context.Background(), "arbitrary command"); err == nil {
		t.Fatal("Windows accepted a command outside the catalog")
	}
	for _, item := range targetCommands {
		if _, ok := windowsTerminalScripts[item.ID]; !ok {
			t.Fatalf("Windows catalog is missing %q", item.ID)
		}
	}
}

func TestWindowsNativeLocalReadinessAndDiskCommand(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("native Windows runner required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var checks targetCheck
	if err := localCheck(ctx, &checks); err != nil || !checks.Reachable || checks.OS != "Windows" || checks.RAMGiB <= 0 {
		t.Fatalf("Windows profile could not be verified: %+v, %v", checks, err)
	}
	result, err := executeBoundTargetCommand(ctx, "local", "df -h .", "", "")
	if err != nil || result.Status != "completed" || !strings.Contains(result.Output, "Free") {
		t.Fatalf("Windows disk check: %s %q %v", result.Status, result.Output, err)
	}
}

func TestDesktopBuildReportsRunningIdentityWithoutGitHub(t *testing.T) {
	for _, tt := range []struct{ name, release, local, build, version, buildResult string }{
		{"local", "dev", "0.1.3", "aa921abc", "0.1.3", "aa921abc"},
		{"release", "0.1.3", "", "aa921abc", "0.1.3", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			registerDesktopBuild(mux, tt.release, tt.local, tt.build)
			r := httptest.NewRequest("GET", "http://127.0.0.1:8765/api/desktop/build", nil)
			r.Header.Set("X-Drydock-Conversation", "1")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != http.StatusOK || !strings.Contains(body, `"version":"`+tt.version+`"`) || !strings.Contains(body, `"build":"`+tt.buildResult+`"`) {
				t.Fatalf("unexpected response: %d %s", w.Code, body)
			}
			r.Header.Set("Origin", "https://example.invalid")
			w = httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("unexpected cross-origin response: %d", w.Code)
			}
		})
	}
}

func TestLocalDesktopUpdateNeverOffersAReleaseAtOrBelowItsRunningVersion(t *testing.T) {
	release, local := desktopVersion, localDesktopVersion
	defer func() { desktopVersion, localDesktopVersion = release, local }()
	for _, tt := range []struct {
		name, current, published string
		want, known              bool
	}{
		{"older", "0.1.3", "0.1.1", false, true},
		{"same", "0.1.3", "0.1.3", false, true},
		{"newer", "0.1.3", "0.1.4", true, true},
		{"unknown local", "", "0.1.4", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			desktopVersion, localDesktopVersion = "dev", tt.current
			client := &http.Client{Transport: conversationTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"tag_name":"desktop-v` + tt.published + `"}]`))}, nil
			})}
			mux := http.NewServeMux()
			registerDesktopUpdate(mux, client)
			r := httptest.NewRequest("GET", "http://127.0.0.1:8765/api/desktop/update", nil)
			r.Header.Set("X-Drydock-Conversation", "1")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			var result struct {
				Current, Latest, URL       string
				Available, ComparisonKnown bool
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || result.Available != tt.want || result.ComparisonKnown != tt.known {
				t.Fatalf("incorrect comparison: %s", w.Body)
			}
			if tt.current != "" && result.Current != tt.current {
				t.Fatalf("wrong running version: %q", result.Current)
			}
			wantURL := desktopReleaseURL
			if tt.want {
				wantURL += "/tag/desktop-v" + tt.published
			}
			if result.URL != wantURL {
				t.Fatalf("wrong link: %q", result.URL)
			}
		})
	}
}

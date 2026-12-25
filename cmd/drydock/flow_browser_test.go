package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestBrowserToolDestination(t *testing.T) {
	_, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "server"}
	in := toolViewRequest{Project: p.ID, Run: p.Run, Tool: "jenkins"}
	if u, e := p.toolDestination(in); e != nil || u.String() != "http://127.0.0.1:8080/" {
		t.Fatal(u, e)
	}
	in.Port = 9898
	if _, e := p.toolDestination(in); e == nil {
		t.Fatal("silent service port override")
	}
	in.Tool = "custom"
	for _, port := range []int{0, 22, 2375, 2376, 8765, 8766, 9222, 65536} {
		in.Port = port
		if _, e := p.toolDestination(in); e == nil {
			t.Errorf("permitted reserved port %d", port)
		}
	}
	in.Tool = "app"
	in.Port = 0
	p.Config.Port = 8100
	if u, e := p.toolDestination(in); e != nil || u.Port() != "8100" {
		t.Fatal(u, e)
	}
	p.Config.Warehouse = true
	in.Tool = "jenkins"
	if _, e := p.toolDestination(in); e == nil {
		t.Fatal("a removed lab should not open another service")
	}
	p.Lab = &warehouseRun{}
	p.Active = "build"
	if u, e := p.toolDestination(in); e != nil || u.Port() != "18080" {
		t.Fatal(u, e)
	}
	in.Run = "stale"
	if _, e := p.toolDestination(in); e == nil {
		t.Fatal("stale run")
	}
}

func TestBrowserReadOnlyRelayAndIsolation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, key := range []string{toolViewHeader, "X-Drydock-Desktop", "Cookie", "Authorization"} {
			if r.Header.Get(key) != "" {
				t.Errorf("upstream received %s", key)
			}
		}
		w.Header().Set("Set-Cookie", "ignored=1")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	dest, _ := url.Parse(upstream.URL + "/")
	origin := "http://127.0.0.1:60003"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr, e := toolTransport(ctx, &targetCheck{Target: "local"}, dest.Host)
	if e != nil {
		t.Fatal(e)
	}
	defer tr.CloseIdleConnections()
	handler := viewHandler(ctx, dest, tr, "proof", origin, false)
	test := func(method, host, key string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/", nil)
		r.Host = host
		r.Header.Set(toolViewHeader, key)
		r.Header.Set("X-Drydock-Desktop", "test")
		r.Header.Set("Cookie", "ignored=1")
		r.Header.Set("Authorization", "ignored")
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		if out.Code != want || out.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s %d, want %d", method, out.Code, want)
		}
	}
	host := strings.TrimPrefix(origin, "http://")
	test("GET", host, "proof", 200)
	test("POST", host, "proof", 403)
	test("GET", host, "", 403)
	test("GET", "wrong.invalid", "proof", 403)
	cancel()
	test("GET", host, "proof", 403)
}

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDatabaseCredentialsDesktopBoundary(t *testing.T) {
	previous := desktopSecret
	t.Cleanup(func() { desktopSecret = previous })
	desktopSecret = strings.Repeat("x", 64)
	app := webHandler(t.TempDir())
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	const user = "dummy-db-user-913"
	const password = "dummy-db-password-913"
	call := func(app http.Handler, session, origin, header, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1:8766/api/database-credentials", strings.NewReader(body))
		r.Header.Set("X-Drydock-Desktop", session)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Drydock-Credential-Card", header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		reply := w.Body.String()
		if w.Code != want {
			t.Fatalf("status %d; want %d", w.Code, want)
		}
		if strings.Contains(reply, user) || strings.Contains(reply, password) {
			t.Fatal("credential was disclosed")
		}
		if want == 200 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response can be cached")
		}
		return strings.TrimSpace(reply)
	}
	makeBody := func(action, scope string) string { return `{"action":"` + action + `","scope":"` + scope + `"}` }
	save := `{"action":"save","scope":"` + a + `","username":"` + user + `","password":"` + password + `"}`
	const origin = "http://127.0.0.1:8766"
	call(app, "", origin, "1", save, 403)
	call(app, desktopSecret, "https://outside.invalid", "1", save, 403)
	call(app, desktopSecret, "", "1", save, 403)
	call(app, desktopSecret, origin, "", save, 403)
	call(app, desktopSecret, origin, "1", save+` {}`, 400)
	call(app, desktopSecret, origin, "1", strings.Replace(save, password, `x\n`, 1), 400)
	call(app, desktopSecret, origin, "1", strings.Replace(save, password, strings.Repeat("z", 13<<10), 1), 400)
	check := func(body, want string) {
		t.Helper()
		if got := call(app, desktopSecret, origin, "1", body, 200); got != want {
			t.Fatal("bad staging status")
		}
	}
	check(makeBody("status", a), `{"staged":false}`)
	check(save, `{"staged":true}`)
	check(makeBody("status", b), `{"staged":false}`)
	check(makeBody("clear", b), `{"staged":false}`)
	check(makeBody("status", a), `{"staged":true}`)
	call(app, desktopSecret, origin, "1", makeBody("read", a), 400)
	check(makeBody("clear", a), `{"staged":false}`)
	check(makeBody("status", a), `{"staged":false}`)
	desktopSecret = ""
	call(webHandler(t.TempDir()), "", origin, "1", save, 405)
}

func TestDatabaseCredentialStorageExpiresAndReplaces(t *testing.T) {
	store := &databaseCredentialStore{}
	a := databaseCredentialInput{Action: "save", Scope: "first", Username: "dummy-user", Password: "dummy-password"}
	b := databaseCredentialInput{Action: "save", Scope: "second", Username: "other-user", Password: "other-password"}
	if !store.update(a, time.Minute) || !store.update(b, 15*time.Millisecond) ||
		store.update(databaseCredentialInput{Action: "status", Scope: "first"}, time.Minute) {
		t.Fatal("old plan remained staged after replacement")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		store.mu.Lock()
		cleared := store.entry == nil
		store.mu.Unlock()
		if cleared {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("staged values were not cleared at expiration")
}

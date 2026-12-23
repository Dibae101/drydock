package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const databaseCredentialTTL = 30 * time.Minute

var databaseCredentialScope = regexp.MustCompile(`^[a-f0-9]{64}$`)

type databaseCredentialInput struct {
	Action   string `json:"action"`
	Scope    string `json:"scope"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type databaseCredentialEntry struct {
	scope, username, password string
	expires                   time.Time
}

type databaseCredentialStore struct {
	mu    sync.Mutex
	entry *databaseCredentialEntry
	timer *time.Timer
}

func (s *databaseCredentialStore) clear() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.entry = nil
}

// This is a session-only staging boundary. It deliberately exposes no
// credential reader and is not connected to model, drafts or release code.
func (s *databaseCredentialStore) update(in databaseCredentialInput, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entry != nil && !time.Now().Before(s.entry.expires) {
		s.clear()
	}
	switch in.Action {
	case "save":
		s.clear()
		entry := &databaseCredentialEntry{in.Scope, in.Username, in.Password, time.Now().Add(ttl)}
		s.entry = entry
		s.timer = time.AfterFunc(ttl, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.entry == entry {
				s.clear()
			}
		})
	case "clear":
		if s.entry != nil && s.entry.scope == in.Scope {
			s.clear()
		}
	}
	return s.entry != nil && s.entry.scope == in.Scope
}

func validDatabaseCredentialValue(value string, limit int) bool {
	return len(value) > 0 && len(value) <= limit && utf8.ValidString(value) &&
		strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) < 0
}

func registerDatabaseCredentials(mux *http.ServeMux, desktop bool, ttl time.Duration) {
	if !desktop {
		return
	}
	store := &databaseCredentialStore{}
	mux.HandleFunc("POST /api/database-credentials", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("Origin") != "http://"+r.Host ||
			r.Header.Get("X-Drydock-Credential-Card") != "1" || media != "application/json" {
			http.Error(w, "Use the credential card in Drydock Desktop.", http.StatusForbidden)
			return
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
		d.DisallowUnknownFields()
		var in databaseCredentialInput
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !databaseCredentialScope.MatchString(in.Scope) {
			http.Error(w, "Invalid credential card request.", http.StatusBadRequest)
			return
		}
		switch in.Action {
		case "save":
			if !validDatabaseCredentialValue(in.Username, 128) || !validDatabaseCredentialValue(in.Password, 1024) {
				http.Error(w, "Enter a valid username and password.", http.StatusBadRequest)
				return
			}
		case "clear", "status":
			if in.Username != "" || in.Password != "" {
				http.Error(w, "Invalid credential card request.", http.StatusBadRequest)
				return
			}
		default:
			http.Error(w, "Invalid credential card request.", http.StatusBadRequest)
			return
		}
		conversationJSON(w, struct {
			Staged bool `json:"staged"`
		}{store.update(in, ttl)})
	})
}

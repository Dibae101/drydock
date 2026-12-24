package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

type chatScriptScope struct{ Target, Profile, Auth, Repo, Revision string }
type chatScriptReview struct {
	scope           chatScriptScope
	script, binding string
	until           time.Time
}

// The proposal is ephemeral. Only an operator confirmation referencing the
// exact server-issued ticket can start it, and output cannot grant permission.
func registerChatScripts(mux *http.ServeMux, resolve func(string, string, string) ([]string, string, string, error),
	run func(context.Context, string, string, string, string) (commandOutput, error)) {
	var lock sync.Mutex
	var active bool
	reviews := map[string]chatScriptReview{}
	mux.HandleFunc("POST /api/chat-script/review", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct {
			chatScriptScope
			Script string
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") ||
			!reviewRevision.MatchString(in.Revision) || !chatProjectSlug.MatchString(in.Repo) || !safeAgentText(in.Script, 5200) ||
			!(strings.HasPrefix(in.Script, "#!/bin/sh\n") || strings.HasPrefix(in.Script, "#!/bin/bash\n") || strings.HasPrefix(in.Script, "#!/usr/bin/env bash\n")) {
			http.Error(w, "A reviewed shell script and verified SSH project are required.", 400)
			return
		}
		_, host, binding, err := resolve(in.Target, in.Profile, in.Auth)
		if err != nil {
			http.Error(w, "Verify the exact SSH target again.", 409)
			return
		}
		var buf [24]byte
		if _, err = rand.Read(buf[:]); err != nil {
			http.Error(w, "Could not prepare script review.", 503)
			return
		}
		token := hex.EncodeToString(buf[:])
		now := time.Now()
		lock.Lock()
		for key, p := range reviews {
			if !p.until.After(now) {
				delete(reviews, key)
			}
		}
		if len(reviews) >= 32 {
			lock.Unlock()
			http.Error(w, "Too many pending reviews.", 429)
			return
		}
		reviews[token] = chatScriptReview{in.chatScriptScope, in.Script, binding, now.Add(5 * time.Minute)}
		lock.Unlock()
		conversationJSON(w, map[string]string{"Ticket": token, "Host": host, "Digest": digestString(in.Script)})
	})
	mux.HandleFunc("POST /api/chat-script/run", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct {
			chatScriptScope
			Ticket, Digest string
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok || r.Header.Get("Accept") != terminalStreamType {
			http.Error(w, "Open live Chat to run the reviewed script.", 400)
			return
		}
		lock.Lock()
		p, ok := reviews[in.Ticket]
		if !ok || !p.until.After(time.Now()) || p.scope != in.chatScriptScope || digestString(p.script) != in.Digest {
			lock.Unlock()
			http.Error(w, "No matching current script approval. Nothing ran.", 409)
			return
		}
		if active {
			lock.Unlock()
			http.Error(w, "A reviewed script is already running.", 409)
			return
		}
		delete(reviews, in.Ticket)
		active = true
		lock.Unlock()
		defer func() { lock.Lock(); active = false; lock.Unlock() }()
		if _, _, binding, err := resolve(in.Target, in.Profile, in.Auth); err != nil || binding != p.binding {
			http.Error(w, "The trusted target changed. Nothing ran.", 409)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		w.Header().Set("Content-Type", terminalStreamType)
		w.Header().Set("Cache-Control", "no-store")
		enc := json.NewEncoder(w)
		send := func(e terminalStreamEvent) {
			if enc.Encode(e) != nil {
				cancel()
				return
			}
			flusher.Flush()
		}
		ctx = context.WithValue(ctx, terminalEmitterKey{}, func(line string) { send(terminalStreamEvent{Line: &line}) })
		ctx = context.WithValue(ctx, exactScriptExitKey{}, true)
		// Transport only the reviewed bytes over stdin. Bash is explicit when
		// requested by the reviewed shebang, not evaluated as a command parameter.
		script := "exec 2>&1\n" + p.script
		if !strings.HasPrefix(p.script, "#!/bin/sh\n") {
			marker := "DRYDOCK_" + strings.ToUpper(in.Ticket)
			if strings.Contains(p.script, marker) {
				send(terminalStreamEvent{Error: "Invalid script boundary. Nothing ran."})
				return
			}
			script = "exec 2>&1\nexec /bin/bash -s <<'" + marker + "'\n" + p.script + "\n" + marker
		}
		result, err := run(ctx, in.Target, script, in.Profile, in.Auth)
		if err != nil {
			send(terminalStreamEvent{Error: "The runner could not verify completion. Check the server before retrying."})
			return
		}
		// Logs stay local. Return only stdout exit classification in the receipt.
		result.Output = ""
		send(terminalStreamEvent{Result: &result})
	})
}

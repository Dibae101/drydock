package main

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

func registerModelCheck(mux *http.ServeMux, complete textChat, readyHook ...func() func(bool)) {
	slot := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/model/check", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return
		}
		var input struct{}
		if !decodeLocalJSON(w, r, &input) {
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			http.Error(w, "A model check is already running.", 429)
			return
		}
		start := time.Now()
		finish := func(bool) {}
		if len(readyHook) > 0 {
			finish = readyHook[0]()
		}
		reply, err := complete(r, []chatTurn{
			{Role: "system", Content: "You are answering a model connection test. Reply exactly DRYDOCK_OK and nothing else."},
			{Role: "user", Content: "Run the connection check."},
		})
		state := "unavailable"
		switch {
		case errors.Is(err, errMuseNotConfigured):
			state = "not-configured"
		case err != nil:
		case strings.EqualFold(strings.TrimSpace(reply), "DRYDOCK_OK"):
			state = "connected"
		case strings.TrimSpace(reply) != "":
			state = "unexpected"
		}
		finish(state == "connected")
		conversationJSON(w, map[string]any{"state": state, "elapsedMs": time.Since(start).Milliseconds()})
	})
}

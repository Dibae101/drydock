package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type modelCheckTarget struct {
	complete        textChat
	record          func(bool)
	provider, model string
}

func registerModelCheck(mux *http.ServeMux, selectTarget func() modelCheckTarget) {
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
		target := selectTarget()
		if target.complete == nil {
			conversationJSON(w, map[string]any{"state": "not-configured", "elapsedMs": 0})
			return
		}
		reply, err := target.complete(r, []chatTurn{
			{Role: "system", Content: "You are answering a model connection test. Reply exactly DRYDOCK_OK and nothing else."},
			{Role: "user", Content: "Run the connection check."},
		})
		state := "unavailable"
		switch {
		case errors.Is(err, errMuseNotConfigured):
			state = "not-configured"
		case errors.Is(err, context.DeadlineExceeded):
			state = "timeout"
		case err != nil:
		case strings.EqualFold(strings.TrimSpace(reply), "DRYDOCK_OK"):
			state = "connected"
		case strings.TrimSpace(reply) != "":
			state = "unexpected"
		}
		target.record(state == "connected")
		conversationJSON(w, map[string]any{
			"state": state, "elapsedMs": time.Since(start).Milliseconds(),
			"reason":         modelReason(err),
			"testedProvider": target.provider, "testedModel": target.model,
		})
	})
}

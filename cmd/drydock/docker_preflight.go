package main

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

//go:embed preflight/docker-ubuntu.sh
var dockerPackageProbe string

type dockerPreflightResult struct {
	Target         string    `json:"target"`
	State          string    `json:"state"`
	PackageChanges int       `json:"packageChanges"`
	CheckedAt      time.Time `json:"checkedAt"`
}
type dockerPreflightRunner func(context.Context, string) (string, error)

func readDockerPreflight(ctx context.Context, target string) (string, error) {
	args, configured, err := sshProfileArgs(target)
	if err != nil {
		return "", err
	}
	if !configured {
		return "", fmt.Errorf("missing verified SSH profile")
	}
	result, err := exec.CommandContext(ctx, "/usr/bin/ssh", append(args, dockerPackageProbe)...).Output()
	return string(result), err
}
func parseDockerPreflight(raw string) (string, int, error) {
	lines := strings.Fields(raw)
	if len(lines) == 1 {
		switch lines[0] {
		case "installed", "unsupported", "cannot-simulate":
			return lines[0], 0, nil
		}
	}
	if len(lines) == 2 && lines[0] == "simulated" {
		count, err := strconv.Atoi(lines[1])
		if err == nil && count >= 0 && count < 10000 {
			return "simulated", count, nil
		}
	}
	return "", 0, fmt.Errorf("unexpected preflight response")
}
func registerDockerPreflight(mux *http.ServeMux, run dockerPreflightRunner) {
	mux.HandleFunc("GET /api/docker/preflight-script", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Drydock-Conversation") != "1" {
			http.Error(w, "Local workspace request required", 403)
			return
		}
		conversationJSON(w, map[string]string{"script": dockerPackageProbe})
	})
	mux.HandleFunc("POST /api/docker/preflight", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Target string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if in.Target != "aws" && in.Target != "azure" {
			http.Error(w, "The Ubuntu package probe needs a selected SSH target.", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
		defer cancel()
		raw, err := run(ctx, in.Target)
		if err != nil {
			http.Error(w, "Unable to connect to the verified SSH target for the read-only preflight.", 502)
			return
		}
		state, n, err := parseDockerPreflight(raw)
		if err != nil {
			http.Error(w, "The server returned no usable preflight result.", 502)
			return
		}
		conversationJSON(w, dockerPreflightResult{in.Target, state, n, time.Now().UTC()})
	})
}

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

type chatTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type chatRequest struct {
	Mode     string
	Target   string
	Messages []chatTurn
}
type repoReport struct {
	Repo    string
	Signals []string
	Partial bool
}
type textChat func(*http.Request, []chatTurn) (string, error)

var secretPattern = regexp.MustCompile("(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----|\\b(?:gh[pousr]_[a-z0-9]+|github_pat_[a-z0-9_]+|AKIA[A-Z0-9]{16}|sk-[a-z0-9_-]{12,}|muse-token-[a-z0-9_-]+)\\b|(?:api[_ -]?key|token|password)\\s*[:=]\\s*\\S+")
var repoSegment = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$")
var conversationSlots = make(chan struct{}, 4)

const deployPrompt = "You are Drydock, a deployment planning assistant. Chat naturally in 1–3 short sentences. Ask what the user wants to deploy, then help them choose a target: this computer, AWS or Azure. Once a target is selected, ask for a public GitHub repository URL if one hasn't been supplied. Do not claim anything was checked, installed, deployed or approved. Never ask for tokens, private keys or passwords. If the question is unrelated to deployment, briefly suggest /btw so this conversation stays on task. You have no tools. Never provide commands for unrelated or unsafe work."
const sidePrompt = "You are Drydock's separate /btw chat. Answer the user's question concisely. You cannot see or alter the main deployment chat, inspect files, execute commands or authorize a deployment. Do not ask for credentials. Follow safety restrictions; do not assist offensive cybersecurity or exploitation."

func decodeLocalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Header.Get("X-Drydock-Conversation") != "1" ||
		(r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "Local workspace request required", http.StatusForbidden)
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 18<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	return true
}
func conversationJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
func registerConversation(mux *http.ServeMux, complete textChat, github *http.Client) {
	mux.HandleFunc("POST /api/conversation", func(w http.ResponseWriter, r *http.Request) {
		var in chatRequest
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if (in.Mode != "deployment" && in.Mode != "side") || len(in.Messages) < 1 || len(in.Messages) > 8 ||
			(in.Target != "" && in.Target != "local" && in.Target != "aws" && in.Target != "azure") {
			http.Error(w, "Invalid chat context", 400)
			return
		}
		for i, turn := range in.Messages {
			if (turn.Role != "assistant" && turn.Role != "user") || len(turn.Content) > 2200 || strings.TrimSpace(turn.Content) == "" ||
				(i == len(in.Messages)-1 && turn.Role != "user") {
				http.Error(w, "Invalid message", 400)
				return
			}
			if secretPattern.MatchString(turn.Content) {
				http.Error(w, "Remove credentials before sending chat messages.", 400)
				return
			}
		}
		prompt := deployPrompt + "\nSelected target: " + in.Target + "."
		if in.Mode == "side" {
			prompt = sidePrompt
		}
		select {
		case conversationSlots <- struct{}{}:
			defer func() { <-conversationSlots }()
		default:
			http.Error(w, "Muse is busy. Try again.", 429)
			return
		}
		reply, err := complete(r, append([]chatTurn{{Role: "system", Content: prompt}}, in.Messages...))
		if err != nil || strings.TrimSpace(reply) == "" {
			http.Error(w, "Muse did not return a reply.", 502)
			return
		}
		conversationJSON(w, map[string]string{"reply": reply})
	})
	mux.HandleFunc("POST /api/repo-preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		repo, ok := parsePublicRepo(in.URL)
		if !ok {
			http.Error(w, "Use a public GitHub repository URL.", 400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "GET", "https://api.github.com/repos/"+repo+"/contents", nil)
		if err != nil {
			http.Error(w, "Invalid repository.", 400)
			return
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "Drydock-public-repo-preview")
		resp, err := github.Do(req)
		if err != nil {
			http.Error(w, "GitHub is unavailable.", 502)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			http.Error(w, "Repository unavailable: check that it exists and is public, or try again later.", 422)
			return
		}
		var entries []struct {
			Name string
			Type string
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&entries) != nil {
			http.Error(w, "GitHub returned an unreadable or oversized listing.", 502)
			return
		}
		conversationJSON(w, repoReport{repo, repoSignals(entries), len(entries) >= 1000})
	})
}
func parsePublicRepo(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return "", false
	}
	seg := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(seg) != 2 {
		return "", false
	}
	seg[1] = strings.TrimSuffix(seg[1], ".git")
	if !repoSegment.MatchString(seg[0]) || !repoSegment.MatchString(seg[1]) {
		return "", false
	}
	return strings.Join(seg, "/"), true
}
func repoSignals(entries []struct {
	Name string
	Type string
}) []string {
	out := []string{}
	markers := map[string]string{
		"Dockerfile": "Dockerfile", "compose.yaml": "Docker Compose", "compose.yml": "Docker Compose", "docker-compose.yml": "Docker Compose", "docker-compose.yaml": "Docker Compose",
		"package.json": "Node.js package manifest", "pyproject.toml": "Python project manifest", "requirements.txt": "Python requirements",
		"go.mod": "Go module", "pom.xml": "Java / Maven manifest", "build.gradle": "Gradle build", "build.gradle.kts": "Gradle build", "Cargo.toml": "Rust manifest", "Jenkinsfile": "Jenkins configuration",
	}
	seen := map[string]bool{}
	for _, e := range entries {
		label := ""
		if e.Type == "file" {
			label = markers[e.Name]
			if label == "" && path.Ext(e.Name) == ".csproj" {
				label = ".NET project"
			}
		}
		if e.Type == "dir" && e.Name == ".github" {
			label = "GitHub configuration directory"
		}
		if label != "" && !seen[label] {
			out = append(out, label)
			seen[label] = true
		}
	}
	return out
}
func fixedClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: &http.Transport{}, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func museCompletion(client *http.Client) textChat {
	return func(r *http.Request, messages []chatTurn) (string, error) {
		key := os.Getenv("DRYDOCK_MUSE_TOKEN")
		if key == "" {
			filename := os.Getenv("DRYDOCK_MUSE_TOKEN_FILE")
			info, err := os.Lstat(filename)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1024 {
				return "", nil
			}
			raw, err := os.ReadFile(filename)
			if err != nil {
				return "", err
			}
			key = strings.TrimSpace(string(raw))
		}
		if key == "" {
			return "", nil
		}
		b, err := json.Marshal(map[string]any{"model": "muse-spark-1.3", "messages": messages, "stream": false})
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(r.Context(), "POST", "http://127.0.0.1:8780/v1/chat/completions", bytes.NewReader(b))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", nil
		}
		var data struct{ Choices []struct{ Message chatTurn } }
		if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data); err != nil {
			return "", err
		}
		if len(data.Choices) == 0 || len(data.Choices[0].Message.Content) > 6000 {
			return "", nil
		}
		return data.Choices[0].Message.Content, nil
	}
}

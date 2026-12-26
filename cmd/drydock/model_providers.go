package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type modelProviderInput struct {
	Action   string `json:"action"`
	Provider string `json:"provider,omitempty"`
	BaseURL  string `json:"baseURL,omitempty"`
	Model    string `json:"model,omitempty"`
	Token    string `json:"token,omitempty"`
}

type modelProvider struct{ name, endpoint, model, token string }

var modelIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.@/+-]{0,129}$`)
var modelPathPattern = regexp.MustCompile(`^(/[A-Za-z0-9_.-]+)*/?$`)

// Room for a complete template or Dockerfile plus the explanation.
const modelReplyLimit = 96 << 10

var errProviderUnavailable = errors.New("the selected model provider did not return a usable reply")
var errModelConnectionRequired = errors.New("connect a model in Settings before requesting model work")

func resolveModelProvider(in modelProviderInput) (modelProvider, bool) {
	if !modelIDPattern.MatchString(in.Model) || secretPattern.MatchString(in.Model) || (in.Token != "" && len(in.Token) >= 8 && (strings.Contains(in.Model, in.Token) || strings.Contains(in.BaseURL, in.Token))) || len(in.Token) > 1024 ||
		(in.Token != "" && !museTokenLine.MatchString(in.Token)) {
		return modelProvider{}, false
	}
	var base string
	suffix := "/chat/completions"
	switch in.Provider {
	case "openai":
		base = "https://api.openai.com/v1"
	case "openrouter":
		base = "https://openrouter.ai/api/v1"
	case "anthropic":
		base = "https://api.anthropic.com/v1"
		suffix = "/messages"
	case "compatible":
		if len(in.BaseURL) > 350 {
			return modelProvider{}, false
		}
		u, err := url.Parse(in.BaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawPath != "" ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || !modelPathPattern.MatchString(u.Path) {
			return modelProvider{}, false
		}
		if u.Path != "" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") && u.Path != "/" {
			return modelProvider{}, false
		}
		switch u.Scheme {
		case "http":
			if u.Hostname() == "localhost" {
				if u.Port() == "" {
					u.Host = "127.0.0.1"
				} else {
					u.Host = net.JoinHostPort("127.0.0.1", u.Port())
				}
			}
			if u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
				return modelProvider{}, false
			}
			if u.Port() == "" || u.Port() == "8765" || u.Port() == previewPort || u.Port() == "8766" {
				return modelProvider{}, false
			}
		case "https":
		default:
			return modelProvider{}, false
		}
		base = strings.TrimSuffix(strings.TrimRight(u.String(), "/"), suffix)
	default:
		return modelProvider{}, false
	}
	if in.Provider != "compatible" && (in.BaseURL != "" || in.Token == "") {
		return modelProvider{}, false
	}
	return modelProvider{in.Provider, base + suffix, in.Model, in.Token}, true
}

// The local gateway must give up before Drydock's own HTTP client does.
func setMuseWait(req *http.Request, test bool) {
	if test {
		req.Header.Set("x-muse-timeout-ms", "50000")
		return
	}
	wait := 85 * time.Second
	if deadline, ok := req.Context().Deadline(); ok {
		wait = max(time.Until(deadline)-5*time.Second, time.Millisecond)
	}
	req.Header.Set("x-muse-timeout-ms", strconv.FormatInt(wait.Milliseconds(), 10))
}

// modelTrouble says why a model did not answer, in words the user can act on.
type modelTrouble struct{ Text string }

func (e *modelTrouble) Error() string { return e.Text }
func (e *modelTrouble) Unwrap() error { return errProviderUnavailable }

func modelReason(err error) string {
	var t *modelTrouble
	if errors.As(err, &t) {
		return t.Text
	}
	return ""
}
func modelLoopback(endpoint string) (string, bool) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return u.Host, host == "localhost" || ip != nil && ip.IsLoopback()
}

func modelHTTPError(status int, body io.Reader, endpoint string) error {
	if status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout {
		return context.DeadlineExceeded
	}
	host, local := modelLoopback(endpoint)
	who := "The model provider"
	if local {
		who = "The model gateway at " + host
	}
	// A local gateway explains itself. Text from a hosted provider can repeat
	// part of a key, so only its status is used.
	if local && body != nil {
		b, _ := io.ReadAll(io.LimitReader(body, 8<<10))
		var v struct {
			Error   json.RawMessage
			Message string
			Detail  string
		}
		text := ""
		if json.Unmarshal(b, &v) == nil {
			var inner struct{ Message string }
			if json.Unmarshal(v.Error, &inner) != nil {
				_ = json.Unmarshal(v.Error, &inner.Message)
			}
			text = firstOf(inner.Message, firstOf(v.Message, v.Detail))
		} else if len(b) < 300 && !bytes.ContainsAny(b, "<>") {
			text = string(b)
		}
		text = strings.TrimSpace(cleanTerminalLine(strings.ReplaceAll(text, "\n", " ")))
		if text != "" && !sensitiveFlow(text) {
			return &modelTrouble{fmt.Sprintf("%s answered with an error (HTTP %d): %s", who, status, flowClip(text, 300))}
		}
	}
	switch {
	case status == 401 || status == 403:
		return &modelTrouble{who + " did not accept the saved key. Open Models and enter it again."}
	case status == 404:
		return &modelTrouble{who + " does not know this model or address. Check both in Models."}
	case status == 413 || status == 400:
		return &modelTrouble{who + " rejected the request. The model may not accept this much text. Try a shorter question or another model."}
	case status == 429:
		return &modelTrouble{who + " is limiting requests or its credit has run out. Wait a little, then try again."}
	}
	return &modelTrouble{fmt.Sprintf("%s has a problem right now (HTTP %d). Try again in a moment.", who, status)}
}

func modelIOError(err error, endpoint string) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	host, local := modelLoopback(endpoint)
	if errors.Is(err, syscall.ECONNREFUSED) && local {
		return &modelTrouble{"Nothing is running at " + host + ". Start the model gateway there, then try again."}
	}
	if local {
		return &modelTrouble{"The connection to the model gateway at " + host + " broke before it answered. Check the gateway, then try again."}
	}
	return &modelTrouble{"This computer could not reach the model provider. Check your network, then try again."}
}

func (p modelProvider) complete(r *http.Request, client *http.Client, turns []chatTurn, test bool) (string, error) {
	msg := map[string]any{"model": p.model, "stream": false}
	if p.name == "anthropic" {
		var system []string
		conversation := []chatTurn{}
		for _, turn := range turns {
			if turn.Role == "system" {
				system = append(system, turn.Content)
			} else {
				conversation = append(conversation, turn)
			}
		}
		limit := 12000
		if test {
			limit = 64
		}
		msg["max_tokens"] = limit
		msg["system"] = strings.Join(system, "\n")
		msg["messages"] = conversation
	} else {
		msg["messages"] = turns
		if test {
			if p.name == "openai" {
				msg["max_completion_tokens"] = 64
			} else {
				msg["max_tokens"] = 64
			}
		}
	}
	if !test {
		attachFlowArchive(r, p, msg)
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return "", errProviderUnavailable
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, p.endpoint, bytes.NewReader(data))
	if err != nil {
		return "", errProviderUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	if p.name == "anthropic" {
		req.Header.Set("x-api-key", p.token)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	if p.name == "compatible" && p.endpoint == museGatewayURL {
		setMuseWait(req, test)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", modelIOError(err, p.endpoint)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", modelHTTPError(res.StatusCode, res.Body, p.endpoint)
	}
	var reply struct {
		Choices []struct{ Message chatTurn }
		Content []struct{ Type, Text string }
		Usage   json.RawMessage
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply); err != nil {
		return "", modelIOError(err, p.endpoint)
	}
	var text string
	if p.name == "anthropic" {
		var parts []string
		for _, block := range reply.Content {
			if block.Type == "text" {
				parts = append(parts, block.Text)
			}
		}
		text = strings.Join(parts, "\n")
	} else if len(reply.Choices) > 0 {
		text = reply.Choices[0].Message.Content
	}
	if strings.TrimSpace(text) == "" {
		return "", &modelTrouble{"The model answered with an empty message. Ask again, or try another model."}
	}
	if len(text) > modelReplyLimit {
		return "", &modelTrouble{"The model's answer was too long to use. Ask for a shorter one."}
	}
	recordModelUsage(r.Context(), p.name, reply.Usage)
	return text, nil
}

type modelConnection struct {
	sync.Mutex
	active, pending *modelProvider
	version         uint64
	ready           bool
}

func (m *modelConnection) completion(fallback textChat, client *http.Client, requireReady bool) textChat {
	return func(r *http.Request, turns []chatTurn) (string, error) {
		if _, ok := r.Context().Deadline(); !ok {
			ctx, cancel := context.WithTimeout(r.Context(), modelReplyDeadline)
			defer cancel()
			r = r.WithContext(ctx)
		}
		m.Lock()
		active, ready := m.active, m.ready
		m.Unlock()
		if requireReady && (active == nil || !ready) {
			return "", errModelConnectionRequired
		}
		if active == nil {
			if fallback == nil {
				return "", errModelConnectionRequired
			}
			return fallback(r, turns)
		}
		return active.complete(r, client, turns, false)
	}
}

func (m *modelConnection) checkTarget(fallback textChat, client *http.Client) modelCheckTarget {
	m.Lock()
	active, version := m.active, m.version
	m.Unlock()
	target := modelCheckTarget{complete: fallback, provider: "built-in"}
	if fallback == nil {
		target.provider = ""
	}
	if active != nil {
		target.provider, target.model = active.name, active.model
		target.complete = func(r *http.Request, turns []chatTurn) (string, error) {
			return active.complete(r, client, turns, false)
		}
	}
	target.record = func(ok bool) {
		m.Lock()
		defer m.Unlock()
		if m.active == active && m.version == version {
			m.ready = ok
		}
	}
	return target
}

func (m *modelConnection) discardCandidate() {
	m.pending = nil
}

func registerModelProviders(mux *http.ServeMux, m *modelConnection, desktop bool, client *http.Client) {
	if !desktop {
		return
	}
	slot := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/model/connection", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) || r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "Open Model connection in Drydock Desktop.", 403)
			return
		}
		var in modelProviderInput
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		bad := func() { http.Error(w, "Check the provider, model ID and API base URL.", 400) }
		if in.Action != "test" && (in.Provider != "" || in.BaseURL != "" || in.Model != "" || in.Token != "") {
			bad()
			return
		}
		m.Lock()
		state := "saved"
		switch in.Action {
		case "status":
		case "use":
			if m.pending == nil {
				m.Unlock()
				http.Error(w, "Test the connection first.", 409)
				return
			}
			m.active = m.pending
			m.ready = true
			m.discardCandidate()
			m.version++
		case "discard":
			m.discardCandidate()
			m.version++
		case "reset":
			m.active = nil
			m.ready = false
			m.discardCandidate()
			m.version++
		case "test":
			cfg, ok := resolveModelProvider(in)
			if !ok {
				m.Unlock()
				bad()
				return
			}
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
			default:
				m.Unlock()
				http.Error(w, "A model connection check is already running.", 429)
				return
			}
			m.discardCandidate()
			m.version++
			version := m.version
			m.Unlock()
			ctx, cancel := context.WithTimeout(r.Context(), modelTestDeadline)
			defer cancel()
			text, err := cfg.complete(r.WithContext(ctx), client, []chatTurn{{Role: "user", Content: "Reply with exactly DRYDOCK_OK and nothing else."}}, true)
			m.Lock()
			state = "unavailable"
			if m.version == version {
				if err == nil && strings.EqualFold(strings.TrimSpace(text), "DRYDOCK_OK") {
					state = "connected"
					m.pending = &cfg
				} else if errors.Is(err, context.DeadlineExceeded) {
					state = "timeout"
				} else if err == nil {
					state = "unexpected"
				}
			}
		default:
			m.Unlock()
			bad()
			return
		}
		out := map[string]any{"state": state, "activeProvider": "", "canUse": m.pending != nil, "ready": m.ready}
		if m.pending != nil {
			out["pendingProvider"], out["pendingModel"] = m.pending.name, m.pending.model
		}
		if m.active != nil {
			out["activeProvider"] = m.active.name
			out["activeModel"] = m.active.model
		}
		m.Unlock()
		conversationJSON(w, out)
	})
}

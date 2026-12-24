package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"drydock/internal/buildlog"
	"time"

	"drydock/internal/rehearsal"
)

var buildGenerationPattern = regexp.MustCompile("^[a-z0-9][a-z0-9.-]{0,63}$")

type agentBuildTarget struct {
	Host, Identity, Daemon string
	Registration           rehearsal.DockerRegistration
}
type agentBuildRunner struct{ Name, Generation, Daemon string }
type agentBuildInput struct{ Repo, Revision, Profile, Run, Generation, Daemon string }
type agentBuildReceipt struct {
	agentBuildInput
	Image, State string
}
type pendingAgentBuild struct {
	scope   agentBatchRequest
	target  agentBuildTarget
	runner  agentBuildRunner
	expires time.Time
}
type cachedAgentBuild struct {
	target  agentBuildTarget
	image   string
	expires time.Time
}
type agentBuildConnector struct {
	resolve func(agentBatchRequest) (agentBuildTarget, error)
	inspect func(context.Context) (agentBuildRunner, error)
	probe   func(context.Context, agentBatchRequest, agentBuildTarget) error
	build   func(context.Context, agentBuildInput) (agentBuildReceipt, error)
}
type agentBuildBook struct {
	mu      sync.Mutex
	pending map[string]pendingAgentBuild
	images  map[agentBatchRequest]cachedAgentBuild
	running chan struct{}
}

func newAgentBuildBook() *agentBuildBook {
	return &agentBuildBook{pending: make(map[string]pendingAgentBuild), images: make(map[agentBatchRequest]cachedAgentBuild), running: make(chan struct{}, 1)}
}
func (b *agentBuildBook) image(in agentBatchRequest, resolve func(agentBatchRequest) (agentBuildTarget, error)) (string, error) {
	in.Ticket = ""
	b.mu.Lock()
	image, ok := b.images[in]
	b.mu.Unlock()
	if ok && time.Now().Before(image.expires) {
		target, err := resolve(in)
		if err == nil && target == image.target {
			return image.image, nil
		}
		return "", errors.New("The build target or rehearsal daemon changed; review again.")
	}
	return loadAgentBatchImage(in)
}
func verifiedAgentBuildTarget(in agentBatchRequest) (agentBuildTarget, error) {
	runner, err := loadAgentRunner(in.agentRunnerCheck)
	if err != nil {
		return agentBuildTarget{}, err
	}
	_, host, identity, err := boundPackageTarget(in.Target, in.Profile, in.Auth)
	if err != nil {
		return agentBuildTarget{}, err
	}
	return agentBuildTarget{host, identity, runner.DaemonID, runner}, nil
}
func buildSocketRequest(ctx context.Context, endpoint string, input, output any) error {
	return buildSocketRequestAt(ctx, ".drydock", endpoint, input, output)
}
func buildSocketRequestAt(ctx context.Context, dir, endpoint string, input, output any) error {
	socket, err := filepath.Abs(filepath.Join(dir, "build-runner.sock"))
	if err != nil {
		return err
	}
	// A checkout, model reply, URL or HTTP payload never supplies the socket.
	d, err := os.Lstat(dir)
	if err != nil || !d.IsDir() || d.Mode().Perm()&0077 != 0 {
		return errors.New("a private runner directory is required")
	}
	s, err := os.Lstat(socket)
	if err != nil || s.Mode()&os.ModeSocket == 0 || s.Mode().Perm()&0077 != 0 {
		return errors.New("a private build runner is not registered")
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	method := http.MethodGet
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://drydock-build-runner"+endpoint, body)
	if err != nil {
		return err
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	emit := buildlog.Sink(ctx)
	if emit != nil && endpoint == "/v1/build" {
		req.Header.Set("Accept", buildlog.MediaType)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("the build runner did not confirm a result")
	}
	var raw []byte
	if emit != nil && endpoint == "/v1/build" && strings.HasPrefix(res.Header.Get("Content-Type"), buildlog.MediaType) {
		dec := json.NewDecoder(io.LimitReader(res.Body, buildlog.MaxStream))
		lines := 0
		for {
			var event buildlog.Event
			if dec.Decode(&event) != nil {
				return errors.New("build stream ended before a receipt")
			}
			if event.Error != "" {
				return errors.New("the build runner reported a failure")
			}
			if event.Line != "" {
				lines++
				if lines <= buildlog.MaxLines && buildlog.Safe(event.Line) {
					emit(event.Line)
				}
			} else if len(event.Result) != 0 {
				raw = event.Result
				break
			}
		}
	} else {
		raw, err = io.ReadAll(io.LimitReader(res.Body, 4097))
	}
	if err != nil || len(raw) > 4096 {
		return errors.New("the build runner returned an invalid response")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(output) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("the build runner returned an invalid receipt")
	}
	return nil
}
func defaultAgentBuilder() agentBuildConnector {
	return agentBuildConnector{resolve: verifiedAgentBuildTarget,
		probe: func(ctx context.Context, in agentBatchRequest, target agentBuildTarget) error {
			registered, err := loadAgentRunner(in.agentRunnerCheck)
			if err != nil || registered != target.Registration {
				return errors.New("The selected rehearsal runtime registration changed.")
			}
			return verifyRegisteredAgentDaemon(ctx, in.agentRunnerCheck, registered, executeBoundTargetCommand)
		},
		inspect: func(ctx context.Context) (agentBuildRunner, error) {
			var out agentBuildRunner
			err := buildSocketRequest(ctx, "/v1/status", nil, &out)
			return out, err
		},
		build: func(ctx context.Context, in agentBuildInput) (agentBuildReceipt, error) {
			var out agentBuildReceipt
			err := buildSocketRequest(ctx, "/v1/build", in, &out)
			return out, err
		},
	}
}
func validRegisteredBuilder(r agentBuildRunner, t agentBuildTarget) bool {
	return r.Daemon != "" && r.Daemon == t.Daemon && profileScopePattern.MatchString(t.Identity) &&
		buildGenerationPattern.MatchString(r.Name) && buildGenerationPattern.MatchString(r.Generation)
}
func registerAgentBuild(mux *http.ServeMux, b *agentBuildBook, source func(agentBatchRequest) bool, d agentBuildConnector) {
	parse := func(w http.ResponseWriter, r *http.Request, in *agentBatchRequest) bool {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return false
		}
		if !decodeLocalJSON(w, r, in) {
			return false
		}
		repo, ok := parsePublicRepo("https://github.com/" + in.Repo)
		if !ok || repo != in.Repo || !reviewRevision.MatchString(in.Revision) || !isSSHTarget(in.Target) ||
			!profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") {
			http.Error(w, "Choose a reviewed public GitHub commit and verified SSH target.", 400)
			return false
		}
		return true
	}
	inspect := func(ctx context.Context, in agentBatchRequest) (agentBuildTarget, agentBuildRunner, error) {
		t, err := d.resolve(in)
		if err != nil {
			return t, agentBuildRunner{}, errors.New("No verified dedicated rehearsal runtime is registered for the selected server.")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		r, err := d.inspect(ctx)
		if err != nil {
			return t, r, errors.New("No private build runner is responding for this workspace.")
		}
		if !validRegisteredBuilder(r, t) {
			return t, r, errors.New("The build runner is not bound to the selected rehearsal runtime.")
		}
		if d.probe == nil {
			return t, r, errors.New("The selected rehearsal runtime could not be checked.")
		}
		if err = d.probe(ctx, in, t); err != nil {
			return t, r, err
		}
		return t, r, nil
	}
	mux.HandleFunc("POST /api/agent/build/preview", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		if in.Ticket != "" || !source(in) {
			http.Error(w, "Refresh the same source revision first.", 409)
			return
		}
		t, runner, err := inspect(r.Context(), in)
		if err != nil {
			http.Error(w, err.Error()+" Nothing was built.", 409)
			return
		}
		var token [24]byte
		if _, err := rand.Read(token[:]); err != nil {
			http.Error(w, "Could not prepare build approval.", 500)
			return
		}
		ticket, now := hex.EncodeToString(token[:]), time.Now()
		expires := now.Add(3 * time.Minute)
		b.mu.Lock()
		for key, v := range b.pending {
			if !now.Before(v.expires) {
				delete(b.pending, key)
			}
		}
		if len(b.pending) >= 12 {
			b.mu.Unlock()
			http.Error(w, "Too many pending builds.", 429)
			return
		}
		b.pending[ticket] = pendingAgentBuild{in, t, runner, expires}
		b.mu.Unlock()
		conversationJSON(w, struct {
			Ticket, Runner, Host string
			Expires              time.Time
		}{ticket, runner.Name, t.Host, expires})
	})
	mux.HandleFunc("POST /api/agent/build/run", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		select {
		case b.running <- struct{}{}:
			defer func() { <-b.running }()
		default:
			http.Error(w, "A build is already running.", 429)
			return
		}
		ticket := in.Ticket
		in.Ticket = ""
		b.mu.Lock()
		p, ok := b.pending[ticket]
		if ok && p.scope == in {
			delete(b.pending, ticket)
		}
		b.mu.Unlock()
		if !ok || p.scope != in || !time.Now().Before(p.expires) || !source(in) {
			http.Error(w, "Review the exact build again before approving.", 409)
			return
		}
		t, runner, err := inspect(r.Context(), in)
		if err != nil {
			http.Error(w, err.Error()+" Nothing was started.", 409)
			return
		}
		if t != p.target || runner != p.runner {
			http.Error(w, "The approved builder or target changed. Nothing was started.", 409)
			return
		}
		input := agentBuildInput{in.Repo, in.Revision, in.Profile, ticket, runner.Generation, t.Daemon}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4*time.Minute + 10*time.Second))
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
		defer cancel()
		send, streaming := buildlog.Open(w, r)
		fail := func(message string, code int) {
			if streaming {
				send(buildlog.Event{Error: message})
				return
			}
			http.Error(w, message, code)
		}
		if streaming {
			ctx = buildlog.WithSink(ctx, func(line string) { send(buildlog.Event{Line: line}) })
		}
		result, err := d.build(ctx, input)
		if err != nil || result.agentBuildInput != input || result.State != "built" || !agentBatchImageID.MatchString(result.Image) {
			fail("No matching build receipt was verified. Check the runner before retrying. No release was requested.", 502)
			return
		}
		current, err := d.resolve(in)
		if err != nil || current != t || !source(in) {
			fail("The selected target changed while building. The image was not accepted for rehearsal.", 409)
			return
		}
		b.mu.Lock()
		now := time.Now()
		for k, v := range b.images {
			if !now.Before(v.expires) {
				delete(b.images, k)
			}
		}
		if len(b.images) >= 24 {
			for k := range b.images {
				delete(b.images, k)
				break
			}
		}
		b.images[in] = cachedAgentBuild{t, result.Image, now.Add(30 * time.Minute)}
		b.mu.Unlock()
		receipt := struct{ Status, Image string }{"build-reported", result.Image}
		if streaming {
			raw, _ := json.Marshal(receipt)
			send(buildlog.Event{Result: raw})
			return
		}
		conversationJSON(w, receipt)
	})
}

// drydock-build-runner connects an operator-installed isolated CI driver to Drydock.
// The driver is selected by private policy, not by a model, checkout, or request.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"drydock/internal/buildlog"
)

type policy struct {
	Name, Generation, Daemon, Profile, Driver string
	Repositories                              []string
}
type buildInput struct{ Repo, Revision, Profile, Run, Generation, Daemon string }
type response struct {
	buildInput
	Image, State string
}

var (
	idPattern      = regexp.MustCompile("^[a-z0-9][a-z0-9.-]{0,63}$")
	repoPattern    = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$")
	shaPattern     = regexp.MustCompile("^[0-9a-f]{40}$")
	runPattern     = regexp.MustCompile("^[0-9a-f]{48}$")
	profilePattern = regexp.MustCompile("^[0-9a-f]{64}$")
	imagePattern   = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	daemonPattern  = regexp.MustCompile("^[A-Z0-9a-z._:-]{4,100}$")
)

func acceptableRepo(s string) bool {
	return repoPattern.MatchString(s) && !strings.HasSuffix(s, "/.") && !strings.HasSuffix(s, "/..")
}
func validatePolicy(p policy) error {
	if !idPattern.MatchString(p.Name) || !idPattern.MatchString(p.Generation) || !daemonPattern.MatchString(p.Daemon) ||
		!profilePattern.MatchString(p.Profile) || !filepath.IsAbs(p.Driver) || filepath.Clean(p.Driver) != p.Driver ||
		strings.ContainsAny(p.Driver, "\r\n\x00") || len(p.Repositories) == 0 || len(p.Repositories) > 64 {
		return errors.New("invalid runner policy")
	}
	for _, repo := range p.Repositories {
		if !acceptableRepo(repo) {
			return errors.New("invalid policy repository")
		}
	}
	f, err := os.Lstat(p.Driver)
	if err != nil || !f.Mode().IsRegular() || f.Mode().Perm()&0022 != 0 || f.Mode().Perm()&0100 == 0 {
		return errors.New("driver must be a regular, operator-managed executable")
	}
	return nil
}
func readPolicy(name string) (policy, error) {
	var p policy
	st, err := os.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 8192 {
		return p, errors.New("expected a private build runner policy file")
	}
	f, err := os.Open(name)
	if err != nil {
		return p, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 8193))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		return p, errors.New("invalid build runner policy")
	}
	return p, validatePolicy(p)
}
func (p policy) approves(in buildInput) bool {
	if !acceptableRepo(in.Repo) || !shaPattern.MatchString(in.Revision) || !runPattern.MatchString(in.Run) ||
		in.Profile != p.Profile || in.Generation != p.Generation || in.Daemon != p.Daemon {
		return false
	}
	for _, repo := range p.Repositories {
		if repo == in.Repo {
			return true
		}
	}
	return false
}

type cappedOutput struct{ b bytes.Buffer }

func (c *cappedOutput) Write(p []byte) (int, error) {
	if c.b.Len()+len(p) > 96 {
		return 0, errors.New("driver output limit exceeded")
	}
	return c.b.Write(p)
}
func runDriver(ctx context.Context, p policy, in buildInput, work string) (string, error) {
	if err := validatePolicy(p); err != nil {
		return "", err
	}
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, p.Driver)
	cmd.Dir = work
	cmd.WaitDelay = 2 * time.Second
	// No desktop credentials, ambient git configuration, or app environment.
	// The operator's driver is responsible for its licensed/scoped execution sandbox.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + work, "LANG=C", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0"}
	cmd.Stdin = bytes.NewReader(data)
	var out cappedOutput
	cmd.Stdout = &out
	if emit := buildlog.Sink(ctx); emit != nil {
		cmd.Stderr = &buildlog.Writer{Emit: emit}
	}
	if err = cmd.Run(); err != nil {
		return "", err
	}
	image := strings.TrimSpace(out.b.String())
	if !imagePattern.MatchString(image) {
		return "", errors.New("driver did not return an immutable image")
	}
	return image, nil
}
func routes(p policy, root string, run func(context.Context, policy, buildInput, string) (string, error)) *http.ServeMux {
	mux := http.NewServeMux()
	slots := make(chan struct{}, 1)
	write := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(data)
	}
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, _ *http.Request) {
		write(w, struct{ Name, Generation, Daemon string }{p.Name, p.Generation, p.Daemon})
	})
	mux.HandleFunc("POST /v1/build", func(w http.ResponseWriter, r *http.Request) {
		var in buildInput
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !p.approves(in) {
			http.Error(w, "Build is outside registered runner policy.", 400)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Build busy.", 429)
			return
		}
		// A persistent per-run directory prevents ambiguous retries after restart.
		job := filepath.Join(root, in.Run)
		if err := os.Mkdir(job, 0700); err != nil {
			http.Error(w, "Build run has already been submitted or state is unavailable.", 409)
			return
		}
		work, err := os.MkdirTemp(job, "work-")
		if err != nil {
			http.Error(w, "Build workspace unavailable.", 503)
			return
		}
		defer os.RemoveAll(work)
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute+45*time.Second)
		defer cancel()
		send, streaming := buildlog.Open(w, r)
		fail := func(message string) {
			if streaming {
				send(buildlog.Event{Error: message})
				return
			}
			http.Error(w, message, 502)
		}
		if streaming {
			ctx = buildlog.WithSink(ctx, func(line string) { send(buildlog.Event{Line: line}) })
		}
		image, err := run(ctx, p, in, work)
		if err != nil || !imagePattern.MatchString(image) {
			fail("No immutable image was reported by the isolated driver. Check the runner.")
			return
		}
		result := response{in, image, "built"}
		raw, err := json.Marshal(result)
		if err != nil || os.WriteFile(filepath.Join(job, "receipt.json"), raw, 0600) != nil {
			fail("Build produced an image, but the receipt could not be recorded.")
			return
		}
		if streaming {
			send(buildlog.Event{Result: raw})
			return
		}
		write(w, result)
	})
	return mux
}
func privateDirectory(path string) error {
	f, err := os.Lstat(path)
	if err != nil || !f.IsDir() || f.Mode().Perm()&0077 != 0 {
		return errors.New("expected a private directory")
	}
	return nil
}
func serve(dir string) error {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return errors.New("use an unprivileged Unix account")
	}
	if err := privateDirectory(dir); err != nil {
		return err
	}
	p, err := readPolicy(filepath.Join(dir, "build-runner.json"))
	if err != nil {
		return err
	}
	root := filepath.Join(dir, "build-runs")
	if err = os.Mkdir(root, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err = privateDirectory(root); err != nil {
		return err
	}
	socket := filepath.Join(dir, "build-runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(socket, 0600); err != nil {
		return err
	}
	server := &http.Server{Handler: routes(p, root, runDriver), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 4 * time.Minute, MaxHeaderBytes: 4096}
	return server.Serve(listener)
}
func main() {
	dir := flag.String("dir", ".drydock", "private directory containing build-runner.json")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	if err := serve(*dir); err != nil {
		log.Fatal(fmt.Errorf("build runner: %w", err))
	}
}

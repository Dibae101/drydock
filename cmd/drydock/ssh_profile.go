package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sshProfile struct {
	Host, User, Key, Trust string
	Port                   int
	Agent                  bool
}

func isSSHTarget(target string) bool {
	return target == "server" || target == "aws" || target == "azure"
}

func profilePath(target string) (string, error) {
	if !isSSHTarget(target) {
		return "", fmt.Errorf("choose server, aws or azure")
	}
	return filepath.Join(".drydock", "ssh-"+target+".json"), nil
}

var dnsLabel = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func validSSHAddress(host string) bool {
	if len(host) == 0 || len(host) > 253 || strings.ContainsAny(host, "\x00\r\n%") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (p sshProfile) validate() error {
	safePath := func(path string) bool { return filepath.IsAbs(path) && !strings.ContainsAny(path, "\x00\r\n%$") }
	if !validSSHAddress(p.Host) || !sshUser.MatchString(p.User) || p.Port < 1 || p.Port > 65535 {
		return fmt.Errorf("enter a DNS name or IP address, a valid SSH username, and a port between 1 and 65535")
	}
	if !safePath(p.Trust) || p.Agent == (p.Key != "") || (p.Key != "" && !safePath(p.Key)) {
		return fmt.Errorf("use absolute local paths and exactly one authentication method: a key file or SSH agent")
	}
	return nil
}
func (p sshProfile) args() []string {
	args := []string{"-F", "/dev/null", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ConnectionAttempts=1",
		"-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile=" + strconv.Quote(p.Trust),
		"-o", "UpdateHostKeys=no", "-o", "ControlPath=none", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no", "-o", "PreferredAuthentications=publickey"}
	if p.Agent {
		args = append(args, "-o", "IdentityFile=none", "-o", "IdentitiesOnly=no")
	} else {
		args = append(args, "-o", "IdentityAgent=none", "-o", "IdentitiesOnly=yes", "-i", p.Key)
	}
	return append(args, "-p", strconv.Itoa(p.Port), "-l", p.User, "--", p.Host)
}
func (p sshProfile) label() string {
	if p.Port == 22 && !strings.Contains(p.Host, ":") {
		return p.Host
	}
	return net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}
func (p sshProfile) scope(target string) string {
	host := strings.ToLower(p.Host)
	if p.Port != 22 {
		host = net.JoinHostPort(host, strconv.Itoa(p.Port))
	}
	return digestString(target + "\x00" + host + "\x00" + p.User)
}

func loadSSHProfile(target string) (sshProfile, bool, error) {
	path, err := profilePath(target)
	if err != nil {
		return sshProfile{}, false, err
	}
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8192 {
			return sshProfile{}, true, fmt.Errorf("unsafe SSH profile file; expected a private regular file")
		}
		f, err := os.Open(path)
		if err != nil {
			return sshProfile{}, true, err
		}
		defer f.Close()
		d := json.NewDecoder(io.LimitReader(f, 8193))
		d.DisallowUnknownFields()
		var p sshProfile
		if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
			return sshProfile{}, true, fmt.Errorf("invalid SSH profile file")
		}
		return p, true, p.validate()
	}
	if !errors.Is(err, os.ErrNotExist) {
		return sshProfile{}, true, err
	}
	prefix := "DRYDOCK_" + strings.ToUpper(target) + "_"
	p := sshProfile{Host: os.Getenv(prefix + "SSH_HOST"), User: os.Getenv(prefix + "SSH_USER"), Key: os.Getenv(prefix + "SSH_KEY"), Trust: os.Getenv(prefix + "KNOWN_HOSTS"), Port: 22}
	if p.Host == "" || p.User == "" || p.Key == "" || p.Trust == "" {
		return sshProfile{}, false, nil
	}
	return p, true, p.validate()
}

func persistSSHProfile(path string, p sshProfile, replace bool, check func(sshProfile) error) error {
	if err := p.validate(); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil && !replace {
		return fmt.Errorf("this workspace already has a saved profile for this platform; use --replace only if you intend to change it")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := check(p); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ssh-profile-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !replace {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}
func configureSSHProfile(argv []string) error {
	flags := flag.NewFlagSet("ssh-profile", flag.ContinueOnError)
	target := flags.String("target", "", "server, aws or azure")
	host := flags.String("host", "", "server DNS name or IP")
	user := flags.String("user", "", "server SSH username")
	port := flags.Int("port", 22, "SSH port")
	trust := flags.String("known-hosts", "", "absolute local verified known_hosts path")
	key := flags.String("identity", "", "absolute local private key path (do not paste the key)")
	agent := flags.Bool("agent", false, "use the running local SSH agent")
	replace := flags.Bool("replace", false, "explicitly replace an existing profile")
	if err := flags.Parse(argv); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	path, err := profilePath(*target)
	if err != nil {
		return err
	}
	if _, configured, err := loadSSHProfile(*target); (configured || err != nil) && !*replace {
		return fmt.Errorf("a profile already exists; rerun with --replace only if you intend to switch this workspace to the new server")
	}
	p := sshProfile{Host: *host, User: *user, Port: *port, Trust: *trust, Key: *key, Agent: *agent}
	return persistSSHProfile(path, p, *replace, func(p sshProfile) error {
		if p.Agent && os.Getenv("SSH_AUTH_SOCK") == "" {
			return fmt.Errorf("no local SSH agent is available in this terminal")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(p.args(), "uname -s")...)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("strict SSH verification failed; profile was not saved")
		}
		if strings.TrimSpace(string(out)) != "Linux" {
			return fmt.Errorf("the host did not report Linux; profile was not saved")
		}
		fmt.Fprintln(os.Stdout, "SSH and Linux verified. Saving local connection settings only.")
		return nil
	})
}

type sshSaveRequest struct {
	Target, Host, User, Key, Fingerprint string
	Port                                 int
	Agent, Replace                       bool
}

func registerSSHProfileSave(mux *http.ServeMux, save func(context.Context, sshSaveRequest) (string, error)) {
	mux.HandleFunc("GET /api/ssh/profile", func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		local := workspaceLoopback(r.Host)
		if !local || (origin != "" && origin != "http://"+r.Host) || r.Header.Get("X-Drydock-Workspace") != "ssh-profile" {
			http.Error(w, "Open the local SSH connection setup.", http.StatusForbidden)
			return
		}
		target := r.URL.Query().Get("target")
		if _, err := profilePath(target); err != nil {
			http.Error(w, "Choose AWS or Azure.", http.StatusBadRequest)
			return
		}
		profile, exists, err := loadSSHProfile(target)
		if err != nil {
			http.Error(w, "Drydock could not read the local SSH profile.", http.StatusUnprocessableEntity)
			return
		}
		if !exists {
			conversationJSON(w, struct{ Saved bool }{})
			return
		}
		auth := "key"
		if profile.Agent {
			auth = "agent"
		}
		// Deliberately omit the key path, trust store path, and all credential material.
		conversationJSON(w, struct {
			Saved                             bool
			Host, User, Auth, Scope, Revision string
			CanForget                         bool
			Port                              int
		}{true, profile.Host, profile.User, auth, profile.scope(target), sshProfileRevision(profile), hasLocalSSHProfile(target), profile.Port})
	})
	mux.HandleFunc("POST /api/ssh/profile", func(w http.ResponseWriter, r *http.Request) {
		var in sshSaveRequest
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local Drydock workspace to save a connection.", http.StatusForbidden)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		scope, err := save(r.Context(), in)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		conversationJSON(w, struct{ Scope string }{Scope: scope})
	})
}

func sshProfileRevision(p sshProfile) string {
	return digestString(fmt.Sprintf("%q %q %q %q %d %t", p.Host, p.User, p.Key, p.Trust, p.Port, p.Agent))
}

func hasLocalSSHProfile(target string) bool {
	path, err := profilePath(target)
	if err != nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func forgetSSHProfile(target, revision string) error {
	path, err := profilePath(target)
	if err != nil || !profileScopePattern.MatchString(revision) {
		return errors.New("Choose a saved SSH profile.")
	}
	if !sshSaveMu.TryLock() {
		return errors.New("Connection settings are changing. Try again shortly.")
	}
	defer sshSaveMu.Unlock()
	if !hasLocalSSHProfile(target) {
		return errors.New("No local profile exists to forget.")
	}
	p, ok, err := loadSSHProfile(target)
	if err != nil || !ok || sshProfileRevision(p) != revision {
		return errors.New("This profile changed. Reopen it and check the destination before retrying.")
	}
	if err := os.Remove(path); err != nil {
		return errors.New("Could not remove the saved profile.")
	}
	_ = os.Remove(filepath.Join(sshServersDir, p.scope(target)+".json"))
	return nil
}

func registerSSHProfileForget(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/ssh/profile/forget", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Target, Revision string }
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace to forget a profile.", http.StatusForbidden)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if err := forgetSSHProfile(in.Target, in.Revision); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		conversationJSON(w, struct{ Removed bool }{true})
	})
}

var sshSaveMu sync.Mutex

func saveSSHProfileFromWorkspace(ctx context.Context, in sshSaveRequest) (string, error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return "", errors.New("In-app profile saving is supported on macOS and Linux. Use the Windows guide for a manual SSH check.")
	}
	return saveWorkspaceSSHProfile(ctx, in, verifyWorkspaceSSHProfile)
}

func verifyWorkspaceSSHProfile(ctx context.Context, p sshProfile) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(p.args(), "uname -s")...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return errors.New(sshReadinessHint(err, ctx.Err()) + " The profile was not saved.")
	}
	if strings.TrimSpace(string(out)) != "Linux" {
		return errors.New("The server did not report Linux. The profile was not saved.")
	}
	return ctx.Err()
}

var sshFingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

// Scanned keys are untrusted. Only a key that matches the operator's
// independently obtained fingerprint may enter this connection's trust file.
func pinnedSSHHostLine(scan, label, expected string) (string, bool) {
	if !sshFingerprintPattern.MatchString(expected) {
		return "", false
	}
	for _, line := range strings.Split(scan, "\n") {
		parts := strings.Fields(line)
		if len(parts) != 3 {
			continue
		}
		switch parts[1] {
		case "ssh-ed25519", "ssh-rsa", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
		default:
			continue
		}
		publicKey, err := base64.StdEncoding.DecodeString(parts[2])
		if err != nil || len(publicKey) == 0 {
			continue
		}
		digest := sha256.Sum256(publicKey)
		if "SHA256:"+base64.RawStdEncoding.EncodeToString(digest[:]) == expected {
			return label + " " + parts[1] + " " + parts[2] + "\n", true
		}
	}
	return "", false
}

func scanPinnedSSHKey(ctx context.Context, p sshProfile, expected string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh-keyscan", "-T", "5", "-p", strconv.Itoa(p.Port), p.Host)
	scan, err := cmd.Output()
	if err != nil || len(scan) == 0 || len(scan) > 64<<10 {
		return "", errors.New("Could not read the server host key. Check the address, SSH port, and that your network is allowed to reach it.")
	}
	label := p.Host
	if p.Port != 22 {
		label = net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	}
	line, ok := pinnedSSHHostLine(string(scan), label, expected)
	if !ok {
		return "", errors.New("Host fingerprint did not match. No sign-in was attempted and nothing was saved. Check the fingerprint in a trusted console before retrying.")
	}
	return line, nil
}

func saveWorkspaceSSHProfile(ctx context.Context, in sshSaveRequest, check func(context.Context, sshProfile) error) (string, error) {
	path, err := profilePath(in.Target)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("Drydock could not find its local home folder.")
	}
	trust := filepath.Join(home, ".ssh", "drydock_known_hosts")
	if in.Key != "" {
		if in.Key, err = localKeyPath(in.Key); err != nil {
			return "", err
		}
	}
	p := sshProfile{Host: in.Host, User: in.User, Port: in.Port, Trust: trust, Key: in.Key, Agent: in.Agent}
	if err := p.validate(); err != nil {
		return "", err
	}
	if in.Fingerprint != "" && !sshFingerprintPattern.MatchString(in.Fingerprint) {
		return "", errors.New("Enter the server’s SHA256 host fingerprint from a trusted source, not the fingerprint of your PEM key.")
	}
	if in.Fingerprint == "" {
		info, err := os.Lstat(trust)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0022 != 0 {
			return "", errors.New("Enter the expected server fingerprint or verify it in Terminal first.")
		}
	}
	if p.Agent && os.Getenv("SSH_AUTH_SOCK") == "" {
		return "", errors.New("Drydock cannot see your SSH agent. Start Drydock from the Terminal session with the loaded key, or use a local key path.")
	}
	if !sshSaveMu.TryLock() {
		return "", errors.New("A profile check is already running. Try again when it finishes.")
	}
	defer sshSaveMu.Unlock()
	verify := func(p sshProfile) error { return check(ctx, p) }
	current, exists, loadErr := loadSSHProfile(in.Target)
	if in.Fingerprint == "" && exists && loadErr == nil && current == p {
		if err := verify(p); err != nil {
			return "", err
		}
		return p.scope(in.Target), nil
	}
	if (exists || loadErr != nil) && !in.Replace {
		return "", errors.New("The saved profile was not changed. Use Check saved connection to reuse it, or confirm replacement to save these settings.")
	}
	var removeOnFailure string
	if in.Fingerprint != "" {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			return "", errors.New("In-app host verification is available on macOS and Linux.")
		}
		line, err := scanPinnedSSHKey(ctx, p, in.Fingerprint)
		if err != nil {
			return "", err
		}
		dir, err := filepath.Abs(filepath.Join(filepath.Dir(path), "ssh-trust"))
		if err != nil || os.MkdirAll(dir, 0700) != nil {
			return "", errors.New("Could not open the private SSH trust folder.")
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return "", errors.New("The local SSH trust folder must be private.")
		}
		file, err := os.CreateTemp(dir, "host-")
		if err != nil {
			return "", errors.New("Could not store the trusted server key locally.")
		}
		removeOnFailure = file.Name()
		defer func() {
			if removeOnFailure != "" {
				os.Remove(removeOnFailure)
			}
		}()
		_, writeErr := file.WriteString(line)
		if closeErr := file.Close(); writeErr != nil || closeErr != nil {
			return "", errors.New("Could not store the trusted server key locally.")
		}
		p.Trust = file.Name()
	}
	if exists && loadErr == nil {
		// Projects already bound to the previous server keep working.
		_ = rememberSSHServer(in.Target, current)
	}
	if err := persistSSHProfile(path, p, in.Replace, verify); err != nil {
		var filesystemError *os.PathError
		var linkError *os.LinkError
		if errors.As(err, &filesystemError) || errors.As(err, &linkError) {
			return "", errors.New("Drydock could not write the local profile. Nothing was changed on the server.")
		}
		return "", err
	}
	removeOnFailure = ""
	_ = rememberSSHServer(in.Target, p)
	return p.scope(in.Target), nil
}

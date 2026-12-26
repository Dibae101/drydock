package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Each platform has one selected connection, and older parts of Drydock read
// only that one. Every verified server is also kept here by its identity, so a
// staging project and a production project can use different machines at once.
var sshServersDir = filepath.Join(".drydock", "ssh-servers")

type sshServer struct {
	Target  string
	Profile sshProfile
	Saved   time.Time
}

func rememberSSHServer(target string, p sshProfile) error {
	if !isSSHTarget(target) || p.validate() != nil {
		return errors.New("that connection can't be saved")
	}
	if err := os.MkdirAll(sshServersDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(sshServersDir, ".server-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(sshServer{target, p, time.Now().UTC()})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(sshServersDir, p.scope(target)+".json"))
}

func readSSHServer(scope string) (sshServer, bool) {
	var s sshServer
	if !profileScopePattern.MatchString(scope) {
		return s, false
	}
	path := filepath.Join(sshServersDir, scope+".json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return s, false
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil || !isSSHTarget(s.Target) || s.Profile.validate() != nil || s.Profile.scope(s.Target) != scope {
		return sshServer{}, false
	}
	return s, true
}

// boundSSHProfile returns the exact server a project was checked against. With
// no scope it returns the platform's selected connection.
func boundSSHProfile(target, scope, auth string) (sshProfile, bool, error) {
	p, ok, err := loadSSHProfile(target)
	if scope == "" || ok && err == nil && terminalProfileMatches(p, target, scope, auth) {
		return p, ok, err
	}
	if s, found := readSSHServer(scope); found && s.Target == target && terminalProfileMatches(s.Profile, target, scope, auth) {
		return s.Profile, true, nil
	}
	return p, ok, err
}

type sshServerView struct {
	Target, Host, User, Auth, Scope string
	Port                            int
	Saved                           time.Time
}

func listSSHServers() []sshServerView {
	out := []sshServerView{}
	seen := map[string]bool{}
	add := func(target string, p sshProfile, saved time.Time) {
		scope := p.scope(target)
		if seen[scope] {
			return
		}
		seen[scope] = true
		auth := "key"
		if p.Agent {
			auth = "agent"
		}
		out = append(out, sshServerView{target, p.Host, p.User, auth, scope, p.Port, saved})
	}
	entries, _ := os.ReadDir(sshServersDir)
	for _, e := range entries {
		if s, ok := readSSHServer(strings.TrimSuffix(e.Name(), ".json")); ok {
			add(s.Target, s.Profile, s.Saved)
		}
	}
	for _, target := range []string{"server", "aws", "azure"} {
		if p, ok, err := loadSSHProfile(target); ok && err == nil {
			add(target, p, time.Time{})
		}
	}
	slices.SortFunc(out, func(a, b sshServerView) int { return b.Saved.Compare(a.Saved) })
	return out
}

type sshHostKey struct {
	Type, Fingerprint string
	Known             bool
}

// scanSSHHostKeys reports what the server claims to be. It never signs in. The
// person compares the fingerprint, and saving pins exactly that key.
func scanSSHHostKeys(ctx context.Context, host string, port int) ([]sshHostKey, error) {
	if !validSSHAddress(host) || port < 1 || port > 65535 {
		return nil, errors.New("Enter only the server’s address, such as 203.0.113.10 or app.example.com.")
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ssh-keyscan", "-T", "6", "-p", strconv.Itoa(port), host).Output()
	if len(out) == 0 || len(out) > 64<<10 {
		_ = err
		return nil, errors.New("No SSH server answered at " + net.JoinHostPort(host, strconv.Itoa(port)) + ". Check that the machine is running and that its firewall or security group allows SSH from this computer.")
	}
	trusted := map[string]bool{}
	if home, err := os.UserHomeDir(); err == nil {
		label := host
		if port != 22 {
			label = net.JoinHostPort(host, strconv.Itoa(port))
		}
		for _, name := range []string{"known_hosts", "drydock_known_hosts"} {
			known, _ := exec.CommandContext(ctx, "ssh-keygen", "-F", label, "-f", filepath.Join(home, ".ssh", name)).Output()
			for _, line := range strings.Split(string(known), "\n") {
				if f := strings.Fields(line); len(f) >= 3 && !strings.HasPrefix(line, "#") {
					trusted[f[2]] = true
				}
			}
		}
	}
	keys := []sshHostKey{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(f[1], "ssh-") && !strings.HasPrefix(f[1], "ecdsa-") {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(f[2])
		if err != nil || len(raw) == 0 {
			continue
		}
		sum := sha256.Sum256(raw)
		keys = append(keys, sshHostKey{f[1], "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), trusted[f[2]]})
	}
	if len(keys) == 0 {
		return nil, errors.New("The server answered but did not present a host key Drydock can check.")
	}
	// A key this computer already trusts comes first, then the modern type.
	slices.SortStableFunc(keys, func(a, b sshHostKey) int { return hostKeyRank(a) - hostKeyRank(b) })
	return keys, nil
}
func hostKeyRank(k sshHostKey) int {
	n := 2
	switch k.Type {
	case "ssh-ed25519":
		n = 0
	case "ecdsa-sha2-nistp256":
		n = 1
	}
	if !k.Known {
		n += 10
	}
	return n
}

// localKeyPath accepts what people type or drag in, and explains the two
// problems that otherwise surface as a rejected sign-in.
func localKeyPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if n := len(path); n > 1 && (path[0] == '"' || path[0] == '\'') && path[n-1] == path[0] {
		path = path[1 : n-1]
	}
	path = strings.ReplaceAll(path, `\ `, " ")
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("Enter the key’s full path.")
		}
		path = filepath.Join(home, rest)
	}
	if strings.Contains(path, "PRIVATE KEY") || strings.ContainsAny(path, "\r\n") {
		return "", errors.New("Enter where the key file is, not its contents.")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Enter the key’s full path, for example ~/Downloads/server.pem.")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("There is no file at " + path + ".")
	}
	if err != nil {
		return "", errors.New("Drydock can’t open " + path + ". Move the key to a folder this app can read, or load it into your SSH agent.")
	}
	if info.IsDir() {
		return "", errors.New(path + " is a folder. Choose the key file inside it.")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return "", errors.New("Other users on this computer can read that key, so SSH refuses to use it. Run this in Terminal, then try again: chmod 600 " + runnerShellArg(path))
	}
	return path, nil
}

func registerSSHServers(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ssh/servers", func(w http.ResponseWriter, r *http.Request) {
		if !workspaceLoopback(r.Host) || r.Header.Get("X-Drydock-Workspace") != "ssh-profile" {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return
		}
		conversationJSON(w, struct{ Servers []sshServerView }{listSSHServers()})
	})
	mux.HandleFunc("POST /api/ssh/host", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Host string
			Port int
		}
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		keys, err := scanSSHHostKeys(r.Context(), in.Host, in.Port)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		conversationJSON(w, struct{ Keys []sshHostKey }{keys})
	})
	mux.HandleFunc("POST /api/ssh/servers/forget", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Scope string }
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if !profileScopePattern.MatchString(in.Scope) {
			http.Error(w, "Choose a saved server.", http.StatusBadRequest)
			return
		}
		for _, target := range []string{"server", "aws", "azure"} {
			if p, ok, err := loadSSHProfile(target); ok && err == nil && p.scope(target) == in.Scope && hasLocalSSHProfile(target) {
				if err := forgetSSHProfile(target, sshProfileRevision(p)); err != nil {
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
			}
		}
		if err := os.Remove(filepath.Join(sshServersDir, in.Scope+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			http.Error(w, "Could not remove the saved server.", http.StatusConflict)
			return
		}
		conversationJSON(w, struct{ Removed bool }{true})
	})
}

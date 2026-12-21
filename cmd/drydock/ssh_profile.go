package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type sshProfile struct {
	Host, User, Key, Trust string
	Port                   int
	Agent                  bool
}

func profilePath(target string) (string, error) {
	if target != "aws" && target != "azure" {
		return "", fmt.Errorf("choose aws or azure")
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
	target := flags.String("target", "", "aws or azure")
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

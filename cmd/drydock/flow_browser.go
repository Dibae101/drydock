package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Only the desktop main process can lease a tool view. The web workspace
// receives pixels and status, never the relay credential or the SSH profile.
type toolViewRequest struct {
	Project, Run, Tool string
	Port               int
	Interactive        bool
}

const toolViewHeader = "X-Drydock-View"

func (p *flowProject) toolDestination(in toolViewRequest) (*url.URL, error) {
	if p.ID != in.Project || p.Run != in.Run || p.Target == nil {
		return nil, errChanged
	}
	port := map[string]int{"jenkins": 8080, "grafana": 3000, "prometheus": 9090, "app": p.Config.Port}[in.Tool]
	if rel := p.Release; in.Tool == "app" && rel != nil && rel.HostPort > 0 && rel.Target == flowProfileName(p.Target) {
		port = rel.HostPort
	}
	if in.Tool == "app" && p.Preview != "" && p.Target.Target == "local" {
		u, e := url.Parse(p.Preview)
		if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/drydock-static-preview/") || u.User != nil || in.Interactive {
			return nil, errChanged
		}
		port, _ = strconv.Atoi(u.Port())
		if validViewPort(port) {
			return u, nil
		}
		return nil, errChanged
	}
	if in.Tool == "jenkins" && p.Config.Warehouse {
		if !p.labOpen() || p.Active != "build" {
			return nil, errors.New("Lab Jenkins is available only during the build. Open the recorded activity instead.")
		}
		port = 18080
	} else if p.Config.Warehouse {
		return nil, errors.New("This lab service is private to Kubernetes. Open recorded activity for its checks.")
	}
	if in.Tool == "custom" {
		port = in.Port
	}
	if !validViewPort(port) || (in.Port != 0 && in.Port != port) {
		return nil, errors.New("Choose a project service on a non-reserved port.")
	}
	return url.Parse("http://127.0.0.1:" + strconv.Itoa(port) + "/")
}
func validViewPort(port int) bool {
	return port >= 1024 && port <= 65535 && port != 8765 && strconv.Itoa(port) != previewPort && port != 8766 && port != 2375 && port != 2376 && port != 9222
}

// OpenSSH -W creates a single loopback stream without a remote shell, agent
// forwarding or a public listener. An HTTP keepalive reuses that stream.
func toolTransport(ctx context.Context, t *targetCheck, destination string) (*http.Transport, error) {
	tr := &http.Transport{MaxConnsPerHost: 5, MaxIdleConnsPerHost: 5, IdleConnTimeout: 25 * time.Second, ResponseHeaderTimeout: 20 * time.Second}
	if t.Target == "local" {
		return tr, nil
	}
	profile, e := flowProfile(t)
	if e != nil {
		return nil, e
	}
	tr.DialContext = func(dial context.Context, network, addr string) (net.Conn, error) {
		if addr != destination || dial.Err() != nil || ctx.Err() != nil {
			return nil, errChanged
		}
		cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append([]string{"-W", destination}, profile.args()...)...)
		// Direct OS pipes avoid waiting on a copy goroutine after a failed SSH connection.
		stdin, e := cmd.StdinPipe()
		if e != nil {
			return nil, e
		}
		stdout, e := cmd.StdoutPipe()
		if e != nil {
			stdin.Close()
			return nil, e
		}
		if e = cmd.Start(); e != nil {
			stdin.Close()
			stdout.Close()
			return nil, e
		}
		client, server := net.Pipe()
		go func() { _, _ = io.Copy(stdin, server); stdin.Close() }()
		go func() { _, _ = io.Copy(server, stdout); server.Close(); _ = cmd.Wait() }()
		return client, nil
	}
	return tr, nil
}

func viewHandler(ctx context.Context, dest *url.URL, tr *http.Transport, key, origin string, interactive bool) http.Handler {
	proxy := &httputil.ReverseProxy{Transport: tr, Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme = "http"
		r.Out.URL.Host = dest.Host
		r.Out.Host = dest.Host
		r.Out.Header.Del(toolViewHeader)
		r.Out.Header.Del("X-Drydock-Desktop")
		r.Out.Header.Del("Authorization")
		if r.Out.Header.Get("Origin") == origin {
			r.Out.Header.Set("Origin", "http://"+dest.Host)
		}
		r.Out.Header.Del("Referer")
		if !interactive {
			r.Out.Header.Del("Cookie")
		}
	}, ModifyResponse: func(resp *http.Response) error {
		if !interactive {
			resp.Header.Del("Set-Cookie")
		}
		resp.Header.Del("WWW-Authenticate")
		resp.Header.Del("Clear-Site-Data")
		resp.Header.Del("Alt-Svc")
		if loc := resp.Header.Get("Location"); loc != "" {
			if u, e := url.Parse(loc); e == nil && u.Scheme == "http" && u.Host == dest.Host && u.User == nil {
				resp.Header.Set("Location", origin+u.RequestURI())
			}
		}
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "Tool unavailable. Check its listener and connection.", 502)
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil || "http://"+r.Host != origin || subtle.ConstantTimeCompare([]byte(r.Header.Get(toolViewHeader)), []byte(key)) != 1 || r.URL.IsAbs() || r.Method == "CONNECT" || r.Header.Get("Upgrade") != "" || (!interactive && r.Method != "GET" && r.Method != "HEAD") {
			http.Error(w, "This view is private or read-only.", http.StatusForbidden)
			return
		}
		// Never let a static preview become a browser for another path.
		if dest.Path != "/" && (!strings.HasPrefix(r.URL.Path, dest.Path) || strings.Contains(r.URL.Path, "..")) {
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func (s *flowServer) toolView(w http.ResponseWriter, r *http.Request) {
	if desktopSecret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(toolViewHeader)), []byte(desktopSecret)) != 1 {
		http.NotFound(w, r)
		return
	}
	var in toolViewRequest
	if json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&in) != nil {
		http.Error(w, "Invalid tool request", 400)
		return
	}
	p, e := s.project(in.Project)
	if e != nil {
		http.Error(w, "Choose a project first.", 400)
		return
	}
	p.Lock()
	dest, e := p.toolDestination(in)
	t := p.Target
	p.Unlock()
	if e != nil {
		http.Error(w, e.Error(), 409)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	tr, e := toolTransport(ctx, t, dest.Host)
	if e != nil {
		http.Error(w, "Reconnect the selected SSH profile.", 409)
		return
	}
	defer tr.CloseIdleConnections()
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		http.Error(w, "Unable to open the private viewer.", 503)
		return
	}
	origin := "http://" + ln.Addr().String()
	key := flowID() + flowID()
	srv := &http.Server{Handler: viewHandler(ctx, dest, tr, key, origin, in.Interactive), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second}
	defer srv.Close()
	go func() { _ = srv.Serve(ln); cancel() }()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	if json.NewEncoder(w).Encode(flowMap{"origin": origin, "path": dest.Path, "key": key, "port": dest.Port()}) != nil || http.NewResponseController(w).Flush() != nil {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.Lock()
			next, err := p.toolDestination(in)
			valid := err == nil && next.String() == dest.String() && p.Target == t && p.connectionStatus() != "disconnected"
			p.Unlock()
			if !valid {
				return
			}
		}
	}
}

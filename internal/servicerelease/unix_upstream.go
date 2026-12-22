package servicerelease

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var upstreamSocketName = regexp.MustCompile("^[a-z][a-z0-9-]{0,39}[.]sock$")

const upstreamHost = "drydock-private-upstream.invalid"
const upstreamHealthPath = "/.well-known/drydock-release"

// UnixUpstream is a read-only private adapter. The operator provides an owned
// 0700 directory and a socket name, never a URL or route from a model request.
type UnixUpstream struct {
	transport *http.Transport
	proxy     *httputil.ReverseProxy
}

func NewUnixUpstream(dir, name string) (*UnixUpstream, error) {
	if !filepath.IsAbs(dir) || !upstreamSocketName.MatchString(name) {
		return nil, ErrInvalid
	}
	di, err := os.Lstat(dir)
	if err != nil || !di.IsDir() || di.Mode().Perm()&0077 != 0 {
		return nil, errors.New("upstream sockets require a private directory")
	}
	socket := filepath.Join(dir, name)
	if err := validUpstreamSocket(socket); err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" || address != upstreamHost+":80" {
				return nil, errors.New("upstream transport rejected a different destination")
			}
			if err := validUpstreamSocket(socket); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true, ResponseHeaderTimeout: 3 * time.Second, MaxResponseHeaderBytes: 16 << 10,
	}
	p := &httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.Out.URL.Scheme = "http"
			req.Out.URL.Host = upstreamHost
			req.Out.Host = upstreamHost
			req.Out.Header.Del("Authorization")
			req.Out.Header.Del("Cookie")
			req.Out.Header.Del(routeIdentityHeader)
		},
		ModifyResponse: func(res *http.Response) error {
			if res.StatusCode >= 300 && res.StatusCode < 400 {
				return errors.New("private upstream redirects are not supported")
			}
			res.Header.Del("Set-Cookie")
			res.Header.Del(routeIdentityHeader)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Private upstream unavailable.", http.StatusBadGateway)
		},
	}
	return &UnixUpstream{tr, p}, nil
}

func validUpstreamSocket(socket string) error {
	info, err := os.Lstat(socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("registered upstream is not a private Unix socket")
	}
	return nil
}

func (u *UnixUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Upgrade") != "" || r.URL.IsAbs() {
		http.Error(w, "This private route permits read-only HTTP requests.", http.StatusMethodNotAllowed)
		return
	}
	bounded, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	u.proxy.ServeHTTP(w, r.WithContext(bounded))
}

func (u *UnixUpstream) Probe(ctx context.Context, want string) error {
	return u.probe(ctx, want, false)
}
func (u *UnixUpstream) ProbeRouted(ctx context.Context, want string) error {
	return u.probe(ctx, want, true)
}
func (u *UnixUpstream) probe(ctx context.Context, want string, routed bool) error {
	if !digest.MatchString(want) {
		return ErrInvalid
	}
	bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, http.MethodGet, "http://"+upstreamHost+upstreamHealthPath, nil)
	if err != nil {
		return err
	}
	client := http.Client{Transport: u.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 128))
	if err != nil || res.StatusCode != http.StatusOK || string(body) != want || (routed && res.Header.Get(routeIdentityHeader) != want) {
		return errors.New("private health check did not confirm the expected release")
	}
	return nil
}

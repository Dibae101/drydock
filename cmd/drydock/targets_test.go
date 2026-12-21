package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTargetReadinessRequiresExplicitCheckAndAbstainsWhenUnconfigured(t *testing.T) {
	for _, k := range []string{"SSH_HOST", "SSH_USER", "SSH_KEY", "KNOWN_HOSTS"} {
		t.Setenv("DRYDOCK_AZURE_"+k, "")
	}
	h := webHandler(t.TempDir())
	request := httptest.NewRequest("GET", "/api/readiness?target=azure", nil)
	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, request)
	if denied.Code != 403 {
		t.Fatal(denied.Code)
	}
	request.Header.Set("X-Drydock-Check", "readiness")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, request)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "SSH profile is not configured") || !strings.Contains(rr.Body.String(), "\"ready\":false") {
		t.Fatal(rr.Code, rr.Body.String())
	}
	for _, host := range []string{"-oProxyCommand=bad", "example;date", "a/b"} {
		if validSSHHost(host, "ubuntu") {
			t.Fatal("accepted malformed target")
		}
	}
}
func TestReadinessCapacityIsNotConnectivity(t *testing.T) {
	s := targetCheck{}
	if err := parseLinux(&s, "Linux x86_64 1 2147483648 1073741824"); err != nil {
		t.Fatal(err)
	}
	assessCaps(&s)
	if !s.Reachable || s.Ready || len(s.Gaps) != 4 {
		t.Fatal(s)
	}
}

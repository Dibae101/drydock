package rehearsal

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDockerPreflightNeverFallsBackToSharedDaemon(t *testing.T) {
	reg := DockerRegistration{Socket: "/run/user/1234/drydock-rehearsal/docker.sock", DaemonID: "engine-test-123"}
	req := Request{Image: "sha256:" + strings.Repeat("a", 64)}
	goodInfo := `{"ID":"engine-test-123","SecurityOptions":["name=seccomp,profile=builtin","name=rootless"],"Labels":["dev.drydock.role=rehearsal"],"MemoryLimit":true,"CPUCfsQuota":true,"PidsLimit":true}`
	goodImage := fmt.Sprintf(`{"Id":%q,"Config":{"Volumes":null}}`, req.Image)
	for _, tc := range []struct {
		name, socket, info, img string
		wantCalls               int
		ok                      bool
	}{
		{"valid", reg.Socket, goodInfo, goodImage, 2, true},
		{"default socket", "/var/run/docker.sock", goodInfo, goodImage, 0, false},
		{"wrong daemon", reg.Socket, strings.ReplaceAll(goodInfo, "engine-test-123", "shared-engine"), goodImage, 1, false},
		{"shared daemon", reg.Socket, strings.ReplaceAll(goodInfo, dedicatedRunnerLabel, "role=shared"), goodImage, 1, false},
		{"rootful", reg.Socket, strings.ReplaceAll(goodInfo, "name=rootless", "name=other"), goodImage, 1, false},
		{"no CPU limits", reg.Socket, strings.ReplaceAll(goodInfo, `"CPUCfsQuota":true`, `"CPUCfsQuota":false`), goodImage, 1, false},
		{"mismatched image", reg.Socket, goodInfo, strings.ReplaceAll(goodImage, req.Image, "sha256:"+strings.Repeat("b", 64)), 2, false},
		{"implicit volume", reg.Socket, goodInfo, strings.ReplaceAll(goodImage, `"Volumes":null`, `"Volumes":{"/data":{}}`), 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := reg
			cfg.Socket = tc.socket
			calls := 0
			ev, err := ProbeDocker(context.Background(), cfg, func(_ context.Context, argv []string) ([]byte, error) {
				calls++
				if len(argv) < 3 || argv[0] != "--host" || argv[1] != "unix://"+reg.Socket {
					t.Fatal("lost explicit daemon pin")
				}
				switch calls {
				case 1:
					if argv[2] != "info" {
						t.Fatal("expected read-only daemon inspection")
					}
					return []byte(tc.info), nil
				case 2:
					if !slices.Equal(argv[2:], []string{"image", "inspect", "--format", "{{json .}}", req.Image}) {
						t.Fatal("invalid image query")
					}
					return []byte(tc.img), nil
				default:
					t.Fatal("unexpected runtime call")
					return nil, nil
				}
			}, req)
			if calls != tc.wantCalls || (err == nil) != tc.ok || tc.ok && (!ev.Dedicated || !ev.Rootless || ev.ImageID != req.Image) {
				t.Fatalf("calls=%d evidence=%+v err=%v", calls, ev, err)
			}
		})
	}
}

func TestDockerRegistrationRejectsUnconfinedAndCustomExecutables(t *testing.T) {
	reg := DockerRegistration{Socket: "/run/user/1234/drydock-rehearsal/docker.sock", DaemonID: "engine-test-123"}
	for _, bad := range []DockerRegistration{
		{Socket: reg.Socket, DaemonID: reg.DaemonID, AppArmorProfile: "unconfined"},
		{Socket: reg.Socket, DaemonID: reg.DaemonID, AppArmorProfile: "name;anything"},
		{Socket: reg.Socket, DaemonID: reg.DaemonID, CLI: "/tmp/replacement-docker"},
	} {
		if ValidDockerRegistration(bad) {
			t.Fatal("invalid operator setting was accepted")
		}
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRehearsalHistoryRequiresVerifiedRealRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	a := strings.Repeat("a", 40)
	b := strings.Repeat("b", 40)
	verified := `{"baseline":"` + a + `","updated":"` + b + `","app_health":{"status":"ok","revision":"` + b + `"},"observed_at":"2026-12-21T03:31:45Z","jenkins_builds":[{"number":1,"result":"SUCCESS"},{"number":2,"result":"SUCCESS"}]}`
	if readRehearsalHistory(path) != nil {
		t.Fatal("missing evidence treated as a deployment")
	}
	if err := os.WriteFile(path, []byte(verified), 0600); err != nil {
		t.Fatal(err)
	}
	got := readRehearsalHistory(path)
	if got == nil || got.Revision != b || len(got.Builds) != 2 {
		t.Fatalf("verified rehearsal not retained: %#v", got)
	}
	for _, bad := range []string{`{"target":"aws"}`, strings.Replace(verified, "SUCCESS", "FAILURE", 1), strings.Replace(verified, `"revision":"`+b, `"revision":"`+a, 1)} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if readRehearsalHistory(path) != nil {
			t.Fatal("invalid evidence counted as a deployment")
		}
	}
}

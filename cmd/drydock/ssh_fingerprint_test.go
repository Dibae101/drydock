package main

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestPinnedSSHHostAcceptsOnlyExpectedPublicKey(t *testing.T) {
	fake := []byte("public test fixture, no private material")
	digest := sha256.Sum256(fake)
	expected := "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:])
	key := base64.StdEncoding.EncodeToString(fake)
	line, ok := pinnedSSHHostLine("untrusted-label ssh-ed25519 "+key, "[example.test]:2222", expected)
	if !ok || line != "[example.test]:2222 ssh-ed25519 "+key+"\n" {
		t.Fatal("matched key was not bound to the exact requested host and port")
	}
	for _, scan := range []string{"untrusted-label ssh-ed25519 ZmFrZQ==", "untrusted-label ssh-dss " + key, "untrusted-label ssh-ed25519 " + key + " extra"} {
		if _, ok := pinnedSSHHostLine(scan, "example.test", expected); ok {
			t.Fatal("unexpected key accepted")
		}
	}
	if _, ok := pinnedSSHHostLine("untrusted-label ssh-ed25519 "+key, "example.test", "SHA256:"+strings.Repeat("B", 43)); ok {
		t.Fatal("mismatched fingerprint accepted")
	}
}

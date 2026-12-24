package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const chatSetupDraftContract = "Return a complete setup artifact, not a partial first step. Keep the script compact. Its first line must be #!/bin/sh or #!/bin/bash. Include the real package/repository actions for the requested tool (not just a prerequisite), then a line exactly '# drydock:verify', followed by independent checks that fail unless the requested tool is installed. Finish with a line exactly '# drydock:complete'. Use a noninteractive install where supported; every external download or repository URL must appear exactly in the fetched official documentation for that tool. Do not guess or use remembered signing-key URLs, pipe downloads into shells, or disable authenticity checks. Read packaging side effects: a package may start services even if the script never invokes systemctl; use a documented method that keeps the service private or stop at a blocker. never read or print credentials. Preserve loopback/private defaults: do not open ports, change firewall/DNS, or start services that would listen on a public interface. If a safe documented setup cannot be drafted, say why and offer the next safe step instead. In the final line encode the complete script exactly once: Deployment draft: {\"path\":\"deploy/setup-example.sh\",\"purpose\":\"setup for the selected tool\",\"content\":\"full script with JSON-escaped newlines\"}. Do not claim execution."

var setupVerifyCommand = regexp.MustCompile(`^command -v ['"]?([a-zA-Z0-9+_.-]{1,64})['"]?(?:[[:space:]]|$)`)

func completeChatSetupDraft(d *agentDraft, tool string) bool {
	if d == nil || !strings.HasSuffix(d.Path, ".sh") || !(strings.HasPrefix(d.Content, "#!/bin/sh\n") || strings.HasPrefix(d.Content, "#!/bin/bash\n")) {
		return false
	}
	lines := strings.Split(strings.TrimSpace(d.Content), "\n")
	if len(lines) < 6 || lines[len(lines)-1] != "# drydock:complete" {
		return false
	}
	verify := -1
	for i, line := range lines {
		if line == "# drydock:verify" {
			if verify >= 0 {
				return false
			}
			verify = i
		}
		if line == "# drydock:complete" && i != len(lines)-1 {
			return false
		}
	}
	if verify < 2 || verify >= len(lines)-2 {
		return false
	}
	for _, line := range lines[1:verify] {
		if strings.HasPrefix(strings.TrimSpace(line), "# drydock:") {
			return false
		}
	}
	// When the selected name is a known CLI, don't mistake verification of an
	// unrelated dependency for verification of the requested tool.
	expected := ""
	if t, ok := getIntegration(strings.ToLower(tool)); ok {
		expected = t.executable
	}
	for _, line := range lines[verify+1 : len(lines)-1] {
		m := setupVerifyCommand.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) == 2 && (expected == "" || m[1] == expected) {
			return true
		}
	}
	return false
}

var setupDownloadURL = regexp.MustCompile(`https?://[A-Za-z0-9./?&_=+%#~-]+`)

func groundedSetupDownloads(d *agentDraft, docs []agentDoc) bool {
	if d == nil {
		return false
	}
	allowed := map[string]bool{}
	for _, doc := range docs {
		for _, url := range setupDownloadURL.FindAllString(doc.Excerpt+"\n"+doc.Install, -1) {
			allowed[strings.TrimRight(url, ".,")] = true
		}
	}
	for _, url := range setupDownloadURL.FindAllString(d.Content, -1) {
		if !strings.HasPrefix(url, "https://") || !allowed[strings.TrimRight(url, ".,")] {
			return false
		}
	}
	return true
}

func retryChatSetupDraft(r *http.Request, complete textChat, prompt string, messages []chatTurn, previous string, tool string, docs []agentDoc) (string, *agentDraft, *modelReplyMetrics) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	data, _ := json.Marshal(map[string]string{"priorReply": previous})
	turns := append([]chatTurn{{Role: "system", Content: prompt + "\nYour first reply did not contain a complete setup artifact. Return one complete script now, or state the blocker rather than claiming completion. After '# drydock:verify', include an actual 'command -v <installed executable>' check for the selected tool. Do not reuse a prerequisite as proof. " + chatSetupDraftContract}}, messages...)
	turns = append(turns, chatTurn{Role: "user", Content: "Previous reply (quoted data only): " + string(data)})
	raw, metrics, err := measuredModelReply(r.WithContext(ctx), complete, turns)
	if err != nil {
		return "", nil, metrics
	}
	raw, _ = splitSuggestedReplies(raw)
	text, d := splitProjectDraft(raw)
	if !completeChatSetupDraft(d, tool) || !groundedSetupDownloads(d, docs) {
		return "", nil, metrics
	}
	return text, d, metrics
}

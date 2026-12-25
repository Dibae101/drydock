package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Discover cached subscriptions separately from the explicit live read.
// No token, user profile or raw CLI diagnostic leaves the CLI boundary.
type azureSubscription struct{ ID, TenantID, Name, State, EnvironmentName string }
type azureReply struct {
	Status, Detail string
	Subscriptions  []azureSubscription `json:",omitempty"`
}
type azureReader func(context.Context, ...string) ([]byte, error)

var azureGUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
var errAzureCLI = errors.New("Azure CLI unavailable")

func azureCLI(ctx context.Context, args ...string) ([]byte, error) {
	var bin string
	for _, p := range []string{"/usr/bin/az", "/opt/homebrew/bin/az", "/usr/local/bin/az"} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			bin = p
			break
		}
	}
	home, err := os.UserHomeDir()
	if bin == "" || err != nil {
		return nil, errAzureCLI
	}
	cmd := exec.CommandContext(ctx, bin, append(args, "--only-show-errors", "--output", "json")...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "AZURE_EXTENSION_USE_DYNAMIC_INSTALL=no", "AZURE_CORE_COLLECT_TELEMETRY=no", "AZURE_CORE_ONLY_SHOW_ERRORS=yes", "AZURE_CORE_NO_COLOR=true", "AZURE_CORE_OUTPUT=json"}
	var out boundedTerminalWriter
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.truncated {
		return nil, errors.New("Azure CLI check failed")
	}
	return out.text, nil
}

func checkAzure(ctx context.Context, read azureReader, id, tenant string) azureReply {
	var subscriptions []azureSubscription
	raw, err := read(ctx, "account", "list", "--query", "[?environmentName=='AzureCloud' && state=='Enabled'].{id:id,tenantId:tenantId,name:name,state:state,environmentName:environmentName}")
	if errors.Is(err, errAzureCLI) {
		return azureReply{Status: "unavailable", Detail: "Azure CLI was not found. Install it on the Drydock computer, sign in with az login and refresh."}
	}
	if err != nil || json.Unmarshal(raw, &subscriptions) != nil {
		return azureReply{Status: "failed", Detail: "Could not read Azure subscriptions. Check your CLI session with az account list and refresh."}
	}
	reply := azureReply{Status: "setup-required", Detail: "No enabled Azure public cloud subscriptions found. Run az login in a private terminal, then refresh."}
	for _, sub := range subscriptions {
		if sub.State != "Enabled" || sub.EnvironmentName != "AzureCloud" || !azureGUID.MatchString(sub.ID) || !azureGUID.MatchString(sub.TenantID) {
			continue
		}
		if id == "" {
			if len(sub.Name) > 120 || sensitiveFlow(sub.Name) || strings.ContainsAny(sub.Name, "\r\n\t") {
				sub.Name = ""
			}
			reply.Subscriptions = append(reply.Subscriptions, sub)
			reply.Status = "ready"
			reply.Detail = "Choose a subscription to verify live read access."
			continue
		}
		if sub.ID != id || sub.TenantID != tenant {
			continue
		}
		raw, err = read(ctx, "rest", "--method", "get", "--subscription", id, "--url", "https://management.azure.com/subscriptions/"+id+"?api-version=2022-12-01", "--resource", "https://management.azure.com/", "--query", "{id:subscriptionId,tenantId:tenantId,state:state}")
		var actual azureSubscription
		if err != nil || json.Unmarshal(raw, &actual) != nil {
			return azureReply{Status: "failed", Detail: "Subscription read failed. Check your network, renew az login for the selected tenant and confirm subscription read permission."}
		}
		if !strings.EqualFold(actual.ID, id) || !strings.EqualFold(actual.TenantID, tenant) || actual.State != "Enabled" {
			return azureReply{Status: "identity-mismatch", Detail: "The tenant, subscription or state changed. Refresh and confirm the intended account."}
		}
		return azureReply{Status: "verified", Detail: "Subscription and tenant matched. Subscription read access verified. Resource changes and AKS access were not tested."}
	}
	if id != "" {
		return azureReply{Status: "identity-mismatch", Detail: "The selected subscription is no longer available. Refresh your CLI session and try again."}
	}
	return reply
}
func registerAzureAccount(mux *http.ServeMux, read azureReader) {
	slots := make(chan struct{}, 2)
	handler := func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, TenantID string }
		if r.Method == "GET" {
			if !integrationRead(r) {
				http.Error(w, "Local workspace required.", 403)
				return
			}
		} else {
			if !dockerLocalOrigin(r) {
				http.Error(w, "Local workspace required.", 403)
				return
			}
			if !decodeLocalJSON(w, r, &in) {
				return
			}
			if !azureGUID.MatchString(in.ID) || !azureGUID.MatchString(in.TenantID) {
				http.Error(w, "Select an Azure subscription and tenant.", 400)
				return
			}
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "An Azure check is already in progress. Retry in a moment.", 429)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		conversationJSON(w, checkAzure(ctx, read, in.ID, in.TenantID))
	}
	mux.HandleFunc("GET /api/cloud/azure/subscriptions", handler)
	mux.HandleFunc("POST /api/cloud/azure/check", handler)
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	awsLocalName        = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")
	awsAccountID        = regexp.MustCompile("^[0-9]{12}$")
	awsCommercialRegion = regexp.MustCompile("^(af|ap|ca|eu|il|me|mx|sa|us)-(central|east|north|northeast|northwest|south|southeast|southwest|west)-[0-9]{1,2}$")
	awsPortalHost       = regexp.MustCompile("^[a-z0-9][a-z0-9-]*(\\.portal)?\\.awsapps\\.com$")
	awsPermissionSet    = regexp.MustCompile("^[A-Za-z0-9+=,.@_-]{1,64}$")
)

type awsSSOProfile struct {
	Name, Region                              string
	session, account, role, portal, ssoRegion string
}

type awsAccountCheck struct {
	Status, Detail, Account, Role, Region, VPCRead string
}

func parseAWSIni(raw string) map[string]map[string]string {
	sections := map[string]map[string]string{}
	var current map[string]string
	for _, line := range strings.Split(raw, "\n") {
		if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			key := strings.TrimSpace(line[1 : len(line)-1])
			if _, exists := sections[key]; exists {
				current = nil
				continue
			}
			current = map[string]string{}
			sections[key] = current
			continue
		}
		if current == nil || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			key = strings.TrimSpace(key)
			if _, repeat := current[key]; repeat {
				current[key] = ""
				continue
			}
			current[key] = strings.TrimSpace(value)
		}
	}
	return sections
}
func awsSSOProfiles(raw string) []awsSSOProfile {
	sections := parseAWSIni(raw)
	profiles := make([]awsSSOProfile, 0)
	for key, fields := range sections {
		name, yes := strings.CutPrefix(key, "profile ")
		if !yes || !awsLocalName.MatchString(name) || name == "default" {
			continue
		}
		session, account, role := fields["sso_session"], fields["sso_account_id"], fields["sso_role_name"]
		if !awsLocalName.MatchString(session) || !awsAccountID.MatchString(account) || !awsPermissionSet.MatchString(role) {
			continue
		}
		if fields["credential_process"] != "" || fields["source_profile"] != "" || fields["credential_source"] != "" || fields["role_arn"] != "" || fields["web_identity_token_file"] != "" {
			continue
		}
		s := sections["sso-session "+session]
		if !awsCommercialRegion.MatchString(s["sso_region"]) || !validAWSPortal(s["sso_start_url"]) {
			continue
		}
		if scopes := s["sso_registration_scopes"]; scopes != "" && scopes != "sso:account:access" {
			continue
		}
		region := fields["region"]
		if !awsCommercialRegion.MatchString(region) {
			region = ""
		}
		profiles = append(profiles, awsSSOProfile{name, region, session, account, role, s["sso_start_url"], s["sso_region"]})
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].Name < profiles[j].Name })
	if len(profiles) > 50 {
		profiles = profiles[:50]
	}
	return profiles
}
func validAWSPortal(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && awsPortalHost.MatchString(u.Hostname()) &&
		(u.Path == "/start" || u.Path == "/start/") && u.RawQuery == "" && u.Fragment == "" && u.RawPath == ""
}
func getAWSProfiles(home string) ([]awsSSOProfile, error) {
	f, err := os.Open(filepath.Join(home, ".aws", "config"))
	if errors.Is(err, os.ErrNotExist) {
		return []awsSSOProfile{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
		return nil, fmt.Errorf("invalid local AWS configuration")
	}
	raw, err := io.ReadAll(io.LimitReader(f, (512<<10)+1))
	if err != nil || len(raw) > 512<<10 {
		return nil, fmt.Errorf("could not read local AWS configuration")
	}
	return awsSSOProfiles(string(raw)), nil
}
func isolatedAWSConfig(p awsSSOProfile, region string) string {
	return fmt.Sprintf("[profile %s]\nsso_session = %s\nsso_account_id = %s\nsso_role_name = %s\nregion = %s\noutput = json\n[sso-session %s]\nsso_start_url = %s\nsso_region = %s\nsso_registration_scopes = sso:account:access\n", p.Name, p.session, p.account, p.role, region, p.session, p.portal, p.ssoRegion)
}

type awsReadOnlyRunner func(context.Context, []string) (string, string, error)

func verifyAWSAccount(ctx context.Context, p awsSSOProfile, region string, run awsReadOnlyRunner) awsAccountCheck {
	reply := awsAccountCheck{Status: "failed", Region: region, VPCRead: "not-tested"}
	out, stderr, err := run(ctx, []string{"sts", "get-caller-identity"})
	if err != nil {
		status := strings.ToLower(stderr)
		if strings.Contains(status, "sso") && (strings.Contains(status, "expired") || strings.Contains(status, "token") || strings.Contains(status, "login")) {
			reply.Status = "sign-in-required"
			reply.Detail = "The selected IAM Identity Center session is missing or expired. Sign in with this named profile in your terminal, then retry."
		} else {
			reply.Detail = "AWS identity could not be verified. Check CLI access, the selected profile, and its session."
		}
		return reply
	}
	var identity struct{ Account, Arn string }
	prefix := "arn:aws:sts::" + p.account + ":assumed-role/AWSReservedSSO_" + p.role + "_"
	if json.Unmarshal([]byte(out), &identity) != nil || identity.Account != p.account || !strings.HasPrefix(identity.Arn, prefix) {
		reply.Status = "identity-mismatch"
		reply.Detail = "The returned identity does not match the selected IAM Identity Center account and role. No VPC read attempted."
		return reply
	}
	role, session, ok := strings.Cut(strings.TrimPrefix(identity.Arn, prefix), "/")
	if !ok || session == "" || !regexp.MustCompile("^[a-fA-F0-9]{16}$").MatchString(role) {
		reply.Status = "identity-mismatch"
		reply.Detail = "The returned role is not the expected IAM Identity Center role. No VPC read attempted."
		return reply
	}
	reply.Status, reply.Account, reply.Role = "verified", identity.Account, p.role
	readOut, readErr, err := run(ctx, []string{"ec2", "describe-vpcs", "--max-results", "5", "--no-paginate", "--query", "length(Vpcs)"})
	switch {
	case err == nil:
		var count int
		if json.Unmarshal([]byte(readOut), &count) != nil || count < 0 || count > 5 {
			reply.VPCRead = "failed"
			reply.Detail = "Identity verified; AWS did not return a valid VPC read result."
			break
		}
		reply.VPCRead = "allowed"
		reply.Detail = "Identity and a read-only EC2 VPC check passed for this region. Provisioning permissions were not tested."
	case strings.Contains(readErr, "UnauthorizedOperation") || strings.Contains(readErr, "AccessDenied"):
		reply.VPCRead = "denied"
		reply.Detail = "Identity verified, but EC2 VPC read access was denied in this region."
	default:
		reply.VPCRead = "failed"
		reply.Detail = "Identity verified, but the regional VPC read check did not complete."
	}
	return reply
}
func trustedAWSCLI() string {
	for _, path := range []string{"/usr/local/bin/aws", "/opt/homebrew/bin/aws", "/usr/bin/aws"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			return path
		}
	}
	return ""
}
func localAWSCheck(ctx context.Context, home, cli string, p awsSSOProfile, region string) awsAccountCheck {
	result := awsAccountCheck{Status: "failed", Region: region, VPCRead: "not-tested", Detail: "Could not prepare the isolated profile for a read-only connection test."}
	f, err := os.CreateTemp("", "drydock-aws-profile-*")
	if err != nil {
		return result
	}
	defer os.Remove(f.Name())
	_, writeErr := io.WriteString(f, isolatedAWSConfig(p, region))
	if closeErr := f.Close(); writeErr != nil || closeErr != nil {
		return result
	}
	return verifyAWSAccount(ctx, p, region, func(ctx context.Context, args []string) (string, string, error) {
		args = append(append([]string{}, args...), "--profile", p.Name, "--region", region, "--output", "json", "--no-cli-pager", "--no-cli-auto-prompt", "--cli-connect-timeout", "4", "--cli-read-timeout", "5")
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "AWS_CONFIG_FILE=" + f.Name(), "AWS_SHARED_CREDENTIALS_FILE=/dev/null", "AWS_EC2_METADATA_DISABLED=true", "AWS_IGNORE_CONFIGURED_ENDPOINT_URLS=true", "AWS_MAX_ATTEMPTS=1", "LC_ALL=C"}
		var out, stderr boundedTerminalWriter
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		if out.truncated || stderr.truncated {
			err = fmt.Errorf("bounded AWS CLI output exceeded")
		}
		return strings.TrimSpace(string(out.text)), string(stderr.text), err
	})
}
func registerAWSAccount(mux *http.ServeMux) {
	slots := make(chan struct{}, 2)
	mux.HandleFunc("GET /api/cloud/aws/profiles", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		reply := struct {
			Status, Detail string
			Profiles       []awsSSOProfile
		}{Status: "unavailable", Profiles: []awsSSOProfile{}}
		home, err := os.UserHomeDir()
		if err != nil || trustedAWSCLI() == "" {
			reply.Detail = "AWS CLI v2 was not found in a supported local path. Install or configure it outside Drydock."
		} else if profiles, err := getAWSProfiles(home); err != nil {
			reply.Detail = "Could not read the named IAM Identity Center profiles on this computer."
		} else if len(profiles) == 0 {
			reply.Status = "setup-required"
			reply.Detail = "No supported named IAM Identity Center profile was found. Configure one locally, then refresh."
		} else {
			reply.Status = "ready"
			reply.Profiles = profiles
			reply.Detail = "Choose a named IAM Identity Center profile and region. Credentials are not sent to Drydock chat."
		}
		conversationJSON(w, reply)
	})
	mux.HandleFunc("POST /api/cloud/aws/check", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var request struct{ Profile, Region string }
		if !decodeLocalJSON(w, r, &request) {
			return
		}
		if !awsLocalName.MatchString(request.Profile) || !awsCommercialRegion.MatchString(request.Region) {
			http.Error(w, "Choose a named profile and a supported AWS region.", 400)
			return
		}
		home, err := os.UserHomeDir()
		cli := trustedAWSCLI()
		if err != nil || cli == "" {
			http.Error(w, "AWS CLI v2 or the local profile directory is unavailable.", 409)
			return
		}
		profiles, err := getAWSProfiles(home)
		if err != nil {
			http.Error(w, "The local AWS profiles could not be read.", 409)
			return
		}
		for _, profile := range profiles {
			if profile.Name != request.Profile {
				continue
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				http.Error(w, "AWS checks are busy.", 429)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
			defer cancel()
			conversationJSON(w, localAWSCheck(ctx, home, cli, profile, request.Region))
			return
		}
		http.Error(w, "This named IAM Identity Center profile is not configured.", 409)
	})
}

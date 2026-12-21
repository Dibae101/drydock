package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const awsConfigFixture = `[profile drydock-dev]
sso_session = work-sso
sso_account_id = 123456789012
sso_role_name = DrydockRead
region = us-east-2
endpoint_url = https://ignored.invalid
[sso-session work-sso]
sso_start_url = https://d-work.awsapps.com/start
sso_region = us-east-2
sso_registration_scopes = sso:account:access
[profile ambiguous]
sso_session = work-sso
sso_account_id = 123456789012
sso_role_name = DrydockRead
credential_process = untrusted-process
[profile not-sso]
region = us-east-1
`

func TestAWSProfilesKeepOnlyIsolatedNamedSSO(t *testing.T) {
	items := awsSSOProfiles(awsConfigFixture)
	if len(items) != 1 || items[0].Name != "drydock-dev" {
		t.Fatalf("unexpected eligible profiles: %+v", items)
	}
	isolated := isolatedAWSConfig(items[0], "us-west-2")
	for _, forbidden := range []string{"ignored.invalid", "credential_process", "untrusted-process", "not-sso"} {
		if strings.Contains(isolated, forbidden) {
			t.Fatalf("unsafe profile field retained: %s", forbidden)
		}
	}
	if !strings.Contains(isolated, "region = us-west-2") {
		t.Fatal("explicit region not bound")
	}
	if validAWSPortal("https://d-work.awsapps.com.attacker.invalid/start") || validAWSPortal("https://user@d-work.awsapps.com/start") {
		t.Fatal("unsupported portal accepted")
	}
}

func TestAWSIdentityAndVPCPermissionsAreSeparate(t *testing.T) {
	profile := awsSSOProfiles(awsConfigFixture)[0]
	const match = `{"Account":"123456789012","Arn":"arn:aws:sts::123456789012:assumed-role/AWSReservedSSO_DrydockRead_abcdef9876543210/private-session-name"}`
	calls := 0
	result := verifyAWSAccount(context.Background(), profile, "us-east-2", func(_ context.Context, args []string) (string, string, error) {
		calls++
		if calls == 1 {
			return match, "", nil
		}
		if strings.Join(args, " ") != "ec2 describe-vpcs --max-results 5 --no-paginate --query length(Vpcs)" {
			t.Fatal(args)
		}
		return "", "UnauthorizedOperation", errors.New("denied")
	})
	if result.Status != "verified" || result.VPCRead != "denied" || result.Role != "DrydockRead" || calls != 2 {
		t.Fatal(result, calls)
	}
	calls = 0
	result = verifyAWSAccount(context.Background(), profile, "us-east-2", func(_ context.Context, args []string) (string, string, error) {
		calls++
		return strings.ReplaceAll(match, "123456789012", "000000000000"), "", nil
	})
	if result.Status != "identity-mismatch" || result.VPCRead != "not-tested" || calls != 1 {
		t.Fatal(result, calls)
	}
	result = verifyAWSAccount(context.Background(), profile, "us-east-2", func(_ context.Context, args []string) (string, string, error) {
		return "", "Error loading SSO Token: Token has expired", errors.New("expired")
	})
	if result.Status != "sign-in-required" || result.VPCRead != "not-tested" {
		t.Fatal(result)
	}
	result = verifyAWSAccount(context.Background(), profile, "us-east-2", func(_ context.Context, args []string) (string, string, error) {
		if args[0] == "sts" {
			return match, "", nil
		}
		return "2", "", nil
	})
	if result.Status != "verified" || result.VPCRead != "allowed" {
		t.Fatal(result)
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAzureCLIReadOnly(t *testing.T) {
	const id = "abcdef01-1111-2222-3333-444444444444"
	const tenant = "abcdef01-1111-2222-3333-555555555555"
	sub := azureSubscription{ID: id, TenantID: tenant, State: "Enabled", EnvironmentName: "AzureCloud", Name: "Staging"}
	other := sub
	other.EnvironmentName = "AzureUSGovernment"
	disabled := sub
	disabled.State = "Disabled"
	live := sub
	count := 0
	read := func(_ context.Context, args ...string) ([]byte, error) {
		switch args[0] {
		case "account":
			if args[1] != "list" {
				t.Fatal("unexpected CLI action")
			}
			return json.Marshal([]azureSubscription{sub, other, disabled})
		case "rest":
			count++
			if !strings.HasPrefix(strings.Join(args, " "), "rest --method get --subscription "+id+" --url https://management.azure.com/subscriptions/"+id+"?api-version=2022-12-01 --resource https://management.azure.com/ --query ") {
				t.Fatal("unexpected REST request", args)
			}
			return json.Marshal(live)
		}
		t.Fatal("unexpected operation")
		return nil, nil
	}
	ctx := context.Background()
	if r := checkAzure(ctx, read, "", ""); r.Status != "ready" || len(r.Subscriptions) != 1 || count != 0 {
		t.Fatalf("incorrect listing: %+v", r)
	}
	if r := checkAzure(ctx, read, id, id); r.Status != "identity-mismatch" || count != 0 {
		t.Fatal("accepted wrong tenant")
	}
	if r := checkAzure(ctx, read, id, tenant); r.Status != "verified" || count != 1 {
		t.Fatal("unverified identity", r)
	}
	live.TenantID = id
	if r := checkAzure(ctx, read, id, tenant); r.Status != "identity-mismatch" {
		t.Fatal("trusted cache over live identity")
	}
	live = sub
	live.State = "Disabled"
	if r := checkAzure(ctx, read, id, tenant); r.Status != "identity-mismatch" {
		t.Fatal("disabled subscription accepted")
	}
	secret := "fake-private-cli-output"
	r := checkAzure(ctx, func(context.Context, ...string) ([]byte, error) { return []byte(secret), errors.New(secret) }, "", "")
	if r.Status != "failed" || strings.Contains(r.Detail, secret) {
		t.Fatal("CLI error leakage")
	}
	mux := http.NewServeMux()
	registerAzureAccount(mux, read)
	for _, tc := range []struct{ method, url, body string }{
		{"GET", "/api/cloud/azure/subscriptions", ""},
		{"POST", "/api/cloud/azure/check", `{"ID":"invalid","TenantID":"invalid"}`},
	} {
		req := httptest.NewRequest(tc.method, "http://example.org"+tc.url, strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatal("external origin accepted", rec.Code)
		}
	}
}

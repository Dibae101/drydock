// Package changegate is the policy contract for a future trusted runner.
// This package does not execute commands, authorize an identity, or create evidence.
package changegate

import (
	"errors"
	"regexp"
	"time"
)

type Scope struct {
	Revision   string
	PlanDigest string
	TargetID   string
	Operation  string
}

type Check struct {
	Kind       string
	Scope      Scope
	Passed     bool
	LocalOnly  bool
	RecordedAt time.Time
}

type Approval struct {
	Scope      Scope
	ApprovedAt time.Time
	ExpiresAt  time.Time
}

var digest = regexp.MustCompile("^[a-f0-9]{64}$")
var id = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,95}$")

// Eligible checks already-authenticated evidence supplied by the coordinator.
// It is deliberately not exposed as a web endpoint and grants no runner capability.
func Eligible(now time.Time, scope Scope, validation, dryRun Check, approval Approval) error {
	if !digest.MatchString(scope.Revision) || !digest.MatchString(scope.PlanDigest) || !id.MatchString(scope.TargetID) {
		return errors.New("an exact source revision, plan digest and target are required")
	}
	switch scope.Operation {
	case "cloud.plan-apply", "host.configure", "compose.rehearse":
	default:
		return errors.New("operation is not registered")
	}
	if validation.Kind != "validate" || dryRun.Kind != "dry_run" || !validation.Passed || !dryRun.Passed ||
		!validation.LocalOnly || !dryRun.LocalOnly || validation.Scope != scope || dryRun.Scope != scope {
		return errors.New("passing local validation and dry-run evidence must match this exact plan")
	}
	if validation.RecordedAt.IsZero() || dryRun.RecordedAt.Before(validation.RecordedAt) ||
		now.Sub(validation.RecordedAt) > time.Hour || dryRun.RecordedAt.After(now) {
		return errors.New("local evidence is stale or out of order")
	}
	if approval.Scope != scope || approval.ApprovedAt.Before(dryRun.RecordedAt) ||
		approval.ApprovedAt.After(now) || !approval.ExpiresAt.After(now) ||
		approval.ExpiresAt.Sub(approval.ApprovedAt) > time.Hour {
		return errors.New("fresh approval after local checks must match the exact plan and target")
	}
	return nil
}

package changegate

import (
	"strings"
	"testing"
	"time"
)

func TestOrderedLocalEvidenceAndApproval(t *testing.T) {
	now := time.Unix(2000000000, 0)
	scope := Scope{strings.Repeat("a", 64), strings.Repeat("b", 64), "aws:test", "host.configure"}
	checked := Check{"validate", scope, true, true, now.Add(-3 * time.Minute)}
	dry := Check{"dry_run", scope, true, true, now.Add(-2 * time.Minute)}
	approval := Approval{scope, now.Add(-time.Minute), now.Add(time.Minute)}
	if err := Eligible(now, scope, checked, dry, approval); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*Scope, *Check, *Check, *Approval)
	}{
		{"failed dry run", func(_ *Scope, _ *Check, d *Check, _ *Approval) { d.Passed = false }},
		{"non-local dry run", func(_ *Scope, _ *Check, d *Check, _ *Approval) { d.LocalOnly = false }},
		{"approval before dry run", func(_ *Scope, _ *Check, d *Check, a *Approval) { a.ApprovedAt = d.RecordedAt.Add(-time.Second) }},
		{"expired approval", func(_ *Scope, _ *Check, _ *Check, a *Approval) { a.ExpiresAt = now }},
		{"changed target", func(s *Scope, _ *Check, _ *Check, _ *Approval) { s.TargetID = "azure:test" }},
		{"changed source", func(s *Scope, _ *Check, _ *Check, _ *Approval) { s.Revision = strings.Repeat("c", 64) }},
		{"changed plan", func(s *Scope, _ *Check, _ *Check, _ *Approval) { s.PlanDigest = strings.Repeat("c", 64) }},
		{"arbitrary shell", func(s *Scope, _ *Check, _ *Check, _ *Approval) { s.Operation = "shell" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, v, d, a := scope, checked, dry, approval
			c.change(&s, &v, &d, &a)
			if Eligible(now, s, v, d, a) == nil {
				t.Fatal("unsafe plan marked eligible")
			}
		})
	}
}

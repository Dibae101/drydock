package workflow

import (
	"drydock/internal/parcel"
	"testing"
)

func TestOfflineFixtureRepair(t *testing.T) {
	f, err := parcel.Load("broken")
	if err != nil {
		t.Fatal(err)
	}
	start := New(f)
	if _, err := start.ProposeDatabaseHost("db"); err == nil {
		t.Fatal("repair before checking was accepted")
	}
	failed, err := start.Check()
	if err != nil || failed.Stage != Failed || failed.Latest.Passed {
		t.Fatal("broken fixture accepted", failed, err)
	}
	wrong, err := failed.ProposeDatabaseHost("other")
	if err != nil {
		t.Fatal(err)
	}
	wrong, err = wrong.Check()
	if err != nil || wrong.Stage != Failed {
		t.Fatal("incorrect repair accepted", wrong, err)
	}
	fixed, err := failed.ProposeDatabaseHost("db")
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Stage != Proposed || fixed.Latest.Passed || fixed.Revision == failed.Revision {
		t.Fatal("proposal was treated as evidence or kept old revision")
	}
	verified, err := fixed.Check()
	if err != nil || verified.Stage != Verified || !verified.Latest.Passed || verified.Original.Passed {
		t.Fatal("repair or original evidence not verified", verified, err)
	}
	if failed.Original != verified.Original || f.DatabaseHost == "db" {
		t.Fatal("historical input/evidence was overwritten")
	}
	if _, err := fixed.Stop().Check(); err == nil {
		t.Fatal("stopped run resumed without authorization")
	}
}

func TestHealthyFixture(t *testing.T) {
	f, err := parcel.Load("healthy")
	if err != nil {
		t.Fatal(err)
	}
	run, err := New(f).Check()
	if err != nil || run.Stage != Verified {
		t.Fatal("healthy fixture failed", run, err)
	}
	f.Database = f.API
	if parcel.Verify(f).Passed {
		t.Fatal("duplicate service names accepted")
	}
}

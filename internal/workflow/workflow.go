// Package workflow defines the initial deterministic project-run transitions.
package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"drydock/internal/parcel"
)

const Version = 1

type Stage string

const (
	Planned  Stage = "planned"
	Failed   Stage = "failed"
	Proposed Stage = "repair_proposed"
	Verified Stage = "verified"
	Stopped  Stage = "stopped"
)

type Run struct {
	Version  int                `json:"version"`
	Stage    Stage              `json:"stage"`
	Revision string             `json:"revision"`
	Original parcel.Observation `json:"originalObservation"`
	Latest   parcel.Observation `json:"latestObservation"`
	fixture  parcel.Fixture
}

func revision(f parcel.Fixture) string {
	b, _ := json.Marshal(f)
	d := sha256.Sum256(b)
	return hex.EncodeToString(d[:])
}

func New(f parcel.Fixture) Run {
	return Run{Version: Version, Stage: Planned, Revision: revision(f), fixture: f}
}

func (r Run) Check() (Run, error) {
	if r.Stage != Planned && r.Stage != Proposed {
		return r, fmt.Errorf("cannot verify from %s", r.Stage)
	}
	r.Latest = parcel.Verify(r.fixture)
	if r.Stage == Planned {
		r.Original = r.Latest
	}
	if r.Latest.Passed {
		r.Stage = Verified
	} else {
		r.Stage = Failed
	}
	return r, nil
}

// ProposeDatabaseHost is restricted to a single field in the bundled fixture.
func (r Run) ProposeDatabaseHost(host string) (Run, error) {
	if r.Stage != Failed || host == "" || host == r.fixture.DatabaseHost {
		return r, errors.New("repair requires a failed check and a changed database host")
	}
	r.fixture.DatabaseHost = host
	r.Revision = revision(r.fixture)
	r.Stage = Proposed
	r.Latest = parcel.Observation{}
	return r, nil
}

func (r Run) Stop() Run {
	if r.Stage != Verified {
		r.Stage = Stopped
	}
	return r
}

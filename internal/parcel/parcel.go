// Package parcel independently checks the synthetic, offline Parcel descriptor.
package parcel

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed fixtures/*.json
var fixtures embed.FS

type Fixture struct {
	Frontend     string `json:"frontend"`
	API          string `json:"api"`
	Database     string `json:"database"`
	DatabaseHost string `json:"databaseHost"`
}

type Observation struct {
	Check  string `json:"check"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

func Load(name string) (Fixture, error) {
	var f Fixture
	if name != "healthy" && name != "broken" {
		return f, fmt.Errorf("unknown bundled fixture: %q", name)
	}
	b, err := fixtures.ReadFile("fixtures/" + name + ".json")
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(b, &f)
}

func Verify(f Fixture) Observation {
	const check = "parcel.database-service-reference"
	if f.Frontend == "" || f.API == "" || f.Database == "" ||
		f.Frontend == f.API || f.Frontend == f.Database || f.API == f.Database {
		return Observation{check, false, "expected three distinct named services"}
	}
	if f.DatabaseHost != f.Database {
		return Observation{check, false, fmt.Sprintf("configured database host %q does not match service %q", f.DatabaseHost, f.Database)}
	}
	return Observation{check, true, "configured database host matches the declared service (static fixture only)"}
}

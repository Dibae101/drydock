package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"
)

type savedRehearsal struct {
	Baseline string                            `json:"baseline"`
	Updated  string                            `json:"updated"`
	Health   struct{ Status, Revision string } `json:"app_health"`
	Observed time.Time                         `json:"observed_at"`
	Builds   []struct {
		Number int    `json:"number"`
		Result string `json:"result"`
	} `json:"jenkins_builds"`
}
type rehearsalSummary struct {
	Baseline, Revision string
	VerifiedAt         time.Time
	Builds             []int
}

func readRehearsalHistory(path string) *rehearsalSummary {
	i, e := os.Lstat(path)
	if e != nil || !i.Mode().IsRegular() || i.Mode().Perm()&0077 != 0 || i.Size() > 4096 {
		return nil
	}
	f, e := os.Open(path)
	if e != nil {
		return nil
	}
	defer f.Close()
	var row savedRehearsal
	d := json.NewDecoder(io.LimitReader(f, 4097))
	if d.Decode(&row) != nil || d.Decode(new(any)) != io.EOF || row.Observed.IsZero() || row.Baseline == row.Updated ||
		!fullLocalRevision.MatchString(row.Baseline) || !fullLocalRevision.MatchString(row.Updated) ||
		row.Health.Status != "ok" || row.Health.Revision != row.Updated || len(row.Builds) != 2 {
		return nil
	}
	builds := make([]int, 0, 2)
	for _, b := range row.Builds {
		if b.Number < 1 || b.Result != "SUCCESS" || len(builds) > 0 && b.Number <= builds[0] {
			return nil
		}
		builds = append(builds, b.Number)
	}
	return &rehearsalSummary{Baseline: row.Baseline, Revision: row.Updated, VerifiedAt: row.Observed, Builds: builds}
}
func registerRehearsalHistory(mux *http.ServeMux, path string) {
	mux.HandleFunc("GET /api/workspace/rehearsal", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Open the local workspace.", 403)
			return
		}
		conversationJSON(w, readRehearsalHistory(path))
	})
}

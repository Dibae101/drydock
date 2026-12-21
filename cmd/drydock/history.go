package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type savedRun struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	Result    demoResult `json:"result"`
}

func saveRun(dir string, result demoResult) (savedRun, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return savedRun{}, err
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return savedRun{}, err
	}
	now := time.Now().UTC()
	run := savedRun{now.Format("20060102T150405.000000000Z") + "-" + hex.EncodeToString(nonce[:]), now, result}
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return savedRun{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = json.NewEncoder(f).Encode(run); err != nil {
		return savedRun{}, err
	}
	if err = f.Sync(); err != nil {
		return savedRun{}, err
	}
	if err = f.Close(); err != nil {
		return savedRun{}, err
	}
	if err = os.Link(f.Name(), filepath.Join(dir, run.ID+".json")); err != nil {
		return savedRun{}, err
	}
	return run, nil
}

func recentRuns(dir string) ([]savedRun, error) {
	runs := make([]savedRun, 0)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return runs, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	for _, e := range entries {
		if len(runs) == 20 {
			break
		}
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var v savedRun
		err = json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&v)
		f.Close()
		if err != nil || v.ID+".json" != e.Name() || v.Result.Mode != "offline-static-fixture" {
			continue
		}
		runs = append(runs, v)
	}
	return runs, nil
}

func registerHistory(mux *http.ServeMux, dir string) {
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		rows, err := recentRuns(dir)
		if err != nil {
			http.Error(w, "run history unavailable", 500)
			return
		}
		jsonReply(w, rows)
	})
	mux.HandleFunc("POST /api/runs", func(w http.ResponseWriter, r *http.Request) {
		// No arbitrary instructions or project paths; this endpoint runs only the bundled fixture.
		if r.Header.Get("Content-Type") != "application/json" || r.ContentLength != 2 ||
			(r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
			http.Error(w, "expected a same-origin empty JSON request", 400)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2))
		if err != nil || string(body) != "{}" {
			http.Error(w, "expected empty JSON", 400)
			return
		}
		result, err := fixtureResult()
		if err != nil {
			http.Error(w, "fixture check failed", 500)
			return
		}
		row, err := saveRun(dir, result)
		if err != nil {
			http.Error(w, "could not save evidence", 500)
			return
		}
		jsonReply(w, row)
	})
}

func jsonReply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

type activityEntry struct {
	At      time.Time `json:"at"`
	Status  string    `json:"status"`
	Message string    `json:"message"`
}

func activityHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows := make([]activityEntry, 0)
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			jsonReply(w, rows)
			return
		}
		if err != nil {
			http.Error(w, "activity unavailable", 500)
			return
		}
		defer f.Close()
		// Only this project-owned, curated feed is served; no arbitrary paths or command logs.
		scanner := bufio.NewScanner(io.LimitReader(f, 256<<10))
		for scanner.Scan() {
			var entry activityEntry
			if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.At.IsZero() || len(entry.Message) == 0 || len(entry.Message) > 500 || secretPattern.MatchString(entry.Message) {
				continue
			}
			switch entry.Status {
			case "done", "working", "queued", "blocked":
			default:
				continue
			}
			if len(rows) == 80 {
				copy(rows, rows[1:])
				rows = rows[:79]
			}
			rows = append(rows, entry)
		}
		if err := scanner.Err(); err != nil {
			http.Error(w, "activity unavailable", 500)
			return
		}
		jsonReply(w, rows)
	}
}

package main

import (
	"net/http"
	"time"
)

func logServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/activity", activityHandler(".drydock/activity.jsonl"))
	for route, asset := range map[string]string{"/{$}": "activity.html", "/activity.css": "activity.css", "/activity.js": "activity.js"} {
		b, err := assets.ReadFile("web/" + asset)
		if err != nil {
			return err
		}
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			contentType := "text/html; charset=utf-8"
			if asset == "activity.css" {
				contentType = "text/css; charset=utf-8"
			}
			if asset == "activity.js" {
				contentType = "text/javascript; charset=utf-8"
			}
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(b)
		})
	}
	s := http.Server{Addr: "127.0.0.1:8001", Handler: mux, ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	return s.ListenAndServe()
}

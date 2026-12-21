package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"runtime"
	"time"
)

//go:embed web/*
var assets embed.FS

func webHandler(historyDir string) http.Handler {
	ui, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	registerHistory(mux, historyDir)
	registerTargets(mux)
	registerSSHProfileSave(mux, saveSSHProfileFromWorkspace)
	registerAWSAccount(mux)
	registerTerminal(mux, executeBoundTargetCommand)
	serveIntegrations(mux)
	registerIntegrationInstaller(mux, integrationInstallDeps{resolve: boundDockerTarget, remote: dockerSSH, rehearse: rehearseIntegrationPackage})
	registerDockerPreflight(mux, readDockerPreflight)
	registerDockerInstall(mux, dockerInstallDeps{resolve: boundDockerTarget, remote: dockerSSH, rehearse: localDockerRehearsal, install: dockerSSHInstall})
	registerWorkspace(mux, historyDir)
	registerRehearsalHistory(mux, ".drydock/rehearsals/jenkins-rehearsal-evidence.json")
	complete := museCompletion(fixedClient(museDeadline))
	registerConversation(mux, complete, fixedClient(7*time.Second))
	registerCloudSetup(mux, complete)
	registerTroubleshooting(mux, complete)
	mux.HandleFunc("GET /api/workspace/platform", func(w http.ResponseWriter, r *http.Request) {
		conversationJSON(w, struct{ OS string }{OS: runtime.GOOS})
	})
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) {
		result, err := fixtureResult()
		if err != nil {
			http.Error(w, "fixture check failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Print(err)
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func serve() error {
	const addr = "127.0.0.1:8765"
	log.Printf("Drydock preview: http://%s", addr)
	srv := http.Server{Addr: addr, Handler: webHandler(".drydock/runs"), ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: museDeadline + 8*time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	return srv.ListenAndServe()
}

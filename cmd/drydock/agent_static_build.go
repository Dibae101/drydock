package main

import (
	"io"
	"net/http"
	"time"

	"drydock/internal/sourcebuild"
)

const staticArchiveLimit = 16 << 20

type agentStaticBuildRequest struct{ Repo, Revision string }

func registerAgentStaticBuild(mux *http.ServeMux, evidence *agentEvidenceStore, client *http.Client) {
	slots := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/agent/static-build/inspect", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return
		}
		var in agentStaticBuildRequest
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		repo, ok := parsePublicRepo("https://github.com/" + in.Repo)
		if !ok || repo != in.Repo || !reviewRevision.MatchString(in.Revision) {
			http.Error(w, "Choose a reviewed GitHub revision.", 400)
			return
		}
		pinned := evidence.get(repo, in.Revision)
		reviewedIndex := false
		for _, item := range pinned {
			if item.Path == "index.html" {
				reviewedIndex = true
				break
			}
		}
		if !reviewedIndex {
			http.Error(w, "Review the root index.html at this exact revision first.", 409)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "A static build-input check is already running.", 429)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(25 * time.Second))
		// Repo and revision were validated independent of the model. The fixed HTTPS
		// host is anonymous, with no redirects, credentials or model-supplied URL.
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://codeload.github.com/"+repo+"/zip/"+in.Revision, nil)
		if err != nil {
			http.Error(w, "Could not read this exact archive.", 400)
			return
		}
		req.Header.Set("Accept", "application/zip")
		res, err := client.Do(req)
		if err != nil {
			http.Error(w, "The exact GitHub source archive could not be read.", 502)
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || res.ContentLength > staticArchiveLimit {
			http.Error(w, "The public archive is unavailable or too large.", 422)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, staticArchiveLimit+1))
		if err != nil || len(raw) > staticArchiveLimit {
			http.Error(w, "The public archive could not be read within its size limit.", 422)
			return
		}
		result, err := sourcebuild.AssembleStaticArchive(raw, in.Revision)
		if err != nil {
			http.Error(w, "The source needs review or a different builder: "+err.Error(), 422)
			return
		}
		conversationJSON(w, struct {
			Revision, Digest string
			Files            []string
		}{result.Revision, result.Digest, result.Files})
	})
}

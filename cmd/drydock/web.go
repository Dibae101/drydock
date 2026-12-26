package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

//go:embed web/*
var assets embed.FS

var desktopSecret = os.Getenv("DRYDOCK_DESKTOP_SESSION")
var desktopVersion = "dev"

// The browser preview can move when another Drydock already uses its port.
var previewPort = func() string {
	n, err := strconv.Atoi(os.Getenv("DRYDOCK_PORT"))
	if err != nil || n < 1024 || n > 65535 || n == 8766 {
		return "8765"
	}
	return strconv.Itoa(n)
}()

func workspaceLoopback(host string) bool {
	if desktopSecret != "" {
		return host == "127.0.0.1:8766"
	}
	return host == "127.0.0.1:"+previewPort || host == "localhost:"+previewPort
}

func webHandler(historyDir string) http.Handler {
	ui, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	registerHistory(mux, historyDir)
	activity := activityHandler(filepath.Join(filepath.Dir(historyDir), "activity.jsonl"))
	mux.HandleFunc("GET /api/activity", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		activity(w, r)
	})
	registerDesktopUpdate(mux, fixedClient(6*time.Second))
	registerDesktopBuild(mux, desktopVersion, localDesktopVersion, runningBuildID)
	registerStaticPreview(mux, fixedClient(18*time.Second))
	registerTargets(mux)
	registerSSHProfileSave(mux, saveSSHProfileFromWorkspace)
	registerSSHProfileForget(mux)
	registerSSHServers(mux)
	registerAWSAccount(mux)
	registerAWSDeploy(mux)
	registerAzureAccount(mux, azureCLI)
	registerTerminal(mux, executeBoundTargetCommand)
	registerJenkinsRelease(mux, validateRegisteredRelease, executeBoundTargetCommand)
	serveIntegrations(mux)
	registerIntegrationInstaller(mux, integrationInstallDeps{resolve: boundDockerTarget, resolveScoped: boundPackageTarget, remote: dockerSSH, rehearse: rehearseIntegrationPackage})
	registerDockerPreflight(mux, readDockerPreflight)
	registerDockerInstall(mux, dockerInstallDeps{resolve: boundDockerTarget, remote: dockerSSH, rehearse: localDockerRehearsal, install: dockerSSHInstall})
	registerWorkspace(mux, historyDir)
	registerRehearsalHistory(mux, ".drydock/rehearsals/jenkins-rehearsal-evidence.json")
	models := &modelConnection{}
	modelClient := fixedClient(modelReplyMax)
	var legacyConversation textChat
	if desktopSecret == "" {
		legacyConversation = museCompletion(modelClient)
	}
	if desktopSecret != "" {
		// A gateway token given at launch is a choice already made. The window
		// checks it once and shows the result.
		if token, err := museToken(); err == nil {
			models.active = &modelProvider{name: "compatible", model: "muse-spark-1.3", endpoint: museGatewayURL, token: token}
		}
	}
	complete := models.completion(legacyConversation, modelClient, desktopSecret != "")
	registerModelProviders(mux, models, desktopSecret != "", fixedClient(modelTestDeadline))
	sourceEvidence := &agentEvidenceStore{docsClient: fixedClient(5 * time.Second)}
	registerDeploymentStage(mux, sourceEvidence, boundDockerTarget, executeBoundTargetCommand)
	registerChatScripts(mux, boundPackageTarget, executeBoundTargetCommand)
	registerConversation(mux, complete, fixedClient(7*time.Second), sourceEvidence)
	registerAgentStaticBuild(mux, sourceEvidence, fixedClient(18*time.Second))
	registerAgentRunnerCheck(mux, loadAgentRunner, executeBoundTargetCommand)
	releaseGate := &agentServiceGate{}
	builder, buildBook := defaultAgentBuilder(), newAgentBuildBook()
	registerAgentBuild(mux, buildBook, agentBatchSource(sourceEvidence), builder)
	lookupImage := func(in agentBatchRequest) (string, error) { return buildBook.image(in, builder.resolve) }
	registerAgentBatch(mux, agentBatchSource(sourceEvidence), loadAgentRunner, lookupImage, executeBoundTargetCommand, releaseGate.record)
	registerAgentServiceRelease(mux, releaseGate, agentBatchSource(sourceEvidence), lookupImage, resolvePrivateService, applyPrivateService)
	registerWorkflows(mux, filepath.Join(filepath.Dir(historyDir), "projects"), complete, sourceEvidence)
	registerAgentPlanner(mux, complete, fixedClient(6*time.Second), sourceEvidence, verifyAgentTarget)
	checkClient := fixedClient(modelTestDeadline)
	var checkGateway textChat
	if desktopSecret == "" {
		checkGateway = museCompletion(checkClient)
	}
	registerModelCheck(mux, func() modelCheckTarget { return models.checkTarget(checkGateway, checkClient) })
	registerDatabaseCredentials(mux, desktopSecret != "", databaseCredentialTTL)
	registerConnectors(mux, desktopSecret != "", databaseCredentialTTL, fixedClient(8*time.Second), complete)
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
		if desktopSecret != "" && (!workspaceLoopback(r.Host) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Drydock-Desktop")), []byte(desktopSecret)) != 1) {
			http.Error(w, "Open this workspace in Drydock Desktop.", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if desktopSecret != "" {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func serve() error {
	addr := "127.0.0.1:" + previewPort
	if desktopSecret != "" {
		if len(desktopSecret) != 64 {
			return fmt.Errorf("invalid desktop session")
		}
		addr = "127.0.0.1:8766"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	if desktopVersion == "dev" {
		runningBuildID = executableBuildID()
	}
	// Finish initialising the embedded workspace before notifying Electron.
	// The first reload must not race handler and adapter registration.
	handler := webHandler(".drydock/runs")
	if desktopSecret != "" {
		fmt.Fprintln(os.Stdout, "DRYDOCK_DESKTOP_READY")
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	}
	log.Printf("Drydock preview: http://%s", addr)
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: modelReplyMax + 20*time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	return srv.Serve(listener)
}

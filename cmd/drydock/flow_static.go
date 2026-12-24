package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// The local delivery adapter is intentionally limited to the same inactive
// HTML/CSS assets as staticPage. Rehearsal and release serve identical bytes.
func (w *flowWork) localStatic(ctx context.Context) flowOutcome {
	if w.Config.Monitor || w.Config.Logs {
		return flowBlocked("Local static previews do not publish metrics or logs. Choose a registered target or disable observation tasks.")
	}
	if w.Config.CI == "jenkins" || w.Config.Job != "" {
		return flowBlocked("Jenkins builds require a registered SSH builder. Choose the local static adapter in settings for this computer.")
	}
	if w.Config.Health != "" && w.Config.Health != "/" || len(w.Config.Bindings) > 0 {
		return flowBlocked("The private static preview supports a root health check and no environment bindings.")
	}
	prefix := ""
	if w.Config.Component != "" && w.Config.Component != "." {
		prefix = w.Config.Component + "/"
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, f := range w.Files {
		if !strings.HasPrefix(f.Path, prefix) || f.Size > 8<<20 {
			continue
		}
		name := strings.TrimPrefix(f.Path, prefix)
		if flowSensitiveName.MatchString(name) {
			continue
		}
		data, err := readFlow(w.project.dir, "source/"+w.Snapshot+"/tree/"+w.SourcePrefix+f.Path, 8<<20)
		if err != nil || digestString(string(data)) != f.Hash {
			return flowBlocked(errChanged.Error())
		}
		dst, err := archive.Create("site/" + name)
		if err != nil {
			return flowBlocked("Cannot package local assets.")
		}
		if _, err = dst.Write(data); err != nil {
			return flowBlocked("Cannot write local asset.")
		}
	}
	if archive.Close() != nil || buf.Len() > staticPreviewMax {
		return flowBlocked("Static archive exceeds local limits.")
	}
	files, err := staticArchiveFiles(buf.Bytes())
	if err != nil {
		return flowBlocked(err.Error())
	}
	hash := "sha256:" + digestString(buf.String())
	if w.step == "build" {
		w.log("command", "", "Assemble static archive · "+w.Config.Component)
		if writeFlow(w.project.dir, "runs/"+w.Run+"/site.zip", buf.Bytes()) != nil {
			return flowBlocked("Could not save site.zip.")
		}
		return flowOutcome{state: "verified", detail: "Packaged static site · " + hash, image: hash}
	}
	if hash != w.Image {
		return flowBlocked("The packaged site changed. Rebuild before continuing.")
	}
	if w.step == "release" && w.ticket == nil {
		return flowApproval("Open a private preview", "Serve the rehearsed site on a random loopback port for 20 minutes. Scripts stay disabled. Only this computer has access.\n"+hash, flowTicket{}, time.Now().Add(5*time.Minute))
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return flowBlocked("Unable to open a private loopback port.")
	}
	host := ln.Addr().String()
	route := "/drydock-static-preview/" + flowID() + flowID()[:8] + "/"
	srv := &http.Server{Handler: staticPage(files, host, route), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	keep := false
	defer func() {
		if !keep {
			_ = srv.Close()
			_ = ln.Close()
		}
	}()
	w.log("command", "", "GET / · compare response with packaged index.html")
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+host+route, nil)
	res, err := fixedClient(3 * time.Second).Do(req)
	if err != nil {
		return flowBlocked("Loopback health check failed. Candidate stopped.")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || !bytes.Equal(b, files["index.html"]) {
		return flowBlocked("Site verification failed. Candidate stopped.")
	}
	if w.step == "rehearsal" {
		if srv.Close() != nil {
			return flowUnknown("Rehearsal cleanup failed.")
		}
		return flowDone("HTTP 200 matched index.html. Rehearsal stopped.")
	}
	p := w.project
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil || p.Status != "running" {
		return flowBlocked("Preview cancelled.")
	}
	p.stopPreview()
	p.Preview = req.URL.String()
	p.preview = &staticRun{server: srv, timer: time.AfterFunc(staticPreviewTTL, func() {
		p.Lock()
		defer p.Unlock()
		if p.preview != nil && p.preview.server == srv {
			p.stopPreview()
			p.event("notice", "release", "", "Private preview expired.")
			_ = p.save()
		}
	})}
	keep = true
	return flowDone("Private preview verified · HTTP 200 · expires in 20 minutes.")
}
func (p *flowProject) stopPreview() {
	if p.preview != nil {
		p.preview.timer.Stop()
		_ = p.preview.server.Close()
		p.preview = nil
	}
	if p.Preview != "" && p.statusOf("release") == "verified" && p.Target != nil && p.Target.Target == "local" {
		p.step("release", "planned", "The preview is offline. Review to serve the site again.")
		if p.Status == "complete" {
			p.Status = "planning"
		}
	}
	p.Preview = ""
}

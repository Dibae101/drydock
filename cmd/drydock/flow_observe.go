package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Only operator registrations can set endpoints and method names. Existing
// registrations without Actions remain strictly read-only.
type flowBridge struct {
	Project, Profile, Tool, Endpoint, Service string
	Actions                                   []flowActionBinding `json:",omitempty"`
}

var errFlowBridge = errors.New("No matching private read-only MCP bridge. Check workflow-connectors.json.")

func flowBridges(root, project, profile string) []flowBridge {
	file := filepath.Join(filepath.Dir(root), "workflow-connectors.json")
	st, e := os.Lstat(file)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 16384 {
		return nil
	}
	b, e := os.ReadFile(file)
	var entries []flowBridge
	if e != nil || json.Unmarshal(b, &entries) != nil {
		return nil
	}
	var matches []flowBridge
	seen := map[string]bool{}
	for _, v := range entries {
		if v.Project != project || v.Profile != profile {
			continue
		}
		u, e := url.Parse(v.Endpoint)
		if seen[v.Tool] || !flowIdentifier.MatchString(v.Tool) || e != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || !registeredServiceName.MatchString(v.Service) || !validFlowActions(v.Actions) {
			return nil
		}
		seen[v.Tool] = true
		matches = append(matches, v)
	}
	return matches
}
func (w *flowWork) bridge(tool string) (flowBridge, error) {
	for _, v := range flowBridges(w.project.server.root, w.ID, flowProfileName(w.Target)) {
		if v.Tool == tool {
			return v, nil
		}
	}
	return flowBridge{}, errFlowBridge
}

type flowObservation struct {
	Service, Revision, Image string
	At                       time.Time
	Healthy                  bool
	Count                    int
}

func (w *flowWork) callMCP(ctx context.Context, reg flowBridge, name string, args flowMap, readOnly bool, result any) error {
	failure := errors.New("MCP bridge did not confirm the requested operation.")
	const protocol = "2025-06-18"
	timeout := 6 * time.Second
	if !readOnly {
		timeout = 10 * time.Minute
	}
	client := fixedClient(timeout)
	session := ""
	call := func(method string, id int, params flowMap, out any) error {
		envelope := flowMap{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			envelope["id"] = id
		}
		req, e := http.NewRequestWithContext(ctx, "POST", reg.Endpoint, bytes.NewReader(prettyFlow(envelope)))
		if e != nil {
			return failure
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if id != 1 {
			req.Header.Set("MCP-Protocol-Version", protocol)
		}
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		res, e := client.Do(req)
		if e != nil {
			return failure
		}
		defer res.Body.Close()
		if id == 0 && res.StatusCode == 202 {
			return nil
		}
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
			return failure
		}
		if id == 1 {
			session = res.Header.Get("Mcp-Session-Id")
		}
		var raw struct {
			JSONRPC       string
			ID            int
			Result, Error json.RawMessage
		}
		data, e := io.ReadAll(io.LimitReader(res.Body, 65537))
		if e != nil || len(data) > 65536 || json.Unmarshal(data, &raw) != nil || raw.JSONRPC != "2.0" || raw.ID != id || raw.Error != nil || json.Unmarshal(raw.Result, out) != nil {
			return failure
		}
		return nil
	}
	var hello struct {
		ProtocolVersion string
		Capabilities    struct{ Tools json.RawMessage }
	}
	if call("initialize", 1, flowMap{"protocolVersion": protocol, "capabilities": flowMap{}, "clientInfo": flowMap{"name": "drydock", "version": "1"}}, &hello) != nil || hello.ProtocolVersion != protocol || hello.Capabilities.Tools == nil {
		return failure
	}
	if call("notifications/initialized", 0, flowMap{}, nil) != nil {
		return failure
	}
	var catalog struct {
		Tools []struct {
			Name        string
			Annotations struct{ ReadOnlyHint bool }
		}
	}
	if call("tools/list", 2, flowMap{}, &catalog) != nil {
		return failure
	}
	for _, tool := range catalog.Tools {
		if tool.Name != name || readOnly && !tool.Annotations.ReadOnlyHint {
			continue
		}
		var value struct {
			IsError           bool
			StructuredContent json.RawMessage
		}
		w.log("command", reg.Tool, "MCP · "+name+" · "+reg.Service)
		if call("tools/call", 3, flowMap{"name": name, "arguments": args}, &value) != nil || value.IsError || json.Unmarshal(value.StructuredContent, result) != nil {
			return failure
		}
		return nil
	}
	return failure
}
func (w *flowWork) readMCP(ctx context.Context, reg flowBridge) (flowObservation, error) {
	var observation flowObservation
	failure := errors.New("MCP bridge returned no matching observation.")
	if w.callMCP(ctx, reg, "drydock_"+reg.Tool+"_status", flowMap{"service": reg.Service, "revision": w.Revision, "image": w.Image}, true, &observation) == nil {
		age := time.Since(observation.At)
		if observation.Service != reg.Service || age < 0 || age > 5*time.Minute || observation.Revision != w.Revision || observation.Image != w.Image {
			return observation, failure
		}
		return observation, nil
	}
	return observation, failure
}
func (w *flowWork) observe(ctx context.Context) flowOutcome {
	tool := "prometheus"
	if w.step == "logs" {
		tool = "loki"
	}
	bridge, e := w.bridge(tool)
	if e != nil {
		return flowBlocked(fmt.Sprintf("%s · %s", tool, e))
	}
	obs, e := w.readMCP(ctx, bridge)
	if e != nil {
		return flowBlocked(e.Error())
	}
	if obs.Count < 1 || !obs.Healthy {
		return flowBlocked(tool + " did not confirm fresh, healthy service evidence. Check the data source.")
	}
	return flowDone(bridge.Service + " · " + strconv.Itoa(obs.Count) + " matching " + tool + " observations · " + obs.At.Format(time.RFC3339))
}

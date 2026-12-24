package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *flowServer) upload(w http.ResponseWriter, r *http.Request) {
	if !dockerLocalOrigin(r) || r.Header.Get("X-Drydock-Conversation") != "1" {
		http.Error(w, "Local workspace required.", 403)
		return
	}
	q := r.URL.Query()
	p, err := s.project(q.Get("id"))
	if err != nil {
		flowFail(w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxProjectZIP))
	if err != nil || len(data) == 0 {
		http.Error(w, "Choose a nonempty file up to 16 MiB.", 413)
		return
	}
	name := q.Get("name")
	if len(name) > 160 || name == "" || name != path.Base(name) || !flowValidPath(name) || strings.ContainsAny(name, "\n\r\t") || secretPattern.MatchString(name) {
		flowFail(w, fs.ErrInvalid)
		return
	}
	p.Lock()
	defer p.Unlock()
	if q.Get("version") != strconv.Itoa(p.Version) {
		err = errChanged
	} else if p.Active != "" {
		err = errFlowBusy
	} else if q.Get("kind") == "source" {
		err = p.importSource(data, "", digestString(string(data)), name, q.Get("share") == "1")
	} else {
		err = p.addReference(r.Context(), name, data, q.Get("share") == "1")
	}
	if err != nil {
		flowFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(p.snapshot())
}
func (p *flowProject) github(r *http.Request, in flowInput) error {
	repo, ok := parsePublicRepo(in.Repo)
	if !ok || repo != strings.Trim(repo, ".") || strings.Contains(repo, "/..") || strings.Contains(repo, "./") {
		return errors.New("Use a public https://github.com/owner/repository link.")
	}
	p.Lock()
	if p.Active != "" || p.Version != in.Version || p.Repo != "" && !strings.EqualFold(repo, p.Repo) {
		p.Unlock()
		return errChanged
	}
	p.Unlock()
	pin := in.Revision
	if pin == "" {
		var rows []struct{ SHA string }
		if getGitHub(r, p.server.client, repo+"/commits?per_page=1", &rows) != nil || len(rows) == 0 {
			return errors.New("Cannot resolve the public GitHub commit. Check repository access or retry after the GitHub rate limit.")
		}
		pin = rows[0].SHA
	}
	if !reviewRevision.MatchString(pin) {
		return errors.New("Choose a full commit SHA.")
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", "https://codeload.github.com/"+repo+"/zip/"+url.PathEscape(pin), nil)
	if err != nil {
		return err
	}
	res, err := p.server.client.Do(req)
	if err != nil {
		return errors.New("GitHub archive download failed. The previous source is unchanged.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub returned HTTP %d for this revision.", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxProjectZIP+1))
	if err != nil || len(data) > maxProjectZIP {
		return errors.New("Could not download the pinned ZIP within 16 MiB.")
	}
	p.Lock()
	defer p.Unlock()
	if p.Version != in.Version || p.Active != "" {
		return errChanged
	}
	return p.importSource(data, repo, pin, repo, true)
}

var flowSensitiveName = regexp.MustCompile(`(?i)(^|/)(\.git|\.ssh|\.aws|\.drydock|node_modules|vendor|\.venv|dist|build|target|\.terraform|coverage|__pycache__)(/|$)|(\.pem|\.p12|\.pfx|\.tfstate.*|\.key|\.der|\.jks|\.db|\.sqlite|\.crt|\.log|\.keystore|\.kdbx|\.tfvars|\.netrc|\.npmrc|\.pypirc)$|(^|/)(id_rsa|id_ed25519|credentials.*|secrets?(\.|$))`)
var extraSensitive = regexp.MustCompile(`(?i)://[^/\s:@]+:[^/\s]+@|authorization\s*[:=]|bearer\s+\S+|(?:secret|access.key|private.key|client.secret|database.url|password|api.key|token)["']?\s*[:=]\s*\S+|-----BEGIN [^-]*PRIVATE KEY`)

func sensitiveFlow(s string) bool {
	return secretPattern.MatchString(s) || extraSensitive.MatchString(s)
}
func eligibleFlow(name string, data []byte) bool {
	base := strings.ToLower(path.Base(name))
	if strings.HasPrefix(base, ".env") && base != ".env.example" && base != ".env.sample" && base != ".env.template" {
		return false
	}
	return !flowSensitiveName.MatchString(name) && !sensitiveFlow(name) && len(data) > 0 && len(data) <= 512<<10 && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 && !bytes.Contains(data, []byte("PRIVATE KEY-----"))
}
func safeFlowText(s string) string {
	pages := strings.Split(s, "\f")
	for n, page := range pages {
		lines := strings.Split(page, "\n")
		for i, line := range lines {
			if sensitiveFlow(line) {
				lines[i] = "[redacted]"
			}
		}
		pages[n] = strings.Join(lines, "\n")
	}
	return strings.Join(pages, "\f")
}

var aspnetPasswordBinding = regexp.MustCompile(`^\s*Password\s*=\s*Environment\.GetEnvironmentVariable\("([A-Z][A-Z0-9_]{1,63})"\)`)

func flowSourceText(name, s string) string {
	// Only retain the environment key. Defaults and trailing comments may
	// carry real credentials, even when the primary source is an env lookup.
	if strings.HasSuffix(name, ".cs") {
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			if m := aspnetPasswordBinding.FindStringSubmatch(line); m != nil {
				lines[i] = `// Password binding via Environment.GetEnvironmentVariable("` + m[1] + `")`
			}
		}
		s = strings.Join(lines, "\n")
	}
	if !strings.HasPrefix(strings.ToLower(path.Base(name)), ".env.") {
		return safeFlowText(s)
	}
	var clean []string
	for _, line := range strings.Split(s, "\n") {
		if hit := flowExampleKey.FindStringSubmatch(line); len(hit) > 0 {
			key := hit[1]
			if key == "PORT" {
				if v, e := strconv.ParseUint(strings.TrimPrefix(line, "PORT="), 10, 16); e == nil {
					clean = append(clean, fmt.Sprintf("PORT=%d", v))
					continue
				}
			}
			clean = append(clean, key+"=")
		}
	}
	return strings.Join(clean, "\n")
}
func (p *flowProject) importSource(raw []byte, repo, rev, name string, share bool) error {
	if repo != "" && !reviewRevision.MatchString(rev) || repo == "" && rev != digestString(string(raw)) {
		return errChanged
	}
	report, err := inspectProjectArchive(raw)
	if err != nil {
		return err
	}
	if p.Snapshot != "" && p.Repo == "" && p.Revision != rev {
		return errors.New("Start a new project for a different ZIP.")
	}
	if p.Repo != "" && !strings.EqualFold(p.Repo, repo) {
		return errChanged
	}
	id := flowID()
	base := "source/" + id
	if err = writeFlow(p.dir, base+"/repository.zip", raw); err != nil {
		return err
	}
	folder := filepath.Join(p.dir, "source", id, "tree")
	if err = os.Mkdir(folder, 0700); err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(filepath.Join(p.dir, "source", id))
		}
	}()
	if err = unpackProjectArchive(raw, report.Entries, folder); err != nil {
		return err
	}
	prefix := ""
	if repo != "" {
		first, _, ok := strings.Cut(report.Entries[0].Path, "/")
		if ok || report.Entries[0].Directory {
			prefix = first + "/"
		}
	}
	files := []flowFile{}
	texts := map[string]string{}
	var safe bytes.Buffer
	zw := zip.NewWriter(&safe)
	for _, entry := range report.Entries {
		if entry.Directory {
			continue
		}
		logical := strings.TrimPrefix(entry.Path, prefix)
		if !flowValidPath(logical) || prefix != "" && logical == entry.Path {
			return fs.ErrInvalid
		}
		data, e := readFlow(p.dir, base+"/tree/"+entry.Path, maxExpandedProject)
		if e != nil {
			return e
		}
		file := flowFile{Path: logical, Hash: digestString(string(data)), Size: len(data), Excluded: !eligibleFlow(logical, data)}
		files = append(files, file)
		if file.Excluded {
			continue
		}
		text := flowSourceText(logical, string(data))
		texts[logical] = text
		dst, e := zw.Create(logical)
		if e != nil {
			return e
		}
		if _, e = io.WriteString(dst, text); e != nil {
			return e
		}
	}
	if err = zw.Close(); err != nil {
		return err
	}
	if err = writeFlow(p.dir, base+"/analysis.zip", safe.Bytes()); err != nil {
		return err
	}
	if err = writeFlow(p.dir, base+"/manifest.json", prettyFlow(files)); err != nil {
		return err
	}
	old := p.flowData
	p.Snapshot = id
	p.ArchiveHash = digestString(safe.String())
	p.SourceShare = share
	p.SourcePrefix = prefix
	p.Files = files
	p.Repo = repo
	p.Revision = rev
	if p.Name == "New project" || p.Name == "" {
		p.Name = name
	}
	p.Components, p.Required, p.Findings = analyzeFlow(texts)
	config := p.Config
	if old.Snapshot != "" && (old.Revision != rev || old.SourceShare != share) {
		config.Language, config.Framework, config.Tasks = "", "", nil
		if len(old.Config.Tasks) > 0 {
			config.Goal = "analyze"
			p.event("notice", "", "", "New source revision. Review a fresh tool workflow before running.")
		}
		// Never reuse stale inferred facts across revisions.
		if old.SourceShare && !share {
			p.Turns = nil
		}
		if !slices.Contains(p.Components, config.Component) {
			config.Component = ""
		}
		config.Bindings = map[string]string{}
		for key, value := range old.Config.Bindings {
			if slices.Contains(p.Required, key) {
				config.Bindings[key] = value
			}
		}
		for _, key := range []string{"Port", "Build", "CI", "Docker"} {
			for i := len(old.Decisions) - 1; i >= 0; i-- {
				d := old.Decisions[i]
				if d.Key != key {
					continue
				}
				if d.Origin == "source" {
					switch key {
					case "Port":
						config.Port = 0
					case "Build":
						config.Build = ""
					case "CI":
						config.CI = ""
					case "Docker":
						config.Docker = false
					}
				}
				break
			}
		}
	}
	if len(p.Components) == 1 {
		config.Component = p.Components[0]
	}
	if config.CI == "" && hasFlowBase(texts, "Jenkinsfile") {
		config.CI = "jenkins"
	}
	useDocker := old.Snapshot == ""
	for i := len(p.Decisions) - 1; i >= 0; i-- {
		if p.Decisions[i].Key == "Docker" {
			useDocker = p.Decisions[i].Origin == "source"
			break
		}
	}
	if useDocker && hasFlowBase(texts, "Dockerfile") {
		config.Docker = true
	}
	if config.Build == "" {
		config.Build = flowBuildDefault(texts, config.Component)
	}
	if config.Port == 0 {
		config.Port = flowPort(texts, config.Component)
	}
	p.event("source", "github", "github", fmt.Sprintf("Saved %s at %s. Indexed %d files, %d eligible for model analysis.", name, rev[:12], len(files), len(texts)))
	if err = p.configure(config, "source"); err != nil {
		p.flowData = old
		return err
	}
	success = true
	return nil
}
func hasFlowBase(text map[string]string, name string) bool {
	for file := range text {
		if path.Base(file) == name {
			return true
		}
	}
	return false
}
func isFlowDotnet(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".csproj", ".fsproj", ".sln", ".slnx":
		return true
	}
	return false
}
func flowBuildDefault(texts map[string]string, component string) string {
	for name := range texts {
		if path.Dir(name) == component && isFlowDotnet(name) {
			return "dotnet"
		}
	}
	for _, row := range [][2]string{{"pom.xml", "maven"}, {"package.json", "node"}, {"go.mod", "go"}, {"pyproject.toml", "python"}, {"requirements.txt", "python"}, {"index.html", "static"}, {"Dockerfile", "docker"}} {
		if _, ok := texts[path.Join(component, row[0])]; ok {
			return row[1]
		}
	}
	return ""
}

var flowAspNetPort = regexp.MustCompile(`(?:Urls\.Add\("https?://[^/":]+:|ASPNETCORE_HTTP_PORTS=)([0-9]{1,5})`)

func flowPort(texts map[string]string, component string) int {
	if m := flowAspNetPort.FindStringSubmatch(texts[path.Join(component, "Program.cs")]); len(m) > 1 {
		if port, e := strconv.ParseUint(m[1], 10, 16); e == nil && port > 0 {
			return int(port)
		}
	}
	for _, file := range []string{"Dockerfile", "src/main/resources/application.properties", ".env.example"} {
		for _, line := range strings.Split(texts[path.Join(component, file)], "\n") {
			for _, key := range []string{"EXPOSE ", "server.port=", "PORT="} {
				var port int
				if strings.HasPrefix(line, key) {
					fmt.Sscanf(strings.TrimPrefix(line, key), "%d", &port)
					if port > 0 && port < 65536 {
						return port
					}
				}
			}
		}
	}
	return 0
}

var flowEnvRE = regexp.MustCompile(`(?:\$\{([A-Z][A-Z0-9_]{1,63})[?:]\?|os\.environ\[['"]([A-Z][A-Z0-9_]{1,63})['"]\]|\$\{([A-Z][A-Z0-9_]{1,63})\})`)

var flowRuntimeEnv = regexp.MustCompile(`(?:process\.env\.|(?:getenv|Getenv|LookupEnv|GetEnvironmentVariable)\(["'])([A-Z][A-Z0-9_]{1,63})`)
var flowExampleKey = regexp.MustCompile(`(?m)^([A-Z][A-Z0-9_]{1,63})=`)

func (p *flowProject) sourceDirectory(dir string) bool {
	if dir != "." && (!flowValidPath(dir) || len(dir) > 256 || sensitiveFlow(dir)) {
		return false
	}
	for _, file := range p.Files {
		if !file.Excluded && (dir == "." || strings.HasPrefix(file.Path, dir+"/")) {
			return true
		}
	}
	return false
}
func analyzeFlow(texts map[string]string) (components, required, findings []string) {
	dirs, vars := map[string]bool{}, map[string]bool{}
	var dotnetProjects []string
	for file, text := range texts {
		if isFlowDotnet(file) {
			findings = append(findings, file)
			if strings.Contains(text, "Microsoft.NET.Sdk.Web") {
				dirs[path.Dir(file)] = true
			}
			if strings.HasSuffix(file, "proj") {
				dotnetProjects = append(dotnetProjects, path.Dir(file))
			}
		}
		switch path.Base(file) {
		case "package.json", "pom.xml", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt", "build.gradle", "build.gradle.kts", "Dockerfile", "index.html", "Gemfile", "composer.json":
			dirs[path.Dir(file)] = true
		case "Jenkinsfile", "compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml", "Makefile":
			findings = append(findings, file)
		}
		if strings.Contains(file, ".github/workflows/") {
			findings = append(findings, file)
		}
		if strings.HasSuffix(file, ".md") || strings.HasPrefix(file, ".github/") {
			continue
		}
		for _, hit := range flowRuntimeEnv.FindAllStringSubmatch(text, 80) {
			if len(vars) < 100 {
				vars[hit[1]] = true
			}
		}
		if strings.HasPrefix(path.Base(file), ".env.") {
			for _, hit := range flowExampleKey.FindAllStringSubmatch(text, 80) {
				if len(vars) < 100 && hit[1] != "PORT" {
					vars[hit[1]] = true
				}
			}
		}
		for _, hit := range flowEnvRE.FindAllStringSubmatch(text, 80) {
			key := strings.Join(hit[1:], "")
			if len(vars) < 100 {
				vars[key] = true
			}
		}
	}
	if len(dirs) == 0 && len(dotnetProjects) == 1 {
		dirs[dotnetProjects[0]] = true
	}
	if len(dirs) == 0 && len(texts) > 0 {
		// For unfamiliar build systems prefer the common source directory.
		// A ZIP may wrap the app in one or more parent directories.
		root := ""
		for file := range texts {
			if root == "" {
				root = path.Dir(file)
			}
			for root != "." && !strings.HasPrefix(file, root+"/") {
				root = path.Dir(root)
			}
			if root == "." {
				break
			}
		}
		dirs[root] = true
	}
	for k := range dirs {
		components = append(components, k)
	}
	for k := range vars {
		required = append(required, k)
	}
	slices.Sort(components)
	slices.Sort(required)
	slices.Sort(findings)
	return
}
func (p *flowProject) sourcePath(name string) string {
	return "source/" + p.Snapshot + "/tree/" + p.SourcePrefix + name
}
func (p *flowProject) file(name string) (string, error) {
	for _, f := range p.Files {
		if name == "source/"+f.Path {
			b, e := readFlow(p.dir, p.sourcePath(f.Path), 512<<10)
			if e != nil || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
				return "", errors.New("This file is binary or exceeds the preview limit.")
			}
			return string(b), nil
		}
	}
	for _, f := range p.Deploy {
		if name == f.Path {
			b, e := readFlow(p.dir, f.Path, 512<<10)
			return string(b), e
		}
	}
	for _, ref := range p.References {
		if name == "references/"+ref.ID {
			b, e := readFlow(p.dir, "references/"+ref.ID+"/pages.txt", 2<<20)
			return string(b), e
		}
	}
	return "", fs.ErrNotExist
}

type flowLimited struct {
	data bytes.Buffer
	max  int
}

func (b *flowLimited) Write(d []byte) (int, error) {
	if b.data.Len()+len(d) > b.max {
		return 0, errors.New("output too large")
	}
	return b.data.Write(d)
}
func flowExtract(ctx context.Context, name string, raw []byte) (string, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		if !bytes.HasPrefix(raw, []byte("%PDF-")) {
			return "", errors.New("This does not appear to be a PDF.")
		}
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			for _, f := range []string{"/opt/homebrew/bin/pdftotext", "/usr/local/bin/pdftotext"} {
				if _, e := os.Stat(f); e == nil {
					tool = f
					break
				}
			}
		}
		if !filepath.IsAbs(tool) {
			return "", errors.New("PDF extraction needs Poppler’s pdftotext. You can also upload a text export.")
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, "-enc", "UTF-8", "-layout", "-", "-")
		cmd.Env = []string{"LANG=C", "PATH=/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(raw)
		out := &flowLimited{max: 2 << 20}
		cmd.Stdout = out
		if cmd.Run() != nil {
			return "", errors.New("Cannot extract this PDF. Try a searchable, unlocked copy.")
		}
		v := strings.TrimSuffix(strings.TrimRight(out.data.String(), "\r\n"), "\f")
		if strings.TrimSpace(v) == "" {
			return "", errors.New("No readable PDF text. Upload an OCR or text version.")
		}
		return v, nil
	case ".txt", ".md", ".yaml", ".yml", ".json":
		if len(raw) > 2<<20 || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return "", errors.New("Choose UTF-8 text up to 2 MiB.")
		}
		return string(raw), nil
	default:
		return "", errors.New("Choose PDF, Markdown, text, JSON or YAML.")
	}
}
func (p *flowProject) addReference(ctx context.Context, name string, raw []byte, share bool) error {
	if len(p.References) >= 32 {
		return errors.New("This project already has 32 references.")
	}
	ref := flowReference{ID: flowID(), Name: name, Hash: digestString(string(raw)), Share: share, Status: "Indexed"}
	for _, r := range p.References {
		if r.Hash == ref.Hash {
			return errors.New("This reference is already in the project.")
		}
	}
	text, err := flowExtract(ctx, name, raw)
	if err != nil {
		return err
	}
	ref.TextHash = digestString(safeFlowText(text))
	ref.Pages = strings.Count(text, "\f") + 1
	for _, page := range strings.Split(text, "\f") {
		if strings.TrimSpace(page) == "" {
			ref.Status = "Some pages have no extractable text"
			break
		}
	}
	dir := "references/" + ref.ID + "/"
	if err = writeFlow(p.dir, dir+"original/"+name, raw); err != nil {
		return err
	}
	if err = writeFlow(p.dir, dir+"pages.txt", []byte(safeFlowText(text))); err != nil {
		return err
	}
	if err = writeFlow(p.dir, dir+"metadata.json", prettyFlow(ref)); err != nil {
		return err
	}
	old := p.flowData
	p.References = append(p.References, ref)
	p.event("reference", "", "", fmt.Sprintf("Indexed %s · %d pages", name, ref.Pages))
	if e := p.configure(p.Config, "reference"); e != nil {
		p.flowData = old
		return e
	}
	return nil
}
func (p *flowProject) removeReference(in flowInput) error {
	if p.Active != "" || p.Version != in.Version {
		return errChanged
	}
	for i, r := range p.References {
		if in.File != r.ID || !flowIDPattern.MatchString(r.ID) {
			continue
		}
		root, err := os.OpenRoot(p.dir)
		if err != nil {
			return err
		}
		defer root.Close()
		old := p.flowData
		p.References = slices.Delete(slices.Clone(p.References), i, i+1)
		p.Turns = nil
		if err = p.configure(p.Config, "reference"); err != nil {
			p.flowData = old
			return err
		}
		if err = root.RemoveAll(filepath.Join("references", r.ID)); err != nil {
			return err
		}
		p.event("reference", "", "", "Removed reference and cleared the conversation that used it.")
		return p.save()
	}
	return fs.ErrNotExist
}

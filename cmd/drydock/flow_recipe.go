package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A recipe is the reviewed way to turn one application folder into an image.
// It is derived from the pinned source when a revision is saved, never at run
// time, so the approved files describe exactly what will be built.
type flowRecipe struct {
	Kind       string // service, static, worker, job or artifact
	Origin     string // repository, generated or custom
	Dockerfile string `json:",omitempty"` // empty when the repository provides one
	File       string // path of the Dockerfile inside the build context
	Context    string // build context relative to the source root
	Port       int    `json:",omitempty"`
	Health     string `json:",omitempty"`
	Output     string `json:",omitempty"`
	Notes      []string
	Files      map[string]string `json:",omitempty"` // small helper files added to the build
	Volumes    []string          `json:",omitempty"` // data that must survive a release
	Migrate    []string          `json:",omitempty"`
	Needs      []flowNeed        `json:",omitempty"`
	Cloud      *flowCloud        `json:",omitempty"`
}

var flowKinds = []string{"service", "static", "worker", "job", "artifact"}

const maxDockerfile = 16 << 10

// Build commands often need a harmless placeholder such as SECRET_KEY=1. Look
// for real token formats and for values long enough to be a credential.
var dockerfileSecret = regexp.MustCompile("(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----|\\b(?:gh[pousr]_[a-z0-9]{16,}|github_pat_[a-z0-9_]{16,}|AKIA[A-Z0-9]{16}|sk-[a-z0-9_-]{16,}|xox[abp]-[a-z0-9-]{10,})\\b|(?:password|passwd|secret|token|api_?key)[a-z_]*\\s*=\\s*[\"']?[^\\s$\"']{9,}")

// The model may draft this file for a stack without a template. It is always
// shown in the approval. Reject inputs that reach outside the build context.
func validDockerfile(s string) error {
	if len(s) > maxDockerfile {
		return errors.New("Keep the Dockerfile under 16 KiB.")
	}
	if strings.ContainsRune(s, 0) || !regexp.MustCompile(`(?im)^\s*FROM\s+\S+`).MatchString(s) {
		return errors.New("The Dockerfile needs a FROM instruction.")
	}
	if dockerfileSecret.MatchString(s) {
		return errors.New("The Dockerfile looks like it contains a secret value. Use an environment value from the private form instead.")
	}
	if regexp.MustCompile(`(?i)--security=insecure|--network=host|docker\.sock`).MatchString(s) {
		return errors.New("The Dockerfile asks for host access. Remove host networking, the Docker socket and insecure options.")
	}
	return nil
}

var flowPortHints = []*regexp.Regexp{
	regexp.MustCompile(`\bPORT\b["'\])]*\s*(?:\|\||\?\?|,|:-)\s*["']?([0-9]{2,5})`),
	regexp.MustCompile(`(?i)\bget_?env\(\s*["']PORT["']\s*,\s*["']?([0-9]{2,5})`),
	regexp.MustCompile(`\.listen\(\s*([0-9]{2,5})\b`),
	regexp.MustCompile(`(?:ListenAndServe|\.Run|\.Start|\.Listen)\(\s*"[^"\s]*:([0-9]{2,5})"`),
	regexp.MustCompile(`(?:--port[= ]|\s-p )([0-9]{4,5})\b`),
	regexp.MustCompile(`0\.0\.0\.0:([0-9]{2,5})\b`),
	regexp.MustCompile(`(?im)^\s*(?:const |let |var )?port\s*(?::=|=|:)\s*["']?:?([0-9]{4,5})\b`),
	regexp.MustCompile(`(?i)\bport\s*[=:]\s*([0-9]{4,5})\b`),
}

var flowHealthRoute = regexp.MustCompile("[\"'`](/(?:api/|v1/)?(?:healthz?|readyz?|livez?|_health|health-?check|ping|up)(?:/(?:ready|live))?)[\"'`]")

// Work through files in a stable order so the same revision always produces
// the same recipe.
func flowComponentFiles(texts map[string]string, component string) []string {
	var names []string
	prefix := ""
	if component != "" && component != "." {
		prefix = component + "/"
	}
	for name := range texts {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := strings.Count(a, "/") - strings.Count(b, "/"); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return names
}
func flowCodeFile(name string) bool {
	low := strings.ToLower(name)
	if strings.Contains(low, "test") || strings.Contains(low, "spec.") || strings.Contains(low, "/docs/") || strings.Contains(low, "example") && !strings.HasPrefix(path.Base(low), ".env") {
		return false
	}
	switch path.Ext(low) {
	case ".js", ".mjs", ".cjs", ".ts", ".tsx", ".jsx", ".py", ".go", ".rb", ".php", ".rs", ".java", ".kt", ".cs", ".ex", ".exs", ".scala", ".clj", ".dart", ".swift", ".toml", ".yml", ".yaml", ".properties":
		return true
	}
	return path.Base(low) == "package.json" || path.Base(low) == "procfile"
}

// Ports that belong to databases, queues and mail servers an app connects to.
var flowOtherPort = map[int]bool{465: true, 587: true, 993: true, 1433: true, 1521: true, 2181: true, 2525: true, 3306: true, 5432: true, 5672: true, 6379: true, 9042: true, 9092: true, 9200: true, 11211: true, 27017: true}

func detectFlowPort(texts map[string]string, component string) int {
	if port := flowPort(texts, component); port > 0 {
		return port
	}
	names := flowComponentFiles(texts, component)
	for _, hint := range flowPortHints {
		for _, name := range names {
			if !flowCodeFile(name) || strings.Contains(name, ".github/") || strings.Contains(path.Base(name), "compose") {
				continue
			}
			// Deployment manifests list ports of databases and other services.
			if ext := path.Ext(name); (ext == ".yml" || ext == ".yaml") && !strings.HasPrefix(path.Base(name), "application") {
				continue
			}
			if m := hint.FindStringSubmatch(texts[name]); m != nil {
				if port, err := strconv.ParseUint(m[1], 10, 16); err == nil && port >= 80 && !flowOtherPort[int(port)] {
					return int(port)
				}
			}
		}
	}
	return 0
}
func detectFlowHealth(texts map[string]string, component string) string {
	for _, name := range flowComponentFiles(texts, component) {
		if !flowCodeFile(name) {
			continue
		}
		if m := flowHealthRoute.FindStringSubmatch(texts[name]); m != nil && flowHealth.MatchString(m[1]) {
			return m[1]
		}
	}
	return ""
}

type nodePackage struct {
	Name, Main                             string
	Private                                bool
	Scripts, Dependencies, DevDependencies map[string]string
	Bin                                    json.RawMessage
	Engines                                map[string]string
	PackageManager                         string
}

func (n nodePackage) has(names ...string) bool {
	for _, name := range names {
		if n.Dependencies[name] != "" || n.DevDependencies[name] != "" {
			return true
		}
	}
	return false
}

var flowMajor = regexp.MustCompile(`([0-9]{1,2})`)

// sourceTexts is for local analysis only. It must never reach a model request.
func (p *flowProject) sourceTexts() map[string]string {
	texts := map[string]string{}
	for _, f := range p.Files {
		if f.Excluded {
			continue
		}
		b, err := readFlow(p.dir, p.sourcePath(f.Path), 512<<10)
		if err == nil && digestString(string(b)) == f.Hash {
			texts[f.Path] = string(b)
		}
	}
	return texts
}

// Keep explicit choices. Replace only what was derived from another folder.
func (p *flowProject) inferSource(c flowConfig, moved bool) flowConfig {
	texts := p.sourceTexts()
	if moved || c.Build == "" {
		c.Build = flowBuildDefault(texts, c.Component)
	}
	if moved || c.Port == 0 {
		c.Port = detectFlowPort(texts, c.Component)
	}
	return c
}

func deriveRecipe(texts map[string]string, files []flowFile, c flowConfig) (flowRecipe, error) {
	component := c.Component
	if component == "" {
		component = "."
	}
	at := func(name string) string { return path.Join(component, name) }
	exists := map[string]bool{}
	for _, f := range files {
		exists[f.Path] = true
	}
	r := flowRecipe{Context: component, File: "Dockerfile", Port: c.Port, Health: c.Health, Output: c.Output, Notes: []string{}}
	if r.Health == "" {
		r.Health = detectFlowHealth(texts, component)
	}
	r.Needs = detectNeeds(texts, component)
	r.Volumes = slices.Clone(c.Volumes)
	finish := func(kind string) (flowRecipe, error) {
		r.Kind = kind
		if c.Kind != "" {
			r.Kind = c.Kind
		}
		if len(c.Migrate) > 0 {
			r.Migrate = c.Migrate
		} else if r.Migrate == nil && r.Origin != "custom" {
			r.Migrate = detectMigrate(texts, exists, component)
		}
		if r.Kind == "static" || r.Kind == "artifact" {
			r.Migrate, r.Needs = nil, nil
		}
		if r.Kind == "artifact" && r.Output == "" && r.Origin == "generated" {
			// Where each built-in recipe leaves its result.
			r.Output = map[string]string{"go": "/usr/local/bin/app", "rust": "/usr/local/bin/app", "maven": "/app/app.jar", "gradle": "/app/app.jar", "dotnet": "/app"}[c.Build]
		}
		if r.Kind == "worker" || r.Kind == "job" || r.Kind == "artifact" {
			r.Port, r.Health = 0, ""
		} else if r.Port == 0 {
			r.Port = detectFlowPort(texts, component)
			if r.Port == 0 {
				r.Port = 8080
				r.Notes = append(r.Notes, "No port was found in the source. Drydock sets PORT=8080 and checks that port.")
			}
		}
		return r, nil
	}
	guess := guessFlowKind(texts, component)
	if c.Component == "" && c.Dockerfile == "" && !exists["Dockerfile"] && c.Build == "" {
		if apps, _, _ := analyzeFlow(texts); len(apps) > 1 && !slices.Contains(apps, ".") {
			return flowRecipe{}, errors.New("This repository has several apps: " + strings.Join(apps[:min(8, len(apps))], ", ") + ". Choose which one to deploy.")
		}
	}
	if c.Dockerfile != "" {
		// Keep the port, data folders, migrations and helper files that the
		// built-in recipe worked out. Only the build instructions change.
		standard := c
		standard.Dockerfile = ""
		if base, err := deriveRecipe(texts, files, standard); err == nil {
			base.Origin, base.Dockerfile, base.File, base.Notes = "custom", c.Dockerfile, "Dockerfile", []string{}
			return base, nil
		}
		r.Origin, r.Dockerfile = "custom", c.Dockerfile
		return finish(guess)
	}
	if exists[at("Dockerfile")] && (c.Build == "docker" || c.Build == "" || c.Build != "static") {
		r.Origin = "repository"
		if text, ok := texts[at("Dockerfile")]; ok && component != "." && dockerfileNeedsRoot(text, component, exists) {
			r.Context, r.File = ".", at("Dockerfile")
			r.Notes = append(r.Notes, "The Dockerfile copies files from the repository root, so the whole repository is the build context.")
		}
		if guess == "job" {
			guess = "service"
		}
		return finish(guess)
	}
	r.Origin = "generated"
	var err error
	kind := guess
	switch build := c.Build; {
	case build == "static":
		r.Dockerfile, kind = staticDockerfile("."), "static"
		r.Port, r.Health = 8080, "/"
	case build == "node":
		kind, err = r.node(texts, exists, component, c, guess)
	case build == "python":
		kind, err = r.python(texts, exists, component, c, guess)
	case build == "go":
		kind, err = r.golang(texts, component, guess)
	case build == "maven" || build == "gradle":
		err = r.java(texts, exists, component, build)
	case build == "dotnet":
		err = r.dotnet(texts, component)
	case build == "ruby":
		err = r.ruby(texts, exists, component)
	case build == "php":
		r.php(exists, component)
	case build == "rust":
		err = r.rust(texts, component)
	case build == "elixir":
		err = r.elixir(texts, component)
	case build == "deno":
		r.Dockerfile = "FROM denoland/deno:2\nWORKDIR /app\nCOPY . .\nRUN deno cache main.ts || true\nUSER deno\nCMD [\"deno\", \"run\", \"--allow-net\", \"--allow-env\", \"--allow-read\", \"main.ts\"]\n"
	default:
		err = errNoRecipe
	}
	if err != nil {
		return flowRecipe{}, err
	}
	return finish(kind)
}

var errNoRecipe = errors.New("Drydock has no built-in recipe for this project. Ask Chat to draft a Dockerfile for it, or add one to the repository.")

// Prefer the folder itself. Use the repository root only when every copied
// path is missing there and present at the root.
func dockerfileNeedsRoot(text, component string, exists map[string]bool) bool {
	has := func(base, src string) bool {
		name := path.Join(base, strings.TrimSuffix(src, "/"))
		if name == "." || strings.ContainsAny(src, "*?[$") {
			return true
		}
		if exists[name] {
			return true
		}
		for f := range exists {
			if strings.HasPrefix(f, name+"/") {
				return true
			}
		}
		return false
	}
	for _, line := range strings.Split(text, "\n") {
		words := strings.Fields(line)
		if len(words) < 3 || !strings.EqualFold(words[0], "COPY") && !strings.EqualFold(words[0], "ADD") {
			continue
		}
		words = words[1:]
		stage := false
		for len(words) > 0 && strings.HasPrefix(words[0], "--") {
			stage = stage || strings.HasPrefix(words[0], "--from")
			words = words[1:]
		}
		if stage || len(words) < 2 || strings.HasPrefix(words[0], "[") || strings.Contains(words[0], "://") {
			continue
		}
		for _, src := range words[:len(words)-1] {
			if !has(component, src) && has(".", src) {
				return true
			}
		}
	}
	return false
}

var flowWebSignal = regexp.MustCompile(`(?i)\b(express|fastify|koa|hapi|nestjs|next|nuxt|flask|fastapi|django|starlette|aiohttp\.web|tornado|bottle|sanic|streamlit|gradio|gin-gonic|labstack/echo|gofiber|net/http|chi|spring-boot-starter-web|quarkus|micronaut|ktor|javalin|sinatra|rails|laravel|slim|symfony|actix|axum|rocket|warp|phoenix|plug_cowboy|bandit|http\.createServer|createServer\(|ListenAndServe|WebApplication\.Create|HttpServer)\b`)
var flowWorkerSignal = regexp.MustCompile(`(?i)\b(celery|bullmq|sidekiq|rq|dramatiq|kafka|consumer|pika|amqp|discord\.|telegram|while True|setInterval\(|schedule\.every|cron|BackgroundService|nats)\b`)

func guessFlowKind(texts map[string]string, component string) string {
	worker := false
	for _, name := range flowComponentFiles(texts, component) {
		base := path.Base(name)
		if base == "electron-builder.yml" || base == "tauri.conf.json" || base == "CMakeLists.txt" && path.Dir(name) == component {
			return "artifact"
		}
		if !flowCodeFile(name) && base != "requirements.txt" && base != "go.mod" && base != "pom.xml" && base != "Gemfile" && base != "composer.json" && base != "Cargo.toml" && base != "build.gradle" && base != "build.gradle.kts" && !isFlowDotnet(name) {
			continue
		}
		if base == "package.json" && path.Dir(name) == component {
			var pkg nodePackage
			if json.Unmarshal([]byte(texts[name]), &pkg) == nil && pkg.has("electron", "@tauri-apps/cli") {
				return "artifact"
			}
		}
		if flowWebSignal.MatchString(texts[name]) || strings.Contains(texts[name], "Microsoft.NET.Sdk.Web") {
			return "service"
		}
		worker = worker || flowWorkerSignal.MatchString(texts[name])
	}
	if worker {
		return "worker"
	}
	return "job"
}

func dockerJSON(args ...string) string { b, _ := json.Marshal(args); return string(b) }

// A small web server with a fallback to index.html for client-side routes.
func staticDockerfile(dir string) string {
	return "FROM nginx:1.29-alpine\n" + staticServer("COPY "+dir+" /usr/share/nginx/html")
}
func staticServer(copyLine string) string {
	return `RUN printf 'server {\n listen 8080;\n root /usr/share/nginx/html;\n index index.html;\n location ~ /\\. { deny all; }\n location / { try_files $uri $uri/ $uri.html /index.html; }\n}\n' > /etc/nginx/conf.d/default.conf
` + copyLine + "\nEXPOSE 8080\n"
}

func (r *flowRecipe) node(texts map[string]string, exists map[string]bool, dir string, c flowConfig, guess string) (string, error) {
	at := func(name string) string { return path.Join(dir, name) }
	var pkg nodePackage
	if !exists[at("package.json")] {
		var scripts []string
		for _, name := range flowComponentFiles(texts, dir) {
			if ext := path.Ext(name); path.Dir(name) == path.Clean(dir) && (ext == ".js" || ext == ".mjs") && flowCodeFile(name) {
				scripts = append(scripts, path.Base(name))
			}
		}
		if len(scripts) != 1 {
			return "", errors.New("Drydock could not tell which file starts the app. Add a package.json with a start script, or tell Chat how it starts.")
		}
		env := ""
		if r.Port > 0 {
			env = "ENV PORT=" + strconv.Itoa(r.Port) + "\n"
		}
		r.Dockerfile = "FROM node:24-slim\nWORKDIR /app\nCOPY . .\n" + env + "USER node\nCMD " + dockerJSON("node", scripts[0]) + "\n"
		return guess, nil
	}
	if json.Unmarshal([]byte(texts[at("package.json")]), &pkg) != nil {
		return "", errors.New("package.json could not be read. Check that it is valid JSON.")
	}
	version := "24"
	for _, v := range []string{texts[at(".nvmrc")], texts[at(".node-version")], pkg.Engines["node"]} {
		if m := flowMajor.FindString(v); m != "" {
			if n, _ := strconv.Atoi(m); n >= 18 && n <= 30 {
				version = m
				break
			}
		}
	}
	image := "node:" + version + "-slim"
	copyLine, install, run, prune := "COPY package*.json ./", "npm install --no-audit --no-fund", "npm run", " && npm prune --omit=dev"
	switch {
	case exists[at("bun.lockb")] || exists[at("bun.lock")]:
		image, copyLine, install, run, prune = "oven/bun:1", "COPY package.json bun.lock* ./", "bun install --frozen-lockfile", "bun run", ""
	case exists[at("pnpm-lock.yaml")]:
		copyLine, install, run, prune = "COPY package.json pnpm-lock.yaml* pnpm-workspace.yaml* .npmrc* ./", "corepack enable && pnpm install --frozen-lockfile", "corepack enable && pnpm run", ""
	case exists[at("yarn.lock")]:
		copyLine, install, run, prune = "COPY package.json yarn.lock* .yarnrc.yml* ./", "corepack enable && yarn install --frozen-lockfile", "corepack enable && yarn run", ""
	case exists[at("package-lock.json")] || exists[at("npm-shrinkwrap.json")]:
		install = "npm ci --no-audit --no-fund"
	}
	// A postinstall step often needs files that are not copied yet.
	if pkg.Scripts["postinstall"] != "" || pkg.Scripts["prepare"] != "" || pkg.has("prisma", "@prisma/client") || exists[at("pnpm-workspace.yaml")] {
		copyLine = "COPY . ."
	}
	head := "FROM " + image
	work := "\nWORKDIR /app\n" + copyLine + "\nRUN " + install + "\nCOPY . .\n"
	build := ""
	if pkg.Scripts["build"] != "" {
		build = "RUN " + run + " build\n"
	}
	server := pkg.has("express", "fastify", "koa", "@nestjs/core", "@hapi/hapi", "hono", "next", "nuxt", "@remix-run/node", "@sveltejs/adapter-node", "polka", "restify", "socket.io", "ws")
	spa := ""
	switch {
	case server:
	case pkg.has("@angular/core"):
		spa = "dist"
	case pkg.has("react-scripts"):
		spa = "build"
	case pkg.has("vite", "@vue/cli-service", "parcel", "webpack") && build != "":
		spa = "dist"
	case pkg.has("gatsby"):
		spa = "public"
	case pkg.has("astro") && !pkg.has("@astrojs/node"):
		spa = "dist"
	case pkg.has("@docusaurus/core"):
		spa = "build"
	case pkg.has("vuepress", "vitepress"):
		spa = "docs/.vitepress/dist"
	}
	if c.Kind == "artifact" || guess == "artifact" {
		if r.Output == "" {
			r.Output = "dist"
		}
		script := ""
		for _, name := range []string{"package:linux", "build:linux", "dist", "package", "make", "build"} {
			if pkg.Scripts[name] != "" {
				script = "RUN " + run + " " + name + "\n"
				break
			}
		}
		if script == "" {
			script = "RUN npm pack --pack-destination /app/dist\n"
			r.Output = "dist"
			work += "RUN mkdir -p dist\n"
		}
		if pkg.has("electron") {
			r.Notes = append(r.Notes, "This builds the Linux package. Signed macOS and Windows installers need a macOS or Windows build machine.")
		}
		r.Dockerfile = head + work + script
		return "artifact", nil
	}
	if spa != "" && c.Kind != "service" && c.Kind != "worker" && c.Kind != "job" {
		out := spa
		if c.Output != "" {
			out = c.Output
		}
		find := out
		if pkg.has("@angular/core") && c.Output == "" {
			find = "site"
			build += "RUN mv \"$(dirname \"$(find dist -name index.html | head -n 1)\")\" site\n"
		}
		r.Dockerfile = "FROM " + image + " AS build" + work + build + "\nFROM nginx:1.29-alpine\n" + staticServer("COPY --from=build /app/"+find+" /usr/share/nginx/html")
		r.Port, r.Health, r.Output = 8080, "/", ""
		return "static", nil
	}
	start := ""
	switch {
	case pkg.Scripts["start:prod"] != "":
		start = "CMD " + dockerJSON("npm", "run", "start:prod")
	case pkg.Scripts["start"] != "":
		start = "CMD " + dockerJSON("npm", "start")
	case pkg.has("next"):
		start = "CMD " + dockerJSON("npx", "next", "start")
	case pkg.Main != "" && exists[at(pkg.Main)]:
		start = "CMD " + dockerJSON("node", path.Clean(pkg.Main))
	default:
		for _, name := range []string{"server.js", "index.js", "app.js", "main.js", "src/server.js", "src/index.js", "server.mjs", "index.mjs", "server.ts", "index.ts", "src/index.ts"} {
			if exists[at(name)] {
				start = "CMD " + dockerJSON("node", name)
				break
			}
		}
	}
	if strings.HasPrefix(image, "oven/bun") && pkg.Scripts["start"] != "" {
		start = "CMD " + dockerJSON("bun", "run", "start")
	}
	if start == "" {
		return "", errors.New("No start command was found in package.json. Add a start script, or ask Chat to draft a Dockerfile.")
	}
	if build != "" && prune != "" && !pkg.has("next") {
		build += "RUN npm prune --omit=dev\n"
	}
	user := "USER node\n"
	if strings.HasPrefix(image, "oven/bun") {
		user = "USER bun\n"
	}
	if pkg.has("next") {
		build += "RUN chown -R node:node .next\n"
	}
	if r.Port == 0 && (server || guess == "service") {
		// An app that ignores PORT still listens where its code says.
		if r.Port = detectFlowPort(texts, dir); r.Port == 0 {
			r.Port = 3000
		}
	}
	env := "ENV NODE_ENV=production\n"
	if r.Port > 0 {
		env += fmt.Sprintf("ENV PORT=%d HOST=0.0.0.0 HOSTNAME=0.0.0.0\n", r.Port)
	}
	r.Dockerfile = head + work + build + env + user + start + "\n"
	return guess, nil
}

var pyApp = regexp.MustCompile(`(?m)^([a-zA-Z_][a-zA-Z0-9_]*)\s*(?::\s*[A-Za-z.]+\s*)?=\s*(?:[a-z_]+\.)?(FastAPI|Flask|Starlette|Sanic|Quart|Bottle|Dash)\(`)
var pyFactory = regexp.MustCompile(`(?m)^def (create_app|make_app)\(`)
var pyDjango = regexp.MustCompile(`DJANGO_SETTINGS_MODULE['"]\s*,\s*['"]([a-zA-Z0-9_.]+)\.settings`)

func (r *flowRecipe) python(texts map[string]string, exists map[string]bool, dir string, c flowConfig, guess string) (string, error) {
	at := func(name string) string { return path.Join(dir, name) }
	version := "3.13"
	for _, v := range []string{texts[at(".python-version")], texts[at("runtime.txt")], pyRequires.FindString(texts[at("pyproject.toml")])} {
		if m := regexp.MustCompile(`3\.(\d{1,2})`).FindStringSubmatch(v); m != nil {
			if n, _ := strconv.Atoi(m[1]); n >= 10 && n <= 20 {
				version = "3." + m[1]
				break
			}
		}
	}
	all := strings.ToLower(texts[at("requirements.txt")] + texts[at("pyproject.toml")] + texts[at("Pipfile")])
	copyLine, install := "", ""
	switch {
	case exists[at("requirements.txt")]:
		copyLine, install = "COPY requirements.txt ./\n", "RUN pip install --no-cache-dir -r requirements.txt\nCOPY . .\n"
	case exists[at("uv.lock")]:
		copyLine, install = "COPY . .\n", "RUN pip install --no-cache-dir uv && uv export --frozen --no-dev --no-emit-project -o /tmp/requirements.txt && pip install --no-cache-dir -r /tmp/requirements.txt\n"
	case exists[at("poetry.lock")]:
		copyLine, install = "COPY . .\n", "RUN pip install --no-cache-dir poetry && poetry config virtualenvs.create false && poetry install --only main --no-interaction\n"
	case exists[at("Pipfile")]:
		copyLine, install = "COPY . .\n", "RUN pip install --no-cache-dir pipenv && pipenv install --system --deploy\n"
	case strings.Contains(texts[at("pyproject.toml")], "[build-system]") || strings.Contains(texts[at("pyproject.toml")], "[project]"):
		copyLine, install = "COPY . .\n", "RUN pip install --no-cache-dir .\n"
	default:
		install = "COPY . .\n"
	}
	extra := func(name string) {
		if !strings.Contains(all, name) {
			install += "RUN pip install --no-cache-dir " + name + "\n"
		}
	}
	if missing := missingPyPackages(texts, dir, all); len(missing) > 0 {
		install += "RUN pip install --no-cache-dir '" + strings.Join(missing, "' '") + "'\n"
		r.Notes = append(r.Notes, "The code imports "+strings.Join(missing, ", ")+", but the requirements file does not list it. This recipe installs it. Add it to the repository when you can.")
	}
	kind, start := guess, ""
	port := r.Port
	pick := func(fallback int) string {
		if port == 0 {
			port = fallback
		}
		return "0.0.0.0:" + strconv.Itoa(port)
	}
	if exists[at("manage.py")] {
		module := ""
		if m := pyDjango.FindStringSubmatch(texts[at("manage.py")]); m != nil {
			module = m[1]
		}
		if module != "" {
			extra("gunicorn")
			extra("whitenoise")
			install += r.django(texts, exists, dir, module)
			kind, start = "service", dockerJSON("gunicorn", "--bind", pick(8000), "drydock_wsgi:application")
		}
	}
	if start == "" {
		for _, name := range flowComponentFiles(texts, dir) {
			if path.Ext(name) != ".py" || !flowCodeFile(name) {
				continue
			}
			rel := name
			if dir != "." {
				rel = strings.TrimPrefix(name, dir+"/")
			}
			module := strings.TrimSuffix(strings.ReplaceAll(strings.TrimSuffix(rel, ".py"), "/", "."), ".__init__")
			prefix := []string{}
			if strings.HasPrefix(module, "src.") {
				module, prefix = strings.TrimPrefix(module, "src."), []string{"src"}
			}
			if m := pyApp.FindStringSubmatch(texts[name]); m != nil {
				target := module + ":" + m[1]
				kind = "service"
				switch m[2] {
				case "FastAPI", "Starlette", "Quart", "Sanic":
					extra("uvicorn")
					pick(8000)
					args := []string{"uvicorn", target, "--host", "0.0.0.0", "--port", strconv.Itoa(port)}
					if len(prefix) > 0 {
						args = append(args, "--app-dir", "src")
					}
					start = dockerJSON(args...)
				default:
					if m[2] == "Dash" {
						target = module + ":" + m[1] + ".server"
					}
					extra("gunicorn")
					args := []string{"gunicorn", "--bind", pick(5000)}
					if len(prefix) > 0 {
						args = append(args, "--chdir", "src")
					}
					start = dockerJSON(append(args, target)...)
				}
				break
			}
			if m := pyFactory.FindStringSubmatch(texts[name]); m != nil && strings.Contains(all, "flask") {
				extra("gunicorn")
				kind, start = "service", dockerJSON("gunicorn", "--bind", pick(5000), module+":"+m[1]+"()")
				break
			}
			if strings.Contains(texts[name], "import streamlit") {
				pick(8501)
				kind, start = "service", dockerJSON("streamlit", "run", rel, "--server.address=0.0.0.0", "--server.port="+strconv.Itoa(port), "--server.headless=true")
				r.Health = "/_stcore/health"
				break
			}
		}
	}
	if start == "" {
		for _, name := range []string{"main.py", "app.py", "server.py", "run.py", "bot.py", "worker.py", "__main__.py", "src/main.py"} {
			if exists[at(name)] {
				start = dockerJSON("python", name)
				break
			}
		}
	}
	if start == "" {
		var scripts []string
		for _, name := range flowComponentFiles(texts, dir) {
			if path.Ext(name) == ".py" && path.Dir(name) == path.Clean(dir) && path.Base(name) != "setup.py" && flowCodeFile(name) {
				scripts = append(scripts, path.Base(name))
			}
		}
		if len(scripts) != 1 {
			return "", errors.New("Drydock could not tell which Python file starts the app. Tell Chat how it starts and ask for a Dockerfile.")
		}
		start = dockerJSON("python", scripts[0])
	}
	r.Port = port
	env := "ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1\n"
	if port > 0 {
		env += "ENV PORT=" + strconv.Itoa(port) + "\n"
	}
	r.Dockerfile = "FROM python:" + version + "-slim\nWORKDIR /app\n" + env + copyLine + install + "RUN useradd --system --create-home app && mkdir -p /data && chown -R app /app /data\nUSER app\nCMD " + start + "\n"
	return kind, nil
}

var djangoSQLite = regexp.MustCompile(`backends\.sqlite3`)
var djangoDBFile = regexp.MustCompile(`['"]([a-zA-Z0-9_./-]+\.sqlite3?|[a-zA-Z0-9_./-]+\.db)['"]`)

// Django needs a few things that its development server hides: static files,
// migrations, and a place for SQLite and uploads that outlives a container.
func (r *flowRecipe) django(texts map[string]string, exists map[string]bool, dir, module string) string {
	settings := ""
	for _, name := range flowComponentFiles(texts, dir) {
		if strings.Contains(name, "settings") && path.Ext(name) == ".py" {
			settings += texts[name] + "\n"
		}
	}
	steps := ""
	// Commands that load settings during the build get harmless placeholders.
	fill := ""
	for _, n := range r.Needs {
		fill += n.Name + "=1 "
	}
	var apps []string
	for _, name := range flowComponentFiles(texts, dir) {
		app := path.Dir(name)
		if path.Base(name) == "models.py" && path.Dir(app) == path.Clean(dir) && strings.Contains(texts[name], "models.Model") || path.Base(name) == "models.py" && path.Dir(app) == path.Clean(dir) && strings.Contains(texts[name], "AbstractBaseUser") {
			has := false
			for file := range exists {
				has = has || strings.HasPrefix(file, app+"/migrations/0")
			}
			if !has {
				apps = append(apps, path.Base(app))
			}
		}
	}
	if len(apps) > 0 {
		steps += "RUN " + fill + "python manage.py makemigrations --noinput " + strings.Join(apps, " ") + "\n"
		r.Notes = append(r.Notes, "The repository has no migration files for "+strings.Join(apps, ", ")+". This build creates them for a first release. Commit your own migrations before you change the database models.")
	}
	if strings.Contains(settings, "STATIC_ROOT") {
		steps += "RUN " + fill + "python manage.py collectstatic --noinput || echo 'Static files were not collected'\n"
	}
	if djangoSQLite.MatchString(settings) {
		file := "db.sqlite3"
		for _, m := range djangoDBFile.FindAllStringSubmatch(settings, 10) {
			if !path.IsAbs(m[1]) && !strings.Contains(m[1], "..") && !strings.Contains(m[1], "backends.") {
				file = m[1]
				break
			}
		}
		steps += "RUN rm -f " + file + " && mkdir -p /data && ln -s /data/" + path.Base(file) + " " + file + "\n"
		r.Volumes = append(r.Volumes, "/data")
		r.Notes = append(r.Notes, "The app keeps its data in SQLite. Drydock stores that file in a Docker volume so it survives releases.")
	}
	if regexp.MustCompile(`MEDIA_ROOT\s*=.*['"]/?media/?['"]`).MatchString(settings) {
		steps += "RUN mkdir -p /data/media && rm -rf media && ln -s /data/media media\n"
		if !slices.Contains(r.Volumes, "/data") {
			r.Volumes = append(r.Volumes, "/data")
		}
	}
	r.Migrate = []string{"python", "manage.py", "migrate", "--noinput"}
	r.Files = map[string]string{"drydock_wsgi.py": `"""Added by Drydock. Serves static files and allows the published address."""
import os

from django.conf import settings
from whitenoise import WhiteNoise

from ` + module + `.wsgi import application

hosts = [h for h in os.environ.get("DRYDOCK_HOSTS", "").split(",") if h]
if hosts:
    settings.ALLOWED_HOSTS = [*settings.ALLOWED_HOSTS, *hosts]
    settings.CSRF_TRUSTED_ORIGINS = [*settings.CSRF_TRUSTED_ORIGINS, *("https://" + h for h in hosts)]
root = getattr(settings, "STATIC_ROOT", None)
if root and os.path.isdir(root) and not any("whitenoise" in m for m in settings.MIDDLEWARE):
    application = WhiteNoise(application, root=str(root), prefix=(settings.STATIC_URL or "/static/"))
`}
	return steps
}

func detectMigrate(texts map[string]string, exists map[string]bool, dir string) []string {
	under := func(prefix string) bool {
		for name := range exists {
			if strings.HasPrefix(name, path.Join(dir, prefix)+"/") {
				return true
			}
		}
		return false
	}
	switch {
	case under("prisma/migrations"):
		return []string{"npx", "prisma", "migrate", "deploy"}
	case exists[path.Join(dir, "alembic.ini")]:
		return []string{"alembic", "upgrade", "head"}
	case exists[path.Join(dir, "config/application.rb")] && under("db/migrate"):
		return []string{"bundle", "exec", "rails", "db:migrate"}
	case exists[path.Join(dir, "artisan")]:
		return []string{"php", "artisan", "migrate", "--force"}
	case exists[path.Join(dir, "manage.py")]:
		return []string{"python", "manage.py", "migrate", "--noinput"}
	}
	return nil
}

var pyRequires = regexp.MustCompile(`requires-python\s*=\s*"[^"]*"`)
var goVersionLine = regexp.MustCompile(`(?m)^go (1\.[0-9]{1,2})`)

func (r *flowRecipe) golang(texts map[string]string, dir, guess string) (string, error) {
	version := "1.25"
	if m := goVersionLine.FindStringSubmatch(texts[path.Join(dir, "go.mod")]); m != nil {
		if n, _ := strconv.Atoi(strings.TrimPrefix(m[1], "1.")); n >= 21 {
			version = m[1]
		}
	}
	var mains []string
	for _, name := range flowComponentFiles(texts, dir) {
		if path.Ext(name) == ".go" && !strings.HasSuffix(name, "_test.go") && regexp.MustCompile(`(?m)^package main\b`).MatchString(texts[name]) && strings.Contains(texts[name], "func main()") && !strings.Contains(name, "example") {
			rel := strings.TrimPrefix(path.Dir(name), dir)
			rel = "./" + strings.Trim(rel, "/")
			if !slices.Contains(mains, rel) {
				mains = append(mains, rel)
			}
		}
	}
	if len(mains) == 0 {
		return "", errors.New("This Go module has no main package. Choose the application folder in Workflow settings.")
	}
	if len(mains) > 1 {
		r.Notes = append(r.Notes, "Found "+strconv.Itoa(len(mains))+" Go programs. This recipe builds "+mains[0]+".")
	}
	r.Dockerfile = "FROM golang:" + version + " AS build\nWORKDIR /src\nCOPY go.* ./\nRUN go mod download\nCOPY . .\nRUN CGO_ENABLED=0 go build -trimpath -o /out/app " + mains[0] + "\n\nFROM debian:stable-slim\nWORKDIR /app\nCOPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt\nCOPY --from=build /src /app\nCOPY --from=build /out/app /usr/local/bin/app\nUSER nobody\nCMD [\"app\"]\n"
	return guess, nil
}

var javaVersion = regexp.MustCompile(`(?:<java\.version>|<maven\.compiler\.release>|<maven\.compiler\.target>|<release>|JavaLanguageVersion\.of\(|(?:source|target)Compatibility\s*=\s*(?:JavaVersion\.VERSION_)?['"]?)\s*(?:1\.)?([0-9]{1,2})`)

func (r *flowRecipe) java(texts map[string]string, exists map[string]bool, dir, build string) error {
	at := func(name string) string { return path.Join(dir, name) }
	version := "21"
	for _, name := range []string{"pom.xml", "build.gradle", "build.gradle.kts"} {
		if m := javaVersion.FindStringSubmatch(texts[at(name)]); m != nil {
			n, _ := strconv.Atoi(m[1])
			switch {
			case n > 21:
				version = "25"
			case n > 0 && n <= 17:
				version = "17"
			}
		}
	}
	out, stage := "target", "FROM maven:3-eclipse-temurin-"+version+" AS build\nWORKDIR /src\nCOPY . .\nRUN mvn -B -ntp -DskipTests package\n"
	if build == "gradle" {
		out = "build/libs"
		stage = "FROM gradle:jdk" + version + " AS build\nWORKDIR /src\nCOPY . .\nRUN gradle --no-daemon -x test build\n"
		if exists[at("gradlew")] && exists[at("gradle/wrapper/gradle-wrapper.jar")] {
			stage = "FROM eclipse-temurin:" + version + "-jdk AS build\nWORKDIR /src\nCOPY . .\nRUN chmod +x gradlew && ./gradlew --no-daemon -x test build\n"
		}
	}
	if r.Port == 0 {
		r.Port = 8080
	}
	if r.Health == "" && strings.Contains(texts[at("pom.xml")]+texts[at("build.gradle")]+texts[at("build.gradle.kts")], "spring-boot-starter-actuator") {
		r.Health = "/actuator/health"
	}
	r.Dockerfile = stage + "RUN cp \"$(ls -S " + out + "/*.jar | grep -vE '(sources|javadoc|plain|original)' | head -n 1)\" /app.jar\n\nFROM eclipse-temurin:" + version + "-jre\nWORKDIR /app\nCOPY --from=build /app.jar app.jar\nUSER nobody\nCMD [\"java\", \"-XX:MaxRAMPercentage=75\", \"-jar\", \"app.jar\"]\n"
	return nil
}

func (r *flowRecipe) dotnet(texts map[string]string, dir string) error {
	project := ""
	for _, name := range flowComponentFiles(texts, dir) {
		if strings.HasSuffix(name, "proj") && isFlowDotnet(name) && (project == "" || strings.Contains(texts[name], "Sdk.Web") && !strings.Contains(texts[project], "Sdk.Web")) {
			project = name
		}
	}
	if project == "" {
		return errors.New("Choose the folder with the .NET project file in Workflow settings.")
	}
	version := "10.0"
	if m := regexp.MustCompile(`<TargetFrameworks?>net([0-9]{1,2}\.0)`).FindStringSubmatch(texts[project]); m != nil {
		version = m[1]
	}
	name := strings.TrimSuffix(path.Base(project), path.Ext(project))
	if m := regexp.MustCompile(`<AssemblyName>([A-Za-z0-9_.-]+)</AssemblyName>`).FindStringSubmatch(texts[project]); m != nil {
		name = m[1]
	}
	runtime := "aspnet"
	if !strings.Contains(texts[project], "Sdk.Web") {
		runtime = "runtime"
	} else if r.Port == 0 {
		r.Port = 8080
	}
	// Project references can point outside the application folder.
	rel := strings.TrimPrefix(strings.TrimPrefix(project, path.Clean(dir)), "/")
	if strings.Contains(texts[project], `Include="..`) {
		r.Context, r.File, rel = ".", "Dockerfile", project
		r.Notes = append(r.Notes, "The project references sibling folders, so the whole repository is the build context.")
	}
	env := ""
	if r.Port > 0 {
		env = "ENV ASPNETCORE_HTTP_PORTS=" + strconv.Itoa(r.Port) + "\n"
	}
	r.Dockerfile = "FROM mcr.microsoft.com/dotnet/sdk:" + version + " AS build\nWORKDIR /src\nCOPY . .\nRUN dotnet publish " + dockerShell(rel) + " -c Release -o /out\n\nFROM mcr.microsoft.com/dotnet/" + runtime + ":" + version + "\nWORKDIR /app\nCOPY --from=build /out .\n" + env + "USER $APP_UID\nENTRYPOINT " + dockerJSON("dotnet", name+".dll") + "\n"
	return nil
}
func dockerShell(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (r *flowRecipe) ruby(texts map[string]string, exists map[string]bool, dir string) error {
	at := func(name string) string { return path.Join(dir, name) }
	start := ""
	switch {
	case exists[at("config/application.rb")]:
		if r.Port == 0 {
			r.Port = 3000
		}
		start = dockerJSON("bundle", "exec", "rails", "server", "-b", "0.0.0.0", "-p", strconv.Itoa(r.Port))
	case exists[at("config.ru")]:
		if r.Port == 0 {
			r.Port = 9292
		}
		start = dockerJSON("bundle", "exec", "rackup", "--host", "0.0.0.0", "--port", strconv.Itoa(r.Port))
	default:
		for _, name := range []string{"app.rb", "main.rb", "server.rb"} {
			if exists[at(name)] {
				start = dockerJSON("bundle", "exec", "ruby", name)
				break
			}
		}
	}
	if start == "" {
		return errors.New("Drydock could not tell how this Ruby app starts. Ask Chat to draft a Dockerfile.")
	}
	version := "3.4"
	if m := regexp.MustCompile(`3\.[0-9]`).FindString(texts[at(".ruby-version")]); m != "" {
		version = m
	}
	r.Dockerfile = "FROM ruby:" + version + "\nWORKDIR /app\nCOPY . .\nRUN bundle config set --local without 'development test' && bundle install\nENV RACK_ENV=production RAILS_ENV=production RAILS_LOG_TO_STDOUT=1\nCMD " + start + "\n"
	return nil
}
func (r *flowRecipe) php(exists map[string]bool, dir string) {
	root := "/var/www/html"
	if exists[path.Join(dir, "public/index.php")] {
		root += "/public"
	}
	install := ""
	if exists[path.Join(dir, "composer.json")] {
		install = "COPY --from=composer:2 /usr/bin/composer /usr/bin/composer\nRUN apt-get update && apt-get install -y --no-install-recommends unzip git && composer install --no-dev --no-interaction --optimize-autoloader\n"
	}
	r.Port = 80
	r.Dockerfile = "FROM php:8.4-apache\nENV APACHE_DOCUMENT_ROOT=" + root + "\nRUN a2enmod rewrite && docker-php-ext-install pdo_mysql && sed -ri 's!/var/www/html!${APACHE_DOCUMENT_ROOT}!g' /etc/apache2/sites-available/*.conf\nWORKDIR /var/www/html\nCOPY . .\n" + install + "RUN chown -R www-data:www-data /var/www/html\nEXPOSE 80\n"
}
func (r *flowRecipe) rust(texts map[string]string, dir string) error {
	m := regexp.MustCompile(`(?m)^\s*name\s*=\s*"([a-zA-Z0-9_-]+)"`).FindStringSubmatch(texts[path.Join(dir, "Cargo.toml")])
	if m == nil || strings.Contains(texts[path.Join(dir, "Cargo.toml")], "[workspace]") {
		return errors.New("Choose the crate to deploy in Workflow settings, or ask Chat to draft a Dockerfile for this workspace.")
	}
	r.Dockerfile = "FROM rust:1 AS build\nWORKDIR /src\nCOPY . .\nRUN cargo build --release --locked || cargo build --release\n\nFROM debian:stable-slim\nWORKDIR /app\nCOPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt\nCOPY --from=build /src/target/release/" + m[1] + " /usr/local/bin/app\nUSER nobody\nCMD [\"app\"]\n"
	return nil
}
func (r *flowRecipe) elixir(texts map[string]string, dir string) error {
	m := regexp.MustCompile(`app:\s*:([a-z0-9_]+)`).FindStringSubmatch(texts[path.Join(dir, "mix.exs")])
	if m == nil {
		return errNoRecipe
	}
	if r.Port == 0 {
		r.Port = 4000
	}
	r.Dockerfile = "FROM elixir:1.19 AS build\nENV MIX_ENV=prod\nWORKDIR /src\nCOPY . .\nRUN mix local.hex --force && mix local.rebar --force && mix deps.get --only prod && mix compile\nRUN mix help assets.deploy >/dev/null 2>&1 && mix assets.deploy || true\nRUN mix release\n\nFROM elixir:1.19-slim\nWORKDIR /app\nCOPY --from=build /src/_build/prod/rel/" + m[1] + " ./\nENV PHX_SERVER=true\nUSER nobody\nCMD " + dockerJSON("/app/bin/"+m[1], "start") + "\n"
	return nil
}

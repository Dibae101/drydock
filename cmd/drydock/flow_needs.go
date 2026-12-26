package main

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// A need is a setting the source reads without a default. The app cannot start
// until someone supplies it, so Drydock asks once, by name, with the file that
// reads it. Everything else it finds is only a suggestion.
type flowNeed struct{ Name, Type, File string }

var needPatterns = []*regexp.Regexp{
	// python-decouple and django-environ
	regexp.MustCompile(`\bconfig\(\s*['"]([A-Z][A-Z0-9_]{1,63})['"]\s*((?:,[^()]*(?:\([^()]*\)[^()]*)*)?)\)`),
	regexp.MustCompile(`\benv(?:\.(?:str|int|bool|url|list|db|float))?\(\s*['"]([A-Z][A-Z0-9_]{1,63})['"]\s*((?:,[^()]*)?)\)`),
	regexp.MustCompile(`(?m)os\.environ\[\s*['"]([A-Z][A-Z0-9_]{1,63})['"]\s*\]()[ \t]*(?:[^=\s]|==|$)`),
	regexp.MustCompile(`ENV\.fetch\(\s*['"]([A-Z][A-Z0-9_]{1,63})['"]\s*()\)`),
	regexp.MustCompile(`env::var\(\s*"([A-Z][A-Z0-9_]{1,63})"\s*\)()\s*\.(?:expect|unwrap)\(`),
	regexp.MustCompile(`System\.fetch_env!\(\s*"([A-Z][A-Z0-9_]{1,63})"\s*()\)`),
}
var needSpring = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]{1,63})\}`)
var envExample = regexp.MustCompile(`(?i)^\.?env([._-][a-z]+)*[._-](example|sample|template|dist|defaults?)$`)

func isEnvExample(name string) bool { return envExample.MatchString(path.Base(name)) }

// Drydock supplies these itself or through a managed service.
var needSupplied = map[string][]string{
	"":         {"PORT", "HOST", "NODE_ENV", "PATH", "HOME", "RAILS_ENV", "RACK_ENV", "DJANGO_SETTINGS_MODULE"},
	"postgres": {"DATABASE_URL", "POSTGRES_URL", "PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "POSTGRES_HOST", "POSTGRES_PORT", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "DB_HOST", "DB_PORT", "DB_USER", "DB_USERNAME", "DB_PASSWORD", "DB_NAME", "DB_DATABASE"},
	"mysql":    {"DATABASE_URL", "MYSQL_URL", "MYSQL_HOST", "MYSQL_PORT", "MYSQL_USER", "MYSQL_PASSWORD", "MYSQL_DATABASE", "DB_HOST", "DB_PORT", "DB_USER", "DB_USERNAME", "DB_PASSWORD", "DB_NAME", "DB_DATABASE"},
	"redis":    {"REDIS_URL", "REDIS_HOST", "REDIS_PORT"},
	"mongodb":  {"MONGO_URL", "MONGODB_URI", "MONGO_HOST"},
}

func detectNeeds(texts map[string]string, component string) []flowNeed {
	found := map[string]flowNeed{}
	optional := map[string]bool{}
	for _, name := range flowComponentFiles(texts, component) {
		if !flowCodeFile(name) || strings.Contains(path.Base(name), "compose") || strings.Contains(name, ".github/") {
			continue
		}
		text := texts[name]
		add := func(key, args string) {
			if strings.Contains(args, "default") || strings.HasPrefix(strings.TrimSpace(args), ",") && !strings.Contains(args, "=") {
				optional[key] = true
				return
			}
			if _, ok := found[key]; ok || len(found) >= 40 {
				return
			}
			kind := "text"
			switch {
			case strings.Contains(args, "cast=int") || strings.Contains(args, "cast=float"):
				kind = "number"
			case strings.Contains(args, "cast=bool"):
				kind = "yes or no"
			}
			found[key] = flowNeed{key, kind, name}
		}
		for _, pattern := range needPatterns {
			for _, m := range pattern.FindAllStringSubmatch(text, 80) {
				add(m[1], m[2])
			}
		}
		if base := path.Base(name); strings.HasPrefix(base, "application") && !strings.Contains(base, "-") {
			for _, m := range needSpring.FindAllStringSubmatch(text, 80) {
				add(m[1], "")
			}
		}
	}
	var needs []flowNeed
	for _, key := range sortedKeys(found) {
		if !optional[key] && !slices.Contains(needSupplied[""], key) {
			needs = append(needs, found[key])
		}
	}
	return needs
}

func (c flowConfig) supplies(name string) bool {
	if _, ok := c.Env[name]; ok {
		return true
	}
	for _, s := range c.Services {
		if slices.Contains(needSupplied[s], name) {
			return true
		}
	}
	return false
}

// openNeeds lists what the user still has to provide. A name already saved for
// this environment is satisfied even when its value now lives only on the
// server.
func (d *flowData) openNeeds() []flowNeed {
	out := []flowNeed{}
	if d.Recipe == nil {
		return out
	}
	for _, n := range d.Recipe.Needs {
		if !d.Config.supplies(n.Name) && !slices.Contains(d.SecretNames, n.Name) && !slices.Contains(d.Skipped, n.Name) {
			out = append(out, n)
		}
	}
	return out
}

// Common imports whose package has another name. A missing one is the most
// frequent reason a Python app builds and then fails to start.
var pyPackages = map[string]string{"decouple": "python-decouple", "dotenv": "python-dotenv", "PIL": "Pillow", "yaml": "PyYAML", "cv2": "opencv-python-headless", "psycopg2": "psycopg2-binary", "psycopg": "psycopg[binary]", "MySQLdb": "mysqlclient", "bs4": "beautifulsoup4", "environ": "django-environ", "dj_database_url": "dj-database-url", "whitenoise": "whitenoise", "rest_framework": "djangorestframework", "corsheaders": "django-cors-headers", "jwt": "PyJWT", "sklearn": "scikit-learn", "requests": "requests", "stripe": "stripe", "boto3": "boto3", "redis": "redis", "celery": "celery", "pydantic_settings": "pydantic-settings", "multipart": "python-multipart", "flask_sqlalchemy": "Flask-SQLAlchemy", "flask_cors": "Flask-Cors", "flask_login": "Flask-Login", "flask_migrate": "Flask-Migrate"}
var pyImport = regexp.MustCompile(`(?m)^(?:from|import) ([a-zA-Z_][a-zA-Z0-9_]*)`)

func missingPyPackages(texts map[string]string, component, declared string) []string {
	norm := func(s string) string { return strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(s)) }
	declared = norm(declared)
	var out []string
	for _, name := range flowComponentFiles(texts, component) {
		if path.Ext(name) != ".py" || !flowCodeFile(name) {
			continue
		}
		for _, m := range pyImport.FindAllStringSubmatch(texts[name], 200) {
			pkg, ok := pyPackages[m[1]]
			if !ok || slices.Contains(out, pkg) {
				continue
			}
			base, _, _ := strings.Cut(norm(pkg), "[")
			if strings.Contains(declared, strings.TrimSuffix(base, "-binary")) {
				continue
			}
			local := false
			for file := range texts {
				local = local || strings.HasSuffix(file, "/"+m[1]+".py") || file == m[1]+".py" || strings.HasSuffix(path.Dir(file), m[1]) && path.Base(file) == "__init__.py"
			}
			if !local {
				out = append(out, pkg)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Databases used by the source, taken from its own compose file or drivers.
func detectServices(texts map[string]string, component string) []string {
	hits := map[string]bool{}
	images := map[string]*regexp.Regexp{
		"postgres": regexp.MustCompile(`(?m)image:\s*["']?(?:[a-z0-9./-]*/)?(?:postgres|postgis|pgvector)[:"'\s]`),
		"mysql":    regexp.MustCompile(`(?m)image:\s*["']?(?:[a-z0-9./-]*/)?(?:mysql|mariadb)[:"'\s]`),
		"redis":    regexp.MustCompile(`(?m)image:\s*["']?(?:[a-z0-9./-]*/)?(?:redis|valkey)[:"'\s]`),
		"mongodb":  regexp.MustCompile(`(?m)image:\s*["']?(?:[a-z0-9./-]*/)?mongo[:"'\s]`),
	}
	for name, text := range texts {
		if strings.Contains(path.Base(name), "compose") {
			for id, pattern := range images {
				hits[id] = hits[id] || pattern.MatchString(text+"\n")
			}
		}
		if path.Base(name) == "schema.prisma" && strings.HasPrefix(name, strings.TrimPrefix(component+"/", "./")) {
			hits["postgres"] = hits["postgres"] || strings.Contains(text, `"postgresql"`)
			hits["mysql"] = hits["mysql"] || strings.Contains(text, `"mysql"`)
			hits["mongodb"] = hits["mongodb"] || strings.Contains(text, `"mongodb"`)
		}
	}
	var out []string
	for _, id := range shipServices {
		if hits[id] {
			out = append(out, id)
		}
	}
	return out
}

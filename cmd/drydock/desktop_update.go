package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
)

var desktopTag = regexp.MustCompile(`^desktop-v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$`)

const desktopReleaseURL = "https://github.com/Dibae101/drydock/releases"

func desktopReleaseNumber(tag string) (int64, bool) {
	m := desktopTag.FindStringSubmatch(tag)
	if m == nil {
		return 0, false
	}
	a, _ := strconv.ParseInt(m[1], 10, 64)
	b, _ := strconv.ParseInt(m[2], 10, 64)
	c, _ := strconv.ParseInt(m[3], 10, 64)
	return (a*10000+b)*10000 + c, true
}

func registerDesktopUpdate(mux *http.ServeMux, client *http.Client) {
	mux.HandleFunc("GET /api/desktop/update", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
			http.Error(w, "Open Drydock Settings to check for updates.", http.StatusForbidden)
			return
		}
		var releases []struct {
			Tag   string `json:"tag_name"`
			Draft bool
		}
		if err := getGitHub(r, client, "Dibae101/drydock/releases?per_page=30", &releases); err != nil {
			http.Error(w, "Could not check GitHub for updates right now.", http.StatusBadGateway)
			return
		}
		newest, tag := int64(-1), ""
		for _, release := range releases {
			n, ok := desktopReleaseNumber(release.Tag)
			if ok && !release.Draft && n > newest {
				newest, tag = n, release.Tag
			}
		}
		version := effectiveDesktopVersion(desktopVersion, localDesktopVersion)
		current, comparisonKnown := desktopReleaseNumber("desktop-v" + version)
		available := comparisonKnown && tag != "" && newest > current
		url := desktopReleaseURL
		if available {
			url += "/tag/" + tag
		}
		conversationJSON(w, map[string]any{"current": version, "latest": tag, "available": available, "comparisonKnown": comparisonKnown, "url": url, "desktop": desktopSecret != ""})
	})
}

// Release builds set desktopVersion. Local builds can include the package version
// but keep their distinct local marker, rather than appearing to be a release.
var localDesktopVersion string
var runningBuildID string

func executableBuildID() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, (256<<20)+1))
	if err != nil || n == 0 || n > 256<<20 {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

func effectiveDesktopVersion(release, local string) string {
	if release == "dev" && local != "" {
		return local
	}
	return release
}

func registerDesktopBuild(mux *http.ServeMux, release, localVersion, buildID string) {
	mux.HandleFunc("GET /api/desktop/build", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return
		}
		version, local := effectiveDesktopVersion(release, localVersion), release == "dev"
		id := buildID
		if !local {
			id = ""
		}
		conversationJSON(w, map[string]any{"version": version, "local": local, "build": id})
	})
}

package main

import (
	"net/http"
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
		current, isRelease := desktopReleaseNumber("desktop-v" + desktopVersion)
		url := desktopReleaseURL
		if tag != "" {
			url += "/tag/" + tag
		}
		conversationJSON(w, map[string]any{"current": desktopVersion, "latest": tag, "available": tag != "" && (!isRelease || newest > current), "url": url, "desktop": desktopSecret != ""})
	})
}

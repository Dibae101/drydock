package main

import (
	"archive/tar"
	"bytes"
	"embed"
	"encoding/base64"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed all:release_assets all:simple_steps_assets
var registeredReleaseAssets embed.FS

func releaseBootstrapCommand(root string) string {
	script, err := registeredReleaseAssets.ReadFile(root + "/bootstrap-install.sh")
	if err != nil {
		panic(err)
	}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	err = fs.WalkDir(registeredReleaseAssets, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == root+"/bootstrap-install.sh" {
			return err
		}
		data, err := registeredReleaseAssets.ReadFile(path)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: strings.TrimPrefix(path, root+"/"), Mode: 0644, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		panic(err)
	}
	if err := tw.Close(); err != nil {
		panic(err)
	}
	payload := base64.StdEncoding.EncodeToString(archive.Bytes())
	return fmt.Sprintf(`/bin/bash -se <<'DRYDOCK_APPROVED_RELEASE'
set -o pipefail
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
cat > "$tmp" <<'DRYDOCK_BOOTSTRAP'
%s
DRYDOCK_BOOTSTRAP
cat <<'DRYDOCK_RECIPES' | /bin/bash "$tmp" 2>&1 | /usr/bin/awk 'NR <= 115 {print; fflush()}'
%s
DRYDOCK_RECIPES
DRYDOCK_APPROVED_RELEASE
`, script, payload)
}

// drydock-static-assemble converts a reviewed GitHub archive on stdin into
// a deterministic static filesystem tar on stdout. It never runs source code.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"drydock/internal/sourcebuild"
)

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: drydock-static-assemble <reviewed-commit> < archive.zip > site.tar")
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, (16<<20)+1))
	if err != nil {
		return err
	}
	artifact, err := sourcebuild.AssembleStaticArchive(data, os.Args[1])
	if err != nil {
		return err
	}
	if _, err := os.Stdout.Write(artifact.Tar); err != nil {
		return err
	}
	return json.NewEncoder(os.Stderr).Encode(struct {
		Revision, Digest, IndexDigest string
		Files                         []string
	}{artifact.Revision, artifact.Digest, artifact.IndexDigest, artifact.Files})
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

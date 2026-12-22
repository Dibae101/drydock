// drydock-static-rootfs assembles a scratch filesystem without running source.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"drydock/internal/sourcebuild"
)

func readBounded(r io.Reader, max int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(r, max+1))
	if err == nil && int64(len(content)) > max {
		return nil, errors.New("input is too large")
	}
	return content, err
}

func run() error {
	if len(os.Args) != 4 {
		return errors.New("usage: drydock-static-rootfs <commit> <trusted-linux-runtime> <expected-runtime-digest> < archive.zip > rootfs.tar")
	}
	f, err := os.Open(os.Args[2])
	if err != nil {
		return err
	}
	defer f.Close()
	runtime, err := readBounded(f, sourcebuild.StaticRuntimeLimit)
	if err != nil {
		return err
	}
	input, err := readBounded(os.Stdin, 16<<20)
	if err != nil {
		return err
	}
	fs, err := sourcebuild.AssembleStaticRootFS(input, os.Args[1], runtime, os.Args[3])
	if err != nil {
		return err
	}
	if _, err := os.Stdout.Write(fs.Tar); err != nil {
		return err
	}
	return json.NewEncoder(os.Stderr).Encode(struct{ Revision, SourceDigest, RuntimeDigest, RootFSDigest string }{
		fs.Revision, fs.SourceDigest, fs.RuntimeDigest, fs.RootFSDigest,
	})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

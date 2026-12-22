package sourcebuild

import (
	"archive/tar"
	"bytes"
	"debug/elf"
	"errors"
	"io"
)

const StaticEntrypoint = "/drydock-static-serve"
const StaticRuntimeLimit = 16 << 20

type StaticRootFS struct {
	SourceDigest, RuntimeDigest, RootFSDigest string
	Revision                                  string
	Tar                                       []byte
}

// AssembleStaticRootFS copies a reviewed static source tree and an
// operator-provided, pinned Linux runtime into a deterministic root filesystem.
// The expected runtime digest must come from trusted configuration, never from
// the repository. This function does not import, execute, or deploy an image.
func AssembleStaticRootFS(zipData []byte, revision string, runtime []byte, expectedRuntime string) (StaticRootFS, error) {
	if len(runtime) == 0 || len(runtime) > StaticRuntimeLimit || hash(runtime) != expectedRuntime {
		return StaticRootFS{}, errors.New("static runtime does not match its trusted digest or size limit")
	}
	program, err := elf.NewFile(bytes.NewReader(runtime))
	if err != nil {
		return StaticRootFS{}, errors.New("static runtime must be a Linux amd64 executable")
	}
	if program.Machine != elf.EM_X86_64 || program.Type != elf.ET_EXEC {
		return StaticRootFS{}, errors.New("static runtime must be a Linux amd64 executable")
	}
	for _, ph := range program.Progs {
		if ph.Type == elf.PT_INTERP || ph.Type == elf.PT_DYNAMIC {
			return StaticRootFS{}, errors.New("static runtime cannot require a dynamic loader")
		}
	}
	source, err := AssembleStaticArchive(zipData, revision)
	if err != nil {
		return StaticRootFS{}, err
	}
	var out bytes.Buffer
	tw := tar.NewWriter(&out)
	if err := tw.WriteHeader(&tar.Header{Name: StaticEntrypoint[1:], Mode: 0555, Size: int64(len(runtime))}); err != nil {
		return StaticRootFS{}, err
	}
	if _, err := tw.Write(runtime); err != nil {
		return StaticRootFS{}, err
	}
	tr := tar.NewReader(bytes.NewReader(source.Tar))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return StaticRootFS{}, err
		}
		if err := tw.WriteHeader(h); err != nil {
			return StaticRootFS{}, err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return StaticRootFS{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return StaticRootFS{}, err
	}
	return StaticRootFS{
		SourceDigest: source.Digest, RuntimeDigest: expectedRuntime, RootFSDigest: hash(out.Bytes()),
		Revision: revision, Tar: out.Bytes(),
	}, nil
}

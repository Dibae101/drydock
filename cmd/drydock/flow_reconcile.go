package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"strings"
)

type flowChange struct {
	Path, Before, After string
}
type flowInspection struct {
	Hash    string
	Changes []flowChange
	Config  *flowConfig
}

func (p *flowProject) inspectDeploy() (flowInspection, error) {
	var v flowInspection
	expected := p.renderDeploy()
	if len(p.Deploy) == 0 || len(p.Deploy) != len(expected) {
		return v, errChanged
	}
	for _, f := range p.Deploy {
		if !strings.HasPrefix(f.Path, "deploy/") || digestString(string(expected[f.Path])) != f.Hash {
			return v, errChanged
		}
		data, e := readFlow(p.dir, f.Path, 512<<10)
		hash := digestString(string(data))
		if errors.Is(e, fs.ErrNotExist) {
			hash = "missing"
		} else if e != nil {
			return v, e
		}
		if hash == f.Hash {
			continue
		}
		v.Changes = append(v.Changes, flowChange{f.Path, f.Hash, hash})
		if strings.HasSuffix(f.Path, "/settings.json") {
			var c flowConfig
			d := json.NewDecoder(bytes.NewReader(data))
			d.DisallowUnknownFields()
			if d.Decode(&c) == nil && d.Decode(new(any)) == io.EOF && p.validate(c) == nil {
				v.Config = &c
			}
		}
	}
	v.Hash = digestString(string(prettyFlow(v.Changes)))
	if len(v.Changes) != 1 {
		v.Config = nil
	}
	return v, nil
}
func (p *flowProject) reconcile(in flowInput) error {
	if p.Active != "" || p.Version != in.Version {
		return errChanged
	}
	v, e := p.inspectDeploy()
	if e != nil {
		return e
	}
	if v.Hash != in.Hash || len(v.Changes) == 0 {
		return errChanged
	}
	c := p.Config
	switch in.Kind {
	case "adopt":
		if v.Config == nil {
			return errChanged
		}
		c = *v.Config
	case "restore":
	default:
		return errChanged
	}
	for _, f := range v.Changes {
		if f.After == "missing" {
			continue
		}
		data, e := readFlow(p.dir, f.Path, 512<<10)
		if e != nil || digestString(string(data)) != f.After {
			return errChanged
		}
		if e = writeFlow(p.dir, ".internal/recovered/"+v.Hash+"/"+f.Path, data); e != nil {
			return e
		}
	}
	return p.configure(c, "restore")
}

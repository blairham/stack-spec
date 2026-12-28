// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// Decode strictly decodes one stack document. name is used only to locate
// errors. Every problem found is returned in one [*ValidationError]; an empty
// document is a problem, since a stack needs services.
func Decode(name string, data []byte) (*Stack, error) {
	r := strictyaml.NewReader(name)
	root := r.Parse(data)
	if root == nil && len(r.Problems) == 0 {
		r.Errorf(nil, "", "the stack file is empty")
	}
	var s *Stack
	if root != nil {
		s = decodeStack(r, root)
	}
	if err := problemsError(r); err != nil {
		return nil, err
	}
	return s, nil
}

func decodeStack(r *strictyaml.Reader, n *yaml.Node) *Stack {
	s := &Stack{Services: map[string]Service{}}
	fields := map[string]strictyaml.Field{
		"apiVersion": func(v *yaml.Node, p string) { s.Version = r.String(v, p) },
		"name":       func(v *yaml.Node, p string) { s.Name = r.String(v, p) },
		"services": func(v *yaml.Node, p string) {
			r.Entries(v, p, func(key string, _, sv *yaml.Node, sp string) {
				s.Services[key] = decodeService(r, sv, sp)
			})
		},
	}
	addBlockFields(r, fields, func(k BlockKind, b Block) { s.Blocks = setBlock(s.Blocks, k, b) })
	r.Mapping(n, "", fields)
	s.locs = locations(r)
	return s
}

// addBlockFields accepts each known engine block kind as a key.
func addBlockFields(r *strictyaml.Reader, fields map[string]strictyaml.Field, set func(BlockKind, Block)) {
	for _, kind := range BlockKinds() {
		fields[string(kind)] = func(v *yaml.Node, p string) {
			if v.Kind != yaml.MappingNode {
				r.Errorf(v, p, "must be a mapping")
				return
			}
			set(kind, Block{
				kind: kind,
				path: p,
				loc:  Location{File: r.File, Line: v.Line, Column: v.Column},
				raw:  v,
			})
		}
	}
}

func decodeService(r *strictyaml.Reader, n *yaml.Node, path string) Service {
	var svc Service
	fields := map[string]strictyaml.Field{
		"image":       func(v *yaml.Node, p string) { svc.Image = r.String(v, p) },
		"build":       func(v *yaml.Node, p string) { svc.Build = decodeBuild(r, v, p) },
		"entrypoint":  func(v *yaml.Node, p string) { svc.Entrypoint = decodeCommand(r, v, p) },
		"command":     func(v *yaml.Node, p string) { svc.Command = decodeCommand(r, v, p) },
		"environment": func(v *yaml.Node, p string) { svc.Environment = r.StringMap(v, p) },
		"fsGroup":     func(v *yaml.Node, p string) { g := r.Int(v, p); svc.FSGroup = &g },
		"files":       func(v *yaml.Node, p string) { svc.Files = decodeFiles(r, v, p) },
		keyInit:       func(v *yaml.Node, p string) { svc.Init = decodeContainers(r, v, p) },
		keySidecars:   func(v *yaml.Node, p string) { svc.Sidecars = decodeContainers(r, v, p) },
		"ports":       func(v *yaml.Node, p string) { svc.Ports = decodePorts(r, v, p) },
		"secrets": func(v *yaml.Node, p string) {
			svc.Secrets = map[string]SecretRef{}
			r.Entries(v, p, func(key string, _, sv *yaml.Node, sp string) {
				var ref SecretRef
				r.Mapping(sv, sp, map[string]strictyaml.Field{
					"ref":  func(v *yaml.Node, p string) { ref.Ref = r.String(v, p) },
					"key":  func(v *yaml.Node, p string) { ref.Key = r.String(v, p) },
					"file": func(v *yaml.Node, p string) { ref.File = r.String(v, p) },
					"mode": func(v *yaml.Node, p string) { m := r.Int(v, p); ref.Mode = &m },
				})
				svc.Secrets[key] = ref
			})
		},
		"volumes": func(v *yaml.Node, p string) {
			svc.Volumes = []Volume{}
			r.Sequence(v, p, func(_ int, vv *yaml.Node, vp string) {
				var vol Volume
				r.Mapping(vv, vp, map[string]strictyaml.Field{
					"type":     func(v *yaml.Node, p string) { vol.Type = VolumeType(r.String(v, p)) },
					"source":   func(v *yaml.Node, p string) { vol.Source = r.String(v, p) },
					"target":   func(v *yaml.Node, p string) { vol.Target = r.String(v, p) },
					"readOnly": func(v *yaml.Node, p string) { vol.ReadOnly = r.Bool(v, p) },
					"tmpfs": func(v *yaml.Node, p string) {
						r.Mapping(v, p, map[string]strictyaml.Field{
							"size": func(v *yaml.Node, p string) { vol.Size = r.String(v, p) },
						})
					},
				})
				svc.Volumes = append(svc.Volumes, vol)
			})
		},
		"dependsOn": func(v *yaml.Node, p string) {
			svc.DependsOn = map[string]Dependency{}
			r.Entries(v, p, func(key string, _, dv *yaml.Node, dp string) {
				var dep Dependency
				r.Mapping(dv, dp, map[string]strictyaml.Field{
					"condition": func(v *yaml.Node, p string) { dep.Condition = Condition(r.String(v, p)) },
				})
				svc.DependsOn[key] = dep
			})
		},
		"readiness": func(v *yaml.Node, p string) { svc.Readiness = decodeReadiness(r, v, p) },
		"resources": func(v *yaml.Node, p string) { svc.Resources = decodeResources(r, v, p) },
		"replicas": func(v *yaml.Node, p string) {
			n := r.Int(v, p)
			svc.Replicas = &n
		},
	}
	addBlockFields(r, fields, func(k BlockKind, b Block) { svc.Blocks = setBlock(svc.Blocks, k, b) })
	r.Mapping(n, path, fields)
	return svc
}

func decodeBuild(r *strictyaml.Reader, n *yaml.Node, path string) *Build {
	b := &Build{}
	r.Mapping(n, path, map[string]strictyaml.Field{
		"context":    func(v *yaml.Node, p string) { b.Context = r.String(v, p) },
		"dockerfile": func(v *yaml.Node, p string) { b.Dockerfile = r.String(v, p) },
		"target":     func(v *yaml.Node, p string) { b.Target = r.String(v, p) },
		"args":       func(v *yaml.Node, p string) { b.Args = r.StringMap(v, p) },
	})
	return b
}

// decodePort reads a port: a bare number is the container port.
func decodePort(r *strictyaml.Reader, n *yaml.Node, path string) Port {
	if n.Kind == yaml.ScalarNode {
		return Port{Container: r.Int(n, path)}
	}
	var port Port
	r.Mapping(n, path, map[string]strictyaml.Field{
		"name":      func(v *yaml.Node, p string) { port.Name = r.String(v, p) },
		"container": func(v *yaml.Node, p string) { port.Container = r.Int(v, p) },
		"host":      func(v *yaml.Node, p string) { port.Host = r.Int(v, p) },
		"protocol":  func(v *yaml.Node, p string) { port.Protocol = Protocol(r.String(v, p)) },
	})
	return port
}

func decodeReadiness(r *strictyaml.Reader, n *yaml.Node, path string) *Readiness {
	rd := &Readiness{}
	probePort := func(v *yaml.Node, p string) string {
		if v.Kind == yaml.ScalarNode && v.Tag == "!!int" {
			return strconv.Itoa(r.Int(v, p))
		}
		return r.String(v, p)
	}
	r.Mapping(n, path, map[string]strictyaml.Field{
		"http": func(v *yaml.Node, p string) {
			h := &HTTPProbe{}
			r.Mapping(v, p, map[string]strictyaml.Field{
				"port": func(v *yaml.Node, p string) { h.Port = probePort(v, p) },
				"path": func(v *yaml.Node, p string) { h.Path = r.String(v, p) },
			})
			rd.HTTP = h
		},
		"tcp": func(v *yaml.Node, p string) {
			t := &TCPProbe{}
			r.Mapping(v, p, map[string]strictyaml.Field{
				"port": func(v *yaml.Node, p string) { t.Port = probePort(v, p) },
			})
			rd.TCP = t
		},
		"exec":        func(v *yaml.Node, p string) { rd.Exec = r.Strings(v, p) },
		"interval":    func(v *yaml.Node, p string) { rd.Interval = r.Duration(v, p) },
		"timeout":     func(v *yaml.Node, p string) { rd.Timeout = r.Duration(v, p) },
		"startPeriod": func(v *yaml.Node, p string) { rd.StartPeriod = r.Duration(v, p) },
		"retries":     func(v *yaml.Node, p string) { rd.Retries = r.Int(v, p) },
	})
	return rd
}

// locations converts the reader's positions to file locations.
func locations(r *strictyaml.Reader) map[string]Location {
	out := make(map[string]Location, len(r.Locs))
	for p, pos := range r.Locs {
		out[p] = Location{File: r.File, Line: pos.Line, Column: pos.Column}
	}
	return out
}

// problemsError returns the reader's problems as a sorted [*ValidationError],
// or nil.
func problemsError(r *strictyaml.Reader) error {
	if len(r.Problems) == 0 {
		return nil
	}
	e := &ValidationError{}
	for _, p := range r.Problems {
		e.Problems = append(e.Problems, Problem{
			Path:     p.Path,
			Message:  p.Message,
			Location: Location{File: p.File, Line: p.Line, Column: p.Column},
		})
	}
	e.sort()
	return e
}

func setBlock(m map[BlockKind]Block, k BlockKind, b Block) map[BlockKind]Block {
	if m == nil {
		m = map[BlockKind]Block{}
	}
	m[k] = b
	return m
}

// decodeCommand reads a command: a string is a shell command line, a list
// an argument list.
func decodeCommand(r *strictyaml.Reader, n *yaml.Node, path string) *Command {
	switch {
	case n.Kind == yaml.SequenceNode:
		return &Command{Args: r.Strings(n, path)}
	case isText(n):
		if n.Value == "" {
			r.Errorf(n, path, "a shell command cannot be empty; write [] to clear the image's")
			return nil
		}
		return &Command{Shell: n.Value}
	}
	r.Errorf(n, path, "must be a shell command line (a string) or an argument list")
	return nil
}

// isText reports whether n is a string scalar.
func isText(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!str" }

func decodeFiles(r *strictyaml.Reader, n *yaml.Node, path string) []File {
	out := []File{}
	r.Sequence(n, path, func(_ int, fv *yaml.Node, fp string) {
		var f File
		var hasContent, hasSource bool
		r.Mapping(fv, fp, map[string]strictyaml.Field{
			"path":    func(v *yaml.Node, p string) { f.Path = r.String(v, p) },
			"content": func(v *yaml.Node, p string) { hasContent = true; f.Content = r.String(v, p) },
			"source":  func(v *yaml.Node, p string) { hasSource = true; f.Source = r.String(v, p) },
			"mode":    func(v *yaml.Node, p string) { m := r.Int(v, p); f.Mode = &m },
		})
		if fv.Kind == yaml.MappingNode && hasContent == hasSource {
			r.Errorf(fv, fp, "needs exactly one of content and source")
		}
		out = append(out, f)
	})
	return out
}

func decodeContainers(r *strictyaml.Reader, n *yaml.Node, path string) []Container {
	out := []Container{}
	r.Sequence(n, path, func(_ int, cv *yaml.Node, cp string) {
		var c Container
		r.Mapping(cv, cp, map[string]strictyaml.Field{
			"name":           func(v *yaml.Node, p string) { c.Name = r.String(v, p) },
			"image":          func(v *yaml.Node, p string) { c.Image = r.String(v, p) },
			"entrypoint":     func(v *yaml.Node, p string) { c.Entrypoint = decodeCommand(r, v, p) },
			"command":        func(v *yaml.Node, p string) { c.Command = decodeCommand(r, v, p) },
			"environment":    func(v *yaml.Node, p string) { c.Environment = r.StringMap(v, p) },
			"ownEnvironment": func(v *yaml.Node, p string) { c.OwnEnvironment = r.Bool(v, p) },
			"ports":          func(v *yaml.Node, p string) { c.Ports = decodePorts(r, v, p) },
			"readiness":      func(v *yaml.Node, p string) { c.Readiness = decodeReadiness(r, v, p) },
			"resources":      func(v *yaml.Node, p string) { c.Resources = decodeResources(r, v, p) },
			"files":          func(v *yaml.Node, p string) { c.Files = decodeFiles(r, v, p) },
		})
		out = append(out, c)
	})
	return out
}

func decodePorts(r *strictyaml.Reader, n *yaml.Node, path string) []Port {
	out := []Port{}
	r.Sequence(n, path, func(_ int, pv *yaml.Node, pp string) {
		out = append(out, decodePort(r, pv, pp))
	})
	return out
}

func decodeResources(r *strictyaml.Reader, n *yaml.Node, path string) *Resources {
	res := &Resources{}
	r.Mapping(n, path, map[string]strictyaml.Field{
		"cpuRequest":    func(v *yaml.Node, p string) { res.CPURequest = r.String(v, p) },
		"cpuLimit":      func(v *yaml.Node, p string) { res.CPULimit = r.String(v, p) },
		"memoryRequest": func(v *yaml.Node, p string) { res.MemoryRequest = r.String(v, p) },
		"memoryLimit":   func(v *yaml.Node, p string) { res.MemoryLimit = r.String(v, p) },
	})
	return res
}

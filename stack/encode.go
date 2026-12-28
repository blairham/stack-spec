// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"
)

// Encode writes s as a stack file that [Decode] reads back to an equal
// stack, engine blocks included. Keys are written in a fixed order and maps
// sorted by key, so one stack always gives the same bytes.
//
// It is how a stack crosses a process boundary: the file format, not the Go
// types, is what two programs built against different versions of this
// module share. Locations are not carried; a decoded copy locates problems
// in the encoded document.
func Encode(s *Stack) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(encodeStack(s)); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// mapping is a YAML mapping built a key at a time, in order.
type mapping struct{ n *yaml.Node }

func newMapping() mapping { return mapping{n: &yaml.Node{Kind: yaml.MappingNode}} }

func (m mapping) add(key string, v *yaml.Node) {
	if v == nil {
		return
	}
	m.n.Content = append(m.n.Content, str(key), v)
}

// str is a string scalar, quoted only where YAML would read it otherwise.
func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

func optStr(s string) *yaml.Node {
	if s == "" {
		return nil
	}
	return str(s)
}

func intNode(i int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(i)}
}

func optInt(i int) *yaml.Node {
	if i == 0 {
		return nil
	}
	return intNode(i)
}

func optDuration(d time.Duration) *yaml.Node {
	if d == 0 {
		return nil
	}
	return str(d.String())
}

func seq(ss []string) *yaml.Node {
	if ss == nil {
		return nil
	}
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, s := range ss {
		n.Content = append(n.Content, str(s))
	}
	return n
}

func stringMap(m map[string]string) *yaml.Node {
	if m == nil {
		return nil
	}
	out := newMapping()
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out.add(k, str(m[k]))
	}
	return out.n
}

func encodeStack(s *Stack) *yaml.Node {
	m := newMapping()
	v := s.Version
	if v == "" {
		v = APIVersion
	}
	m.add("apiVersion", str(v))
	m.add("name", optStr(s.Name))
	svcs := newMapping()
	for _, name := range slices.Sorted(maps.Keys(s.Services)) {
		svcs.add(name, encodeService(s.Services[name]))
	}
	m.add("services", svcs.n)
	encodeBlocks(m, s.Blocks)
	return m.n
}

// encodeBlocks writes each block under its kind, as it was written.
func encodeBlocks(m mapping, blocks map[BlockKind]Block) {
	for _, k := range BlockKinds() {
		b, ok := blocks[k]
		if !ok {
			continue
		}
		if b.raw == nil {
			m.add(string(k), &yaml.Node{Kind: yaml.MappingNode})
			continue
		}
		m.add(string(k), b.raw)
	}
}

func encodeService(svc Service) *yaml.Node {
	m := newMapping()
	m.add("image", optStr(svc.Image))
	if b := svc.Build; b != nil {
		bm := newMapping()
		bm.add("context", optStr(b.Context))
		bm.add("dockerfile", optStr(b.Dockerfile))
		bm.add("target", optStr(b.Target))
		bm.add("args", stringMap(b.Args))
		m.add("build", bm.n)
	}
	m.add("entrypoint", encodeCommand(svc.Entrypoint))
	m.add("command", encodeCommand(svc.Command))
	m.add("environment", stringMap(svc.Environment))
	m.add("ports", encodePorts(svc.Ports))
	m.add("secrets", encodeSecrets(svc.Secrets))
	m.add("volumes", encodeVolumes(svc.Volumes))
	m.add("dependsOn", encodeDependsOn(svc.DependsOn))
	if rd := svc.Readiness; rd != nil {
		m.add("readiness", encodeReadiness(rd))
	}
	m.add("resources", encodeResources(svc.Resources))
	if svc.Replicas != nil {
		m.add("replicas", intNode(*svc.Replicas))
	}
	if svc.FSGroup != nil {
		m.add("fsGroup", intNode(*svc.FSGroup))
	}
	m.add("files", encodeFiles(svc.Files))
	m.add(keyInit, encodeContainers(svc.Init))
	m.add(keySidecars, encodeContainers(svc.Sidecars))
	encodeBlocks(m, svc.Blocks)
	return m.n
}

func encodeCommand(c *Command) *yaml.Node {
	switch {
	case c == nil:
		return nil
	case c.Shell != "":
		return str(c.Shell)
	case c.Args == nil:
		return seq([]string{})
	}
	return seq(c.Args)
}

func encodeResources(r *Resources) *yaml.Node {
	if r == nil {
		return nil
	}
	rm := newMapping()
	rm.add("cpuRequest", optStr(r.CPURequest))
	rm.add("cpuLimit", optStr(r.CPULimit))
	rm.add("memoryRequest", optStr(r.MemoryRequest))
	rm.add("memoryLimit", optStr(r.MemoryLimit))
	return rm.n
}

// encodeFiles writes each file's content, or its source while it is still
// unread, so a stack that crosses a process needs no root on the far side
// once [Load] has read it.
func encodeFiles(files []File) *yaml.Node {
	if files == nil {
		return nil
	}
	fs := &yaml.Node{Kind: yaml.SequenceNode}
	for _, f := range files {
		fm := newMapping()
		fm.add("path", str(f.Path))
		if f.Source != "" {
			fm.add("source", str(f.Source))
		} else {
			fm.add("content", str(f.Content))
		}
		if f.Mode != nil {
			fm.add("mode", intNode(*f.Mode))
		}
		fs.Content = append(fs.Content, fm.n)
	}
	return fs
}

func encodeContainers(cs []Container) *yaml.Node {
	if cs == nil {
		return nil
	}
	out := &yaml.Node{Kind: yaml.SequenceNode}
	for _, c := range cs {
		cm := newMapping()
		cm.add("name", str(c.Name))
		cm.add("image", optStr(c.Image))
		cm.add("entrypoint", encodeCommand(c.Entrypoint))
		cm.add("command", encodeCommand(c.Command))
		cm.add("environment", stringMap(c.Environment))
		if c.OwnEnvironment {
			cm.add("ownEnvironment", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		}
		cm.add("ports", encodePorts(c.Ports))
		if c.Readiness != nil {
			cm.add("readiness", encodeReadiness(c.Readiness))
		}
		cm.add("resources", encodeResources(c.Resources))
		cm.add("files", encodeFiles(c.Files))
		out.Content = append(out.Content, cm.n)
	}
	return out
}

func encodePorts(ports []Port) *yaml.Node {
	if ports == nil {
		return nil
	}
	ps := &yaml.Node{Kind: yaml.SequenceNode}
	for _, p := range ports {
		pm := newMapping()
		pm.add("name", optStr(p.Name))
		pm.add("container", intNode(p.Container))
		pm.add("host", optInt(p.Host))
		pm.add("protocol", optStr(string(p.Protocol)))
		ps.Content = append(ps.Content, pm.n)
	}
	return ps
}

func encodeSecrets(secrets map[string]SecretRef) *yaml.Node {
	if secrets == nil {
		return nil
	}
	sm := newMapping()
	for _, k := range slices.Sorted(maps.Keys(secrets)) {
		ref := secrets[k]
		rm := newMapping()
		rm.add("ref", optStr(ref.Ref))
		rm.add("key", optStr(ref.Key))
		rm.add("file", optStr(ref.File))
		if ref.Mode != nil {
			rm.add("mode", intNode(*ref.Mode))
		}
		sm.add(k, rm.n)
	}
	return sm.n
}

func encodeVolumes(volumes []Volume) *yaml.Node {
	if volumes == nil {
		return nil
	}
	vs := &yaml.Node{Kind: yaml.SequenceNode}
	for _, v := range volumes {
		vm := newMapping()
		vm.add("type", optStr(string(v.Type)))
		vm.add("source", optStr(v.Source))
		vm.add("target", optStr(v.Target))
		if v.ReadOnly {
			vm.add("readOnly", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		}
		if v.Size != "" {
			tm := newMapping()
			tm.add("size", str(v.Size))
			vm.add("tmpfs", tm.n)
		}
		vs.Content = append(vs.Content, vm.n)
	}
	return vs
}

func encodeDependsOn(deps map[string]Dependency) *yaml.Node {
	if deps == nil {
		return nil
	}
	dm := newMapping()
	for _, k := range slices.Sorted(maps.Keys(deps)) {
		cm := newMapping()
		cm.add("condition", optStr(string(deps[k].Condition)))
		dm.add(k, cm.n)
	}
	return dm.n
}

func encodeReadiness(rd *Readiness) *yaml.Node {
	m := newMapping()
	if h := rd.HTTP; h != nil {
		hm := newMapping()
		hm.add("port", optStr(h.Port))
		hm.add("path", optStr(h.Path))
		m.add("http", hm.n)
	}
	if t := rd.TCP; t != nil {
		tm := newMapping()
		tm.add("port", optStr(t.Port))
		m.add("tcp", tm.n)
	}
	m.add("exec", seq(rd.Exec))
	m.add("interval", optDuration(rd.Interval))
	m.add("timeout", optDuration(rd.Timeout))
	m.add("startPeriod", optDuration(rd.StartPeriod))
	m.add("retries", optInt(rd.Retries))
	return m.n
}

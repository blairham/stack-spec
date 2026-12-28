// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Validate checks a stack and returns every problem it finds as a
// [*ValidationError], or nil. It does not stop at the first problem. It checks
// what the model alone can know: names, references between services
// (dependencies, probe ports), dependency cycles, quantities, ports, paths
// that would leave the root, and that each service has an image or a build.
// Whether an engine can honor a block is the engine's check, not this one.
//
// Problems are located when s came from [Load] or [Decode]; for a Stack built
// in code they carry only a path.
func Validate(s *Stack) error {
	v := &validator{s: s}
	v.stack()
	if len(v.problems) == 0 {
		return nil
	}
	e := &ValidationError{Problems: v.problems}
	e.sort()
	return e
}

type validator struct {
	s        *Stack
	problems []Problem
}

// errorf records a problem at p, located at p or its nearest located parent.
func (v *validator) errorf(p, format string, args ...any) {
	v.problems = append(v.problems, Problem{
		Path:     p,
		Message:  fmt.Sprintf(format, args...),
		Location: v.s.locate(p),
	})
}

// locate returns where p, or its nearest located parent, was written.
func (s *Stack) locate(p string) Location {
	for {
		if loc, ok := s.locs[p]; ok {
			return loc
		}
		if p == "" {
			return Location{}
		}
		i := strings.LastIndexAny(p, ".[")
		if i < 0 {
			p = ""
		} else {
			p = p[:i]
		}
	}
}

func (v *validator) stack() {
	s := v.s
	if s.Version != "" && s.Version != APIVersion {
		v.errorf("apiVersion", "unsupported version %q; this module reads %q", s.Version, APIVersion)
	}
	if s.Name != "" && !isDNSLabel(s.Name) {
		v.errorf(
			"name",
			"%q is not a valid name: lowercase letters, digits and '-', at most 63, starting and ending with a letter or digit",
			s.Name,
		)
	}
	if len(s.Services) == 0 {
		v.errorf("services", "a stack needs at least one service")
	}
	hostPorts := map[string]string{} // "8080/tcp" -> path that took it
	for _, name := range sortedKeys(s.Services) {
		v.service(name, s.Services[name], hostPorts)
	}
	v.cycles()
}

func (v *validator) service(name string, svc Service, hostPorts map[string]string) {
	p := "services." + name
	if !isDNSLabel(name) {
		v.errorf(
			p,
			"%q is not a valid service name: lowercase letters, digits and '-', at most 63, starting and ending with a letter or digit",
			name,
		)
	}
	if svc.Image == "" && svc.Build == nil {
		v.errorf(p, "needs an image or a build")
	}
	if svc.Image != "" && strings.ContainsFunc(svc.Image, isSpace) {
		v.errorf(p+".image", "an image reference cannot contain whitespace")
	}
	if svc.Build != nil {
		v.build(p+".build", svc.Build)
	}
	v.ports(p, svc.Ports, hostPorts)
	for _, k := range sortedKeys(svc.Environment) {
		if !isEnvName(k) {
			v.errorf(p+".environment."+k, "%q is not a valid environment variable name", k)
		}
	}
	v.secrets(p, svc)
	v.volumes(p, svc.Volumes)
	v.dependsOn(p, name, svc.DependsOn)
	if svc.Readiness != nil {
		v.readiness(p+".readiness", svc)
	}
	if svc.Resources != nil {
		v.resources(p+".resources", svc.Resources)
	}
	if svc.Replicas != nil && *svc.Replicas < 0 {
		v.errorf(p+".replicas", "cannot be negative")
	}
	v.command(p+".entrypoint", svc.Entrypoint)
	v.command(p+".command", svc.Command)
	if svc.FSGroup != nil && *svc.FSGroup < 0 {
		v.errorf(p+".fsGroup", "cannot be negative")
	}
	paths := v.files(p+".files", svc.Files, nil)
	v.containers(p, name, svc, paths)
}

// command checks that a command is a shell line or a list, not both.
func (v *validator) command(p string, c *Command) {
	if c != nil && c.Shell != "" && c.Args != nil {
		v.errorf(p, "is a shell command line or an argument list, not both")
	}
	if c != nil && c.Shell != "" && strings.TrimFunc(c.Shell, isSpace) == "" {
		v.errorf(p, "a shell command cannot be blank")
	}
}

// files checks a list of files and returns the paths it holds. Paths the
// service's own files take are in taken, so a container's file cannot
// write over one.
func (v *validator) files(p string, files []File, taken map[string]string) map[string]string {
	seen := map[string]string{}
	for i, f := range files {
		fp := fmt.Sprintf("%s[%d]", p, i)
		clean := path.Clean(f.Path)
		switch {
		case f.Path == "" || !path.IsAbs(f.Path):
			v.errorf(fp+".path", "must be an absolute path inside the service")
		case clean == "/":
			v.errorf(fp+".path", "must name a file, not /")
		case seen[clean] != "":
			v.errorf(fp+".path", "%s is already written by %s", f.Path, seen[clean])
		case taken[clean] != "":
			v.errorf(fp+".path", "%s is already written by %s", f.Path, taken[clean])
		default:
			seen[clean] = fp
		}
		if f.Content != "" && f.Source != "" {
			v.errorf(fp, "needs exactly one of content and source")
		}
		if f.Source != "" {
			if msg := relPathProblem(f.Source); msg != "" {
				v.errorf(fp+".source", "%s", msg)
			}
		}
		if len(f.Content) > MaxFileSize {
			v.errorf(fp+".content", "is larger than %d bytes", MaxFileSize)
		}
		if f.Mode != nil && (*f.Mode < 0 || *f.Mode > 0o777) {
			v.errorf(fp+".mode", "must be permission bits between 0 and 0777, such as 0444")
		}
	}
	return seen
}

// containers checks a service's init steps and sidecars. Names are unique
// among both and differ from the service's; a sidecar shares the service's
// network, so its ports cannot repeat the service's or another sidecar's.
func (v *validator) containers(svcPath, svcName string, svc Service, files map[string]string) {
	names := map[string]string{svcName: svcPath}
	ports := map[string]string{}
	for i, port := range svc.Ports {
		ports[portKey(port)] = fmt.Sprintf("%s.ports[%d]", svcPath, i)
	}
	for i, c := range svc.Init {
		p := fmt.Sprintf("%s.%s[%d]", svcPath, keyInit, i)
		v.container(p, svcPath, c, names, files)
		if len(c.Ports) > 0 {
			v.errorf(p+".ports", "an init step has no ports")
		}
		if c.Readiness != nil {
			v.errorf(p+".readiness", "an init step has no readiness: it is done when it exits")
		}
	}
	for i, c := range svc.Sidecars {
		p := fmt.Sprintf("%s.%s[%d]", svcPath, keySidecars, i)
		v.container(p, svcPath, c, names, files)
		v.sidecarPorts(p, c.Ports, ports)
		if c.Readiness != nil {
			v.readiness(p+".readiness", Service{Readiness: c.Readiness, Ports: c.Ports})
		}
	}
}

// The keys of a service's init steps and sidecars.
const (
	keyInit     = "init"
	keySidecars = "sidecars"
)

// container checks what init steps and sidecars share. names maps each
// name taken so far to where; the service's own maps to svcPath.
func (v *validator) container(p, svcPath string, c Container, names, files map[string]string) {
	switch {
	case !isDNSLabel(c.Name):
		v.errorf(p+".name", "%q is not a valid name: lowercase letters, digits and '-', at most 63", c.Name)
	case names[c.Name] == svcPath:
		v.errorf(p+".name", "%q is the service's own name", c.Name)
	case names[c.Name] != "":
		v.errorf(p+".name", "%q is already used by %s", c.Name, names[c.Name])
	default:
		names[c.Name] = p
	}
	if c.Image != "" && strings.ContainsFunc(c.Image, isSpace) {
		v.errorf(p+".image", "an image reference cannot contain whitespace")
	}
	v.command(p+".entrypoint", c.Entrypoint)
	v.command(p+".command", c.Command)
	for _, k := range sortedKeys(c.Environment) {
		if !isEnvName(k) {
			v.errorf(p+".environment."+k, "%q is not a valid environment variable name", k)
		}
	}
	if c.Resources != nil {
		v.resources(p+".resources", c.Resources)
	}
	v.files(p+".files", c.Files, files)
}

// sidecarPorts checks a sidecar's ports against those already taken on the
// service's network, and records its own there.
func (v *validator) sidecarPorts(p string, ports []Port, taken map[string]string) {
	v.ports(p, ports, map[string]string{})
	local := map[string]bool{}
	for j, port := range ports {
		pp := fmt.Sprintf("%s.ports[%d]", p, j)
		if port.Host != 0 {
			v.errorf(pp+".host", "a sidecar's port is reached at the service's address; it has no host port")
		}
		key := portKey(port)
		if other := taken[key]; other != "" && !local[key] {
			v.errorf(pp, "port %s is already taken by %s, which shares this network", key, other)
		}
		local[key] = true
		taken[key] = pp
	}
}

func portKey(p Port) string {
	proto := p.Protocol
	if proto == "" {
		proto = TCP
	}
	return fmt.Sprintf("%d/%s", p.Container, proto)
}

func (v *validator) build(p string, b *Build) {
	if b.Context == "" {
		v.errorf(p+".context", "is required")
	} else if msg := relPathProblem(b.Context); msg != "" {
		v.errorf(p+".context", "%s", msg)
	}
	if b.Dockerfile != "" {
		if msg := relPathProblem(b.Dockerfile); msg != "" {
			v.errorf(p+".dockerfile", "%s", msg)
		}
	}
	for _, k := range sortedKeys(b.Args) {
		if k == "" || strings.ContainsFunc(k, isSpace) {
			v.errorf(p+".args", "build argument names cannot be empty or contain whitespace")
		}
	}
}

func (v *validator) ports(svcPath string, ports []Port, hostPorts map[string]string) {
	names := map[string]bool{}
	containers := map[string]bool{}
	for i, port := range ports {
		v.port(fmt.Sprintf("%s.ports[%d]", svcPath, i), port, names, containers, hostPorts)
	}
}

// port checks one port; names, containers and hostPorts record what earlier
// ports took.
func (v *validator) port(p string, port Port, names, containers map[string]bool, hostPorts map[string]string) {
	proto := port.Protocol
	switch proto {
	case "":
		proto = TCP
	case TCP, UDP:
	default:
		v.errorf(p+".protocol", "unknown protocol %q; use %q or %q", port.Protocol, TCP, UDP)
	}
	if port.Container < 1 || port.Container > 65535 {
		v.errorf(p, "container port %d is out of range 1-65535", port.Container)
	} else {
		key := fmt.Sprintf("%d/%s", port.Container, proto)
		if containers[key] {
			v.errorf(p, "container port %s is listed twice", key)
		}
		containers[key] = true
	}
	if port.Host < 0 || port.Host > 65535 {
		v.errorf(p+".host", "host port %d is out of range 1-65535", port.Host)
	} else if port.Host != 0 {
		key := fmt.Sprintf("%d/%s", port.Host, proto)
		if other, ok := hostPorts[key]; ok {
			v.errorf(p+".host", "host port %s is already taken by %s", key, other)
		} else {
			hostPorts[key] = p
		}
	}
	if port.Name != "" {
		if !isPortName(port.Name) {
			v.errorf(
				p+".name",
				"%q is not a valid port name: lowercase letters, digits and '-', at most 15, with a letter",
				port.Name,
			)
		}
		if names[port.Name] {
			v.errorf(p+".name", "port name %q is used twice", port.Name)
		}
		names[port.Name] = true
	}
}

func (v *validator) secrets(svcPath string, svc Service) {
	for _, k := range sortedKeys(svc.Secrets) {
		ref := svc.Secrets[k]
		p := svcPath + ".secrets." + k
		if ref.Ref == "" {
			v.errorf(p+".ref", "is required")
		}
		if ref.Mode != nil {
			switch m := *ref.Mode; {
			case ref.File == "":
				v.errorf(p+".mode", "only a secret mounted as a file has a mode")
			case m < 0 || m > 0o777:
				v.errorf(p+".mode", "must be permission bits between 0 and 0777, such as 0440")
			}
		}
		if ref.File != "" {
			if !path.IsAbs(ref.File) {
				v.errorf(p+".file", "must be an absolute path inside the service")
			}
			continue
		}
		if !isEnvName(k) {
			v.errorf(p, "%q is not a valid environment variable name; set file to mount the secret instead", k)
		}
		if _, ok := svc.Environment[k]; ok {
			v.errorf(p, "%q is set both as a secret and in environment", k)
		}
	}
}

func (v *validator) volumes(svcPath string, vols []Volume) {
	targets := map[string]bool{}
	for i, vol := range vols {
		p := fmt.Sprintf("%s.volumes[%d]", svcPath, i)
		switch vol.Type {
		case VolumeNamed:
			if vol.Source != "" && !isVolumeName(vol.Source) {
				v.errorf(p+".source", "a volume's name is letters, digits, '_', '.' and '-'; leave it out for an anonymous volume")
			}
		case VolumeBind:
			if vol.Source == "" {
				v.errorf(p+".source", "is required")
			} else if msg := relPathProblem(vol.Source); msg != "" {
				v.errorf(p+".source", "%s", msg)
			}
		case VolumeTemp:
			if vol.Source != "" {
				v.errorf(p+".source", "a %s volume takes no source", VolumeTemp)
			}
		case "":
			v.errorf(p+".type", "is required: %q, %q or %q", VolumeNamed, VolumeBind, VolumeTemp)
		default:
			v.errorf(p+".type", "unknown volume type %q; use %q, %q or %q", vol.Type, VolumeNamed, VolumeBind, VolumeTemp)
		}
		v.volumeSize(p, vol)
		switch {
		case vol.Target == "" || !path.IsAbs(vol.Target):
			v.errorf(p+".target", "must be an absolute path inside the service")
		case targets[path.Clean(vol.Target)]:
			v.errorf(p+".target", "%s is mounted twice", vol.Target)
		}
		targets[path.Clean(vol.Target)] = true
	}
}

func (v *validator) dependsOn(svcPath, name string, deps map[string]Dependency) {
	for _, dep := range sortedKeys(deps) {
		p := svcPath + ".dependsOn." + dep
		target, ok := v.s.Services[dep]
		switch {
		case dep == name:
			v.errorf(p, "a service cannot depend on itself")
		case !ok:
			v.errorf(p, "no service named %q", dep)
		}
		switch c := deps[dep].Condition; c {
		case "", Started, Completed:
		case Ready:
			if ok && target.Readiness == nil {
				v.errorf(p+".condition", "condition %q needs service %q to declare readiness", Ready, dep)
			}
		default:
			v.errorf(p+".condition", "unknown condition %q; use %q, %q or %q", c, Started, Ready, Completed)
		}
	}
}

// cycles reports each dependency cycle once, as a path starting from its
// alphabetically first service.
func (v *validator) cycles() {
	const (
		unvisited = iota
		active
		done
	)
	state := map[string]int{}
	seen := map[string]bool{}
	var stack []string
	var visit func(name string)
	visit = func(name string) {
		state[name] = active
		stack = append(stack, name)
		for _, dep := range sortedKeys(v.s.Services[name].DependsOn) {
			if _, ok := v.s.Services[dep]; !ok || dep == name {
				continue // reported elsewhere
			}
			switch state[dep] {
			case unvisited:
				visit(dep)
			case active:
				i := slices.Index(stack, dep)
				cycle := slices.Clone(stack[i:])
				first := slices.Index(cycle, slices.Min(cycle))
				cycle = append(cycle[first:], cycle[:first]...)
				key := strings.Join(cycle, " -> ")
				if !seen[key] {
					seen[key] = true
					v.errorf("services."+cycle[0]+".dependsOn."+cycle[1%len(cycle)],
						"dependency cycle: %s -> %s", key, cycle[0])
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = done
	}
	for _, name := range sortedKeys(v.s.Services) {
		if state[name] == unvisited {
			visit(name)
		}
	}
}

func (v *validator) readiness(p string, svc Service) {
	r := svc.Readiness
	probes := 0
	if r.HTTP != nil {
		probes++
		v.probePort(p+".http.port", r.HTTP.Port, svc.Ports)
		if !strings.HasPrefix(r.HTTP.Path, "/") {
			v.errorf(p+".http.path", "must start with /")
		}
	}
	if r.TCP != nil {
		probes++
		v.probePort(p+".tcp.port", r.TCP.Port, svc.Ports)
	}
	if r.Exec != nil {
		probes++
		if len(r.Exec) == 0 {
			v.errorf(p+".exec", "needs a command")
		}
	}
	if probes != 1 {
		v.errorf(p, "needs exactly one of http, tcp and exec; found %d", probes)
	}
	for _, d := range []struct {
		name  string
		value int64
	}{
		{name: "interval", value: int64(r.Interval)},
		{name: "timeout", value: int64(r.Timeout)},
		{name: "startPeriod", value: int64(r.StartPeriod)},
		{name: "retries", value: int64(r.Retries)},
	} {
		if d.value < 0 {
			v.errorf(p+"."+d.name, "cannot be negative")
		}
	}
}

func (v *validator) probePort(p, port string, ports []Port) {
	if port == "" {
		v.errorf(p, "is required")
		return
	}
	if n, err := strconv.Atoi(port); err == nil {
		if n < 1 || n > 65535 {
			v.errorf(p, "port %d is out of range 1-65535", n)
		}
		return
	}
	for _, sp := range ports {
		if sp.Name == port {
			return
		}
	}
	v.errorf(p, "no port named %q in this service", port)
}

func (v *validator) volumeSize(p string, vol Volume) {
	if vol.Size == "" {
		return
	}
	if vol.Type != VolumeTemp {
		v.errorf(p+".tmpfs.size", "only a %s volume has a size", VolumeTemp)
		return
	}
	if q, ok := v.quantity(p+".tmpfs.size", vol.Size); ok && q.Sign() <= 0 {
		v.errorf(p+".tmpfs.size", "must be more than zero")
	}
}

func (v *validator) resources(p string, r *Resources) {
	for _, pair := range []struct {
		name, request, limit string
	}{
		{name: "cpu", request: r.CPURequest, limit: r.CPULimit},
		{name: "memory", request: r.MemoryRequest, limit: r.MemoryLimit},
	} {
		req, reqOK := v.quantity(p+"."+pair.name+"Request", pair.request)
		lim, limOK := v.quantity(p+"."+pair.name+"Limit", pair.limit)
		if reqOK && limOK && req.Cmp(lim) > 0 {
			v.errorf(p+"."+pair.name+"Request", "request %s is above limit %s", pair.request, pair.limit)
		}
	}
}

func (v *validator) quantity(p, s string) (q quantity, ok bool) {
	if s == "" {
		return q, false
	}
	q, err := parseQuantity(s)
	if err != nil {
		v.errorf(p, "%q is not a quantity such as \"250m\", \"2\" or \"512Mi\"", s)
		return q, false
	}
	return q, true
}

// relPathProblem says why p is not a relative path that stays inside the
// root, or returns "".
func relPathProblem(p string) string {
	clean := path.Clean(p)
	switch {
	case path.IsAbs(p) || strings.HasPrefix(p, `\`) || (len(p) > 1 && p[1] == ':'):
		return "must be relative to the stack's root"
	case clean == ".." || strings.HasPrefix(clean, "../"):
		return "cannot leave the stack's root"
	case strings.Contains(p, `\`):
		return "must use / as the separator"
	}
	return ""
}

func isDNSLabel(s string) bool {
	if s == "" || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if !isLowerAlnum(c) && c != '-' {
			return false
		}
	}
	return true
}

func isPortName(s string) bool {
	if len(s) > 15 || !isDNSLabel(s) {
		return false
	}
	return strings.ContainsFunc(s, func(c rune) bool { return c >= 'a' && c <= 'z' })
}

func isVolumeName(s string) bool {
	if s == "" || !isAlnum(rune(s[0])) {
		return false
	}
	for _, c := range s {
		if !isAlnum(c) && c != '_' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func isEnvName(s string) bool {
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	for _, c := range s {
		if !isAlnum(c) && c != '_' {
			return false
		}
	}
	return true
}

func isLowerAlnum(c rune) bool { return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') }

func isAlnum(c rune) bool { return isLowerAlnum(c) || (c >= 'A' && c <= 'Z') }

func isSpace(c rune) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

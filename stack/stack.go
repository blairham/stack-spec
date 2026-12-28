// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package stack is the neutral service model: the types of a stack file
// (stack.yaml, plus stack.local.yaml), strict decoding, merging and
// validation.
//
// The model says only what every engine can honor. Anything one engine alone
// understands goes in a typed, namespaced engine block (see [Block]), which
// that engine claims and every other engine refuses.
//
// Nothing here touches the process: callers pass an [fs.FS] and file names
// in, and no function reads the environment, the working directory or the
// home directory.
package stack

import "time"

// APIVersion is the stack file version this package reads.
const APIVersion = "v1alpha1"

// Stack is a decoded stack file: the services of one environment.
type Stack struct {
	// Services are keyed by service name.
	Services map[string]Service
	// Blocks are stack-level engine blocks, keyed by kind.
	Blocks map[BlockKind]Block
	// Version is the file's apiVersion. Empty means [APIVersion].
	Version string
	// Name names the stack. An engine may prefix or suffix it, but two stacks
	// with different names never share an environment.
	Name string
	// locs maps each field path to where it was written, for locating
	// validation problems. Nil for a Stack built in code.
	locs map[string]Location
}

// Service is one service: what runs, how it is reached and what it needs.
type Service struct {
	// Readiness says when the service counts as ready.
	Readiness *Readiness
	// Build says how to build the image.
	Build *Build
	// Environment holds plain environment values. Secret values never go
	// here: see Secrets.
	Environment map[string]string
	// Secrets maps an environment variable or file to a secret reference.
	// The model carries references only, never values.
	Secrets map[string]SecretRef
	// DependsOn are the services this one waits for, keyed by service name.
	DependsOn map[string]Dependency
	// Resources are its requests and limits.
	Resources *Resources
	// Replicas is the number of copies. Nil means one.
	Replicas *int
	// Blocks are this service's engine blocks, keyed by kind.
	Blocks map[BlockKind]Block
	// Image is the image reference to run. At least one of Image and Build
	// is set; when both are, Build produces Image.
	Image string
	// Entrypoint replaces the image's entrypoint when set.
	Entrypoint *Command
	// Command replaces the image's command when set.
	Command *Command
	// FSGroup is a group every process of the service, its init steps and
	// its sidecars joins, and that owns its mounted volumes and files, so an
	// image that runs as a non-root user can write its storage. Nil means
	// none.
	FSGroup *int
	// Ports are the ports the service listens on.
	Ports []Port
	// Volumes are mounted into the service.
	Volumes []Volume
	// Files are written into the service, its init steps and its sidecars,
	// in the order listed.
	Files []File
	// Init are steps run to completion, in order, before the service
	// starts. Each mounts the service's volumes, files and secrets.
	Init []Container
	// Sidecars run beside the service: they start and stop with it, share
	// its network (the service reaches a sidecar on localhost, and the
	// reverse) and get its files and secrets.
	Sidecars []Container
}

// Command is a command written as a shell string or as an argument list.
// Exactly one of Shell and Args is set.
type Command struct {
	// Shell is a command line run through /bin/sh -c.
	Shell string
	// Args is an argument list run without a shell. An empty, non-nil list
	// clears what the image sets.
	Args []string
}

// ShellCommand returns a command that runs line through /bin/sh -c.
func ShellCommand(line string) *Command { return &Command{Shell: line} }

// ArgsCommand returns a command that runs args without a shell.
func ArgsCommand(args ...string) *Command {
	if args == nil {
		args = []string{}
	}
	return &Command{Args: args}
}

// Argv returns the argument list the process runs: a shell string goes
// through /bin/sh -c, so "a && b" is the shell's operator and never an
// argument. A nil command returns nil.
func (c *Command) Argv() []string {
	switch {
	case c == nil:
		return nil
	case c.Shell != "":
		return []string{"/bin/sh", "-c", c.Shell}
	case c.Args == nil:
		return []string{}
	}
	return c.Args
}

// File is a file written into a service from the stack: a configuration
// file the image reads from a fixed path. Its content is taken as written.
type File struct {
	// Mode is the file's permission bits, such as 0o444. Nil means the
	// engine's default.
	Mode *int
	// Path is where the file appears, an absolute path.
	Path string
	// Content is the file's content. After [Load] it holds what Source
	// named.
	Content string
	// Source is a file under the stack's root whose content the file
	// takes. [Load] reads it into Content and clears it; at most one of
	// Content and Source is written.
	Source string
}

// MaxFileSize is the most one file's content may hold. An engine may hold
// a service's files to less.
const MaxFileSize = 1 << 20

// Container is an init step or a sidecar of a service.
type Container struct {
	// Environment holds values set over the service's environment: a key
	// the service also sets takes this value instead.
	Environment map[string]string
	// Readiness says when a sidecar is ready; the service is ready only
	// once every sidecar that has one is. Never set for an init step.
	Readiness *Readiness
	// Resources are the container's requests and limits.
	Resources *Resources
	// Entrypoint replaces the image's entrypoint when set.
	Entrypoint *Command
	// Command replaces the image's command when set.
	Command *Command
	// Name names it among the service's init steps and sidecars.
	Name string
	// Image is the image it runs. Empty means the service's image, built
	// the same way when the service has a build.
	Image string
	// Ports are a sidecar's own ports, reached at the service's address.
	// Never set for an init step.
	Ports []Port
	// Files are written into this container only, beside the service's.
	Files []File
	// OwnEnvironment gives the container only its own Environment, not
	// the service's environment and secrets.
	OwnEnvironment bool
}

// Build describes how to build a service's image.
type Build struct {
	// Args are build arguments.
	Args map[string]string
	// Context is the build context, a path relative to the stack's root.
	Context string
	// Dockerfile is relative to Context. Empty means "Dockerfile".
	Dockerfile string
	// Target is the build stage to stop at.
	Target string
}

// Protocol is a port's transport protocol.
type Protocol string

// The protocols a port may use.
const (
	TCP Protocol = "tcp"
	UDP Protocol = "udp"
)

// Port is a port a service listens on.
type Port struct {
	// Name identifies the port among the service's ports. Optional.
	Name string
	// Protocol defaults to [TCP].
	Protocol Protocol
	// Container is the port the process listens on.
	Container int
	// Host asks for this port on the developer's machine. Zero means the
	// engine picks one, or exposes none.
	Host int
}

// SecretRef names a secret by reference. Resolving it is an engine's job;
// this package never holds a value.
type SecretRef struct {
	// Ref is the secret's name in whatever source the engine uses.
	Ref string
	// Key selects one key of a multi-key secret. Optional.
	Key string
	// File mounts the secret as a file at this path instead of an
	// environment variable. Optional.
	File string
	// Mode is a mounted file's permission bits, such as 0o440. Nil means
	// the engine's default. Only a secret with a File has one.
	Mode *int
}

// VolumeType is the kind of a volume.
type VolumeType string

// The volume types.
const (
	// VolumeNamed is storage named by Source, which outlives the service.
	// With no Source it is anonymous: disk scratch that lives as long as
	// the service.
	VolumeNamed VolumeType = "volume"
	// VolumeBind is a path under the stack's root, named by Source.
	VolumeBind VolumeType = "bind"
	// VolumeTemp is scratch storage in memory that lives as long as the
	// service.
	VolumeTemp VolumeType = "tmpfs"
)

// Volume is storage mounted into a service.
type Volume struct {
	Type VolumeType
	// Source is the volume's name, or the bind path relative to the root.
	// Empty for a tmpfs volume and for an anonymous one.
	Source string
	// Target is the mount path inside the service.
	Target string
	// Size is the most a tmpfs volume may hold, as a quantity such as
	// "64Mi". Empty means the engine's default. Only a tmpfs volume has
	// one. Written as tmpfs.size, as compose files write it.
	Size string
	// ReadOnly mounts the volume read-only.
	ReadOnly bool
}

// Condition is what a dependency waits for.
type Condition string

// The dependency conditions.
const (
	// Started waits until the dependency has started.
	Started Condition = "started"
	// Ready waits until the dependency is ready (see [Readiness]).
	Ready Condition = "ready"
	// Completed waits until the dependency has run to success.
	Completed Condition = "completed"
)

// Dependency is one service's wait on another.
type Dependency struct {
	// Condition defaults to [Started].
	Condition Condition
}

// Readiness says how to tell a service is ready. Exactly one probe is set.
type Readiness struct {
	// HTTP probes a path on a port.
	HTTP *HTTPProbe
	// TCP probes that a port accepts connections.
	TCP *TCPProbe
	// Exec runs a command in the service; exit status zero is ready.
	Exec []string
	// Interval between probes.
	Interval time.Duration
	// Timeout for one probe.
	Timeout time.Duration
	// Retries before the service counts as not ready.
	Retries int
	// StartPeriod during which failures do not count.
	StartPeriod time.Duration
}

// HTTPProbe probes an HTTP path.
type HTTPProbe struct {
	// Port is a port number or a [Port] name.
	Port string
	Path string
}

// TCPProbe probes a TCP port.
type TCPProbe struct {
	// Port is a port number or a [Port] name.
	Port string
}

// Resources are a service's compute requests and limits. Quantities use
// Kubernetes notation ("250m", "512Mi") and are checked by [Validate].
type Resources struct {
	CPURequest    string
	CPULimit      string
	MemoryRequest string
	MemoryLimit   string
}

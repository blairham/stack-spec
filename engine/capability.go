// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"slices"

	"github.com/blairham/stack-spec/stack"
)

// Feature is one thing an engine can do.
type Feature string

// The features an engine may offer. The first five are what a stack can
// need ([Required]); the rest are the operations of [Services].
const (
	// FeatureBuild builds images from a service's build.
	FeatureBuild Feature = "build"
	// FeatureVolumes mounts a service's volumes.
	FeatureVolumes Feature = "volumes"
	// FeatureSecrets resolves a service's secret references.
	FeatureSecrets Feature = "secrets"
	// FeatureHostPorts exposes a port on the developer's machine.
	FeatureHostPorts Feature = "host-ports"
	// FeatureReadiness runs readiness probes and waits on them.
	FeatureReadiness Feature = "readiness"
	// FeatureFiles writes a service's files into it.
	FeatureFiles Feature = "files"
	// FeatureInit runs a service's init steps, in order, before it starts.
	FeatureInit Feature = "init"
	// FeatureSidecars runs a service's sidecars beside it, sharing its
	// lifecycle and its network.
	FeatureSidecars Feature = "sidecars"
	// FeatureFSGroup runs a service's processes in its fsGroup and gives
	// that group its volumes and files.
	FeatureFSGroup Feature = "fs-group"
	// FeatureScale runs more than one replica, and changes the count.
	FeatureScale   Feature = "scale"
	FeatureRestart Feature = "restart"
	FeatureKill    Feature = "kill"
	FeatureLogs    Feature = "logs"
	FeatureExec    Feature = "exec"
)

// Capabilities are what an engine can do.
type Capabilities struct {
	// Features it offers, sorted.
	Features []Feature
	// Blocks are the engine block kinds it claims and honors, sorted.
	Blocks []stack.BlockKind
	// Sessions are the session kinds it runs on. Empty means
	// [SessionKubernetes] alone; see [Capabilities.Accepts].
	Sessions []SessionKind
}

// Has reports whether f is among the features.
func (c Capabilities) Has(f Feature) bool {
	return slices.Contains(c.Features, f)
}

// Claims reports whether the engine claims block kind k.
func (c Capabilities) Claims(k stack.BlockKind) bool {
	return slices.Contains(c.Blocks, k)
}

// Required returns the capabilities s needs, sorted: the features its
// services use and the block kinds it carries. A service needs
//   - build when it has a build,
//   - volumes when it has volumes,
//   - secrets when it has secrets,
//   - host-ports when a port asks for a host port,
//   - readiness when it or a sidecar declares readiness, or it waits on
//     another service being ready,
//   - scale when it asks for more than one replica,
//   - files when it or an init step or sidecar has files,
//   - init when it has init steps,
//   - sidecars when it has sidecars,
//   - fs-group when it sets fsGroup.
//
// A shell-string command needs no feature: every engine runs it through
// /bin/sh -c, so an image without /bin/sh fails when it starts.
func Required(s *stack.Stack) Capabilities {
	var c Capabilities
	for k := range s.Blocks {
		c.Blocks = append(c.Blocks, k)
	}
	for _, svc := range s.Services {
		c.Features = append(c.Features, serviceNeeds(svc)...)
		for k := range svc.Blocks {
			c.Blocks = append(c.Blocks, k)
		}
	}
	slices.Sort(c.Features)
	slices.Sort(c.Blocks)
	c.Features = slices.Compact(c.Features)
	c.Blocks = slices.Compact(c.Blocks)
	return c
}

// serviceNeeds returns the features one service needs, in a fixed order.
func serviceNeeds(svc stack.Service) []Feature {
	var out []Feature
	if svc.Build != nil {
		out = append(out, FeatureBuild)
	}
	if len(svc.Volumes) > 0 {
		out = append(out, FeatureVolumes)
	}
	if len(svc.Secrets) > 0 {
		out = append(out, FeatureSecrets)
	}
	if slices.ContainsFunc(svc.Ports, func(p stack.Port) bool { return p.Host != 0 }) {
		out = append(out, FeatureHostPorts)
	}
	waitsReady := false
	for _, d := range svc.DependsOn {
		waitsReady = waitsReady || d.Condition == stack.Ready
	}
	sidecarReady := slices.ContainsFunc(svc.Sidecars, func(c stack.Container) bool { return c.Readiness != nil })
	if svc.Readiness != nil || waitsReady || sidecarReady {
		out = append(out, FeatureReadiness)
	}
	if svc.Replicas != nil && *svc.Replicas > 1 {
		out = append(out, FeatureScale)
	}
	hasFiles := len(svc.Files) > 0
	for _, c := range slices.Concat(svc.Init, svc.Sidecars) {
		hasFiles = hasFiles || len(c.Files) > 0
	}
	if hasFiles {
		out = append(out, FeatureFiles)
	}
	if len(svc.Init) > 0 {
		out = append(out, FeatureInit)
	}
	if len(svc.Sidecars) > 0 {
		out = append(out, FeatureSidecars)
	}
	if svc.FSGroup != nil {
		out = append(out, FeatureFSGroup)
	}
	return out
}

// CheckStack compares what s needs with what an engine named name offers,
// and returns a [*CheckError] listing every block it does not claim and every
// feature it lacks, or nil. An engine's [Engine.Check] calls it, then adds
// any check of its own. Problems come in a fixed order: stack-level blocks,
// then each service by name, its blocks before its features.
func CheckStack(name string, have Capabilities, s *stack.Stack) error {
	var problems []error
	for _, k := range sortedKinds(s.Blocks) {
		if !have.Claims(k) {
			problems = append(problems, &BlockError{Engine: name, Kind: k, Location: s.Blocks[k].Location()})
		}
	}
	names := make([]string, 0, len(s.Services))
	for n := range s.Services {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		svc := s.Services[n]
		for _, k := range sortedKinds(svc.Blocks) {
			if !have.Claims(k) {
				problems = append(problems, &BlockError{
					Engine: name, Kind: k, Service: n, Location: svc.Blocks[k].Location(),
				})
			}
		}
		for _, f := range serviceNeeds(svc) {
			if !have.Has(f) {
				problems = append(problems, &CapabilityError{Engine: name, Feature: f, Service: n})
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return &CheckError{Engine: name, Problems: problems}
}

func sortedKinds(m map[stack.BlockKind]stack.Block) []stack.BlockKind {
	out := make([]stack.BlockKind, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

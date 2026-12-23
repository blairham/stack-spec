// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import "github.com/blairham/stack-spec/stack"

// Feature is one thing an engine can do.
type Feature string

// The features an engine may offer.
const (
	FeatureBuild     Feature = "build"
	FeatureVolumes   Feature = "volumes"
	FeatureSecrets   Feature = "secrets"
	FeatureHostPorts Feature = "host-ports"
	FeatureReadiness Feature = "readiness"
	FeatureScale     Feature = "scale"
	FeatureRestart   Feature = "restart"
	FeatureKill      Feature = "kill"
	FeatureLogs      Feature = "logs"
	FeatureExec      Feature = "exec"
)

// Capabilities are what an engine can do.
type Capabilities struct {
	// Features it offers, sorted.
	Features []Feature
	// Blocks are the engine block kinds it claims and honors.
	Blocks []stack.BlockKind
}

// Has reports whether f is among the features.
func (c Capabilities) Has(f Feature) bool {
	_ = f
	return false
}

// Claims reports whether the engine claims block kind k.
func (c Capabilities) Claims(k stack.BlockKind) bool {
	_ = k
	return false
}

// Required returns the capabilities s needs: the features its services use
// and the block kinds it carries. [Engine.Check] compares it with its own.
func Required(s *stack.Stack) Capabilities {
	_ = s
	return Capabilities{}
}

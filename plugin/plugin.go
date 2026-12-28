// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package plugin is the wire contract of engine plugins: the stack-engine
// protocol family, as a host registers it with plugin-registry, and the
// options an engine's driver takes, as data checked against the schema the
// plugin reports.
//
// An engine is written once, against engine.Driver, and runs either in the
// caller's process or as a plugin binary published at stack/engine/<name>.
// Package serve wraps a driver as a plugin binary; package dial makes a
// launched plugin an ordinary engine.Driver again, so a caller registers it
// in an engine.Registry like any other.
//
// The protocol is gRPC (package enginev1, generated from
// proto/stackspec/engine/v1/engine.proto). The stack crosses the wire as a
// stack file (stack.Encode), so host and plugin share the file format, not
// Go types. A session is plain data minted for each call: the kubeconfig
// its Kubeconfig returned, or the Docker endpoint. Up and Down stream
// progress events; Logs and Exec stream bytes. A failed call carries its
// typed error, so errors.Is and errors.As work as they do in process.
//
// The plugin runs on the caller's machine, so a kubeconfig's credential
// plugins and a local Docker socket work across the wire.
//
// This is its own Go module, so the stack-spec module stays free of
// dependencies; only a host or an engine plugin imports this one.
package plugin

import "github.com/blairham/plugin-registry/family"

// ProtocolVersion is the version of the engine protocol. Within a version
// messages only gain fields; a breaking change is a new version, and hosts
// keep speaking the previous one for at least a minor release.
const ProtocolVersion = 1

// Dispense is the key an engine plugin is dispensed under.
const Dispense = "engine"

// Family is the engine family: plugins published at stack/engine/<name>,
// speaking [ProtocolVersion].
func Family() family.Family {
	return family.Family{
		Name:      "stack-engine",
		Type:      "stack/engine",
		Protocols: []int{ProtocolVersion},
		Cookie:    family.Cookie{Key: "STACK_ENGINE_PLUGIN", Value: "stack-engine"},
	}
}

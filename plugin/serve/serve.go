// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package serve is a plugin binary's half of the engine protocol: it serves
// an engine driver to the host that launched the binary. A plugin's main is
// one line:
//
//	func main() { serve.Engine(myengine.Driver()) }
//
// The driver is the same one a program registers in process; nothing about
// it changes to run as a plugin.
package serve

import (
	"github.com/blairham/plugin-registry/launch"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin"
	"github.com/blairham/stack-spec/plugin/internal/rpc"
)

// Engine serves d as a stack/engine plugin and returns when the host is done
// with it.
func Engine(d engine.Driver) {
	launch.Serve(plugin.Family(), plugin.ProtocolVersion, plugin.Dispense, &rpc.EnginePlugin{Driver: d}, nil)
}

// Launched reports whether this process was launched as an engine plugin,
// for a binary that is also a command line.
func Launched() bool { return launch.Launched(plugin.Family()) }

// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package dial is the host's half of the engine protocol: it launches an
// engine plugin with plugin-registry's shared host and returns its driver as
// an ordinary engine.Driver, to register in an engine.Registry beside the
// compiled-in ones.
//
//	m := launch.New(launch.Options{Host: "example"})
//	defer m.Close()
//	d, err := dial.Engine(ctx, m, launch.Spec{Path: path, Name: "stack/engine/web"})
//	err = reg.Register(d)
//
// The driver's options are [plugin.RawOptions], checked against the schema
// the plugin reports, so stack-spec's backends package decodes a backend's
// engine options for it without knowing their Go type. An operation the
// engine lacks (see its Capabilities) fails as it does in process.
//
// The plugin runs until the manager is closed or the plugin is killed.
package dial

import (
	"context"

	"github.com/blairham/plugin-registry/launch"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin"
	"github.com/blairham/stack-spec/plugin/internal/rpc"
)

// Engine launches s as a stack/engine plugin and returns its driver. s
// needs Path (and should have Name, for errors); its family, dispense key
// and adapter are this package's.
func Engine(ctx context.Context, m *launch.Manager, s launch.Spec) (engine.Driver, error) {
	s.Family, s.Dispense, s.Plugin, s.Versioned = plugin.Family(), plugin.Dispense, &rpc.EnginePlugin{}, nil
	p, err := m.Launch(ctx, s)
	if err != nil {
		return nil, err
	}
	c, err := launch.As[*rpc.Conn](p)
	if err != nil {
		p.Kill()
		return nil, err
	}
	d, err := rpc.NewDriver(ctx, c)
	if err != nil {
		p.Kill()
		return nil, err
	}
	return d, nil
}

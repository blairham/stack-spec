// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import flags "github.com/jessevdk/go-flags"

// Flags are the backend flags shared by every tool. A nil pointer field means
// the flag was not given.
type Flags struct {
	Backend  *string `long:"backend"  value-name:"NAME"     description:"backend to use, from backends.yaml"`
	Cluster  *string `long:"cluster"  value-name:"PROVIDER" description:"cluster provider"`
	Engine   *string `long:"engine"   value-name:"NAME"     description:"engine"`
	VCluster *bool   `long:"vcluster"                       description:"layer a vcluster on the cluster"`

	// options holds each registered provider's and engine's flag-bound
	// options value, by name.
	options map[string]any
}

// AddFlags adds the backend flags to p as a group, and one group per
// registered provider and engine whose options carry `long` tags, so
// "--region" belongs to the provider that defines it. It returns the value the
// parser fills in, to pass to [Resolve] after p.Parse. Two providers or engines
// defining the same long flag is an error.
func AddFlags(p *flags.Parser, reg *Registry) (*Flags, error) {
	_, _ = p, reg
	return &Flags{options: map[string]any{}}, errNotImplemented
}

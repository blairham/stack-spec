// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"fmt"
	"slices"
	"strings"
)

// SessionKind says what a provider's sessions connect to. Its values are
// those of the engine package's SessionKind; this package keeps its own
// type so it imports no engine code.
type SessionKind string

// The session kinds.
const (
	// SessionKubernetes is a Kubernetes cluster: what a provider makes and
	// an engine runs on when its [Entry] does not say.
	SessionKubernetes SessionKind = "kubernetes"
	// SessionDocker is a container runtime's Docker API.
	SessionDocker SessionKind = "docker"
)

// session returns the kind a provider entry makes.
func (e Entry) session() SessionKind {
	if e.Session == "" {
		return SessionKubernetes
	}
	return e.Session
}

// accepts returns the kinds an engine entry runs on, sorted.
func (e Entry) accepts() []SessionKind {
	if len(e.Sessions) == 0 {
		return []SessionKind{SessionKubernetes}
	}
	out := slices.Clone(e.Sessions)
	slices.Sort(out)
	return slices.Compact(out)
}

// SessionKindError is a provider whose sessions something chosen beside it
// cannot use: an engine that does not run on them, or the vcluster layer
// or an add-on, which need a Kubernetes cluster.
type SessionKindError struct {
	// Provider is the chosen provider and Session the kind it makes.
	Provider      string
	ProviderLayer Layer
	Session       SessionKind
	// Kind and Name say what cannot use the session: [KindEngine],
	// [KindVCluster] or [KindAddon], and its name.
	Kind  Kind
	Name  string
	Layer Layer
	// Accepts are the kinds it can use, sorted.
	Accepts []SessionKind
}

func (e *SessionKindError) Error() string {
	accepts := make([]string, len(e.Accepts))
	for i, k := range e.Accepts {
		accepts[i] = string(k)
	}
	return fmt.Sprintf("%s %q (from %s) needs %s sessions, but provider %q (from %s) makes %s sessions",
		e.Kind, e.Name, e.Layer, strings.Join(accepts, " or "), e.Provider, e.ProviderLayer, e.Session)
}

// defaultProvider picks the provider when no layer names one. An engine
// that runs on Kubernetes gets [DefaultProvider]. Any other gets the one
// registered provider making a kind it accepts, so a backend for such an
// engine needs no cluster: at all; none or several is an [*UnknownError]
// listing the candidates.
func (r *resolver) defaultProvider() {
	accepts := []SessionKind{SessionKubernetes}
	if e, ok := r.reg.entry(KindEngine, r.out.Engine.Value); ok {
		accepts = e.accepts()
	}
	if slices.Contains(accepts, SessionKubernetes) {
		r.out.Provider = Value[string]{Value: DefaultProvider(), Layer: LayerBuiltIn}
		r.checkProvider()
		return
	}
	var candidates []string
	for _, name := range r.reg.Names(KindProvider) {
		if e, _ := r.reg.entry(KindProvider, name); slices.Contains(accepts, e.session()) {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) != 1 {
		r.problems = append(r.problems, &UnknownError{Kind: KindProvider, Layer: LayerBuiltIn, Known: candidates})
		return
	}
	r.out.Provider = Value[string]{Value: candidates[0], Layer: LayerBuiltIn}
}

// checkSessions sets the session kind and reports every choice that cannot
// use it.
func (r *resolver) checkSessions() {
	p, ok := r.reg.entry(KindProvider, r.out.Provider.Value)
	if !ok {
		return
	}
	k := p.session()
	r.out.Session = Value[SessionKind]{Value: k, Layer: r.out.Provider.Layer, Backend: r.out.Provider.Backend}
	mismatch := func(kind Kind, name string, l Layer, accepts []SessionKind) {
		if !slices.Contains(accepts, k) {
			r.problems = append(r.problems, &SessionKindError{
				Provider: p.Name, ProviderLayer: r.out.Provider.Layer, Session: k,
				Kind: kind, Name: name, Layer: l, Accepts: accepts,
			})
		}
	}
	if e, ok := r.reg.entry(KindEngine, r.out.Engine.Value); ok {
		mismatch(KindEngine, e.Name, r.out.Engine.Layer, e.accepts())
	}
	kube := []SessionKind{SessionKubernetes}
	if r.out.VCluster.Value {
		mismatch(KindVCluster, keyVCluster, r.out.VCluster.Layer, kube)
	}
	for _, a := range r.out.Addons {
		mismatch(KindAddon, a.Name, a.Layer, kube)
	}
}

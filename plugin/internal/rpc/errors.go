// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package rpc is the gRPC implementation of the engine protocol: the server
// a plugin serves around an engine.Driver, and the client that makes a
// plugin look like an engine.Driver again.
package rpc

import (
	"context"
	"encoding/json"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin/enginev1"
)

// The kinds of typed error an Error detail names.
const (
	kindNotFound      = "not-found"
	kindWrongCluster  = "wrong-cluster"
	kindNotKubernetes = "not-kubernetes"
	kindBlock         = "block"
	kindCapability    = "capability"
	kindCheck         = "check"
	kindSessionKind   = "session-kind"
	kindUnknown       = "unknown"
)

// sentinels are the engine package's sentinel errors the protocol carries.
func sentinels() map[string]error {
	return map[string]error{
		kindNotFound:      engine.ErrNotFound,
		kindWrongCluster:  engine.ErrWrongCluster,
		kindNotKubernetes: engine.ErrNotKubernetes,
	}
}

// checkJSON is a CheckError on the wire: its problems as typed errors.
type checkJSON struct {
	Engine   string            `json:"engine"`
	Problems []*enginev1.Error `json:"problems"`
}

// toError is err as an Error detail: its typed error when it has one the
// protocol knows, else only its message.
func toError(err error) *enginev1.Error {
	e := &enginev1.Error{Message: err.Error()}
	marshal := func(kind string, v any) *enginev1.Error {
		if b, jerr := json.Marshal(v); jerr == nil {
			e.Kind, e.Json = kind, b
		}
		return e
	}
	var (
		check *engine.CheckError
		block *engine.BlockError
		capab *engine.CapabilityError
		sess  *engine.SessionKindError
		unk   *engine.UnknownError
	)
	switch {
	case errors.As(err, &check):
		j := checkJSON{Engine: check.Engine}
		for _, p := range check.Problems {
			j.Problems = append(j.Problems, toError(p))
		}
		return marshal(kindCheck, j)
	case errors.As(err, &block):
		return marshal(kindBlock, block)
	case errors.As(err, &capab):
		return marshal(kindCapability, capab)
	case errors.As(err, &sess):
		return marshal(kindSessionKind, sess)
	case errors.As(err, &unk):
		return marshal(kindUnknown, unk)
	default:
	}
	for kind, s := range sentinels() {
		if errors.Is(err, s) {
			e.Kind = kind
			return e
		}
	}
	return e
}

// fromError rebuilds the typed error an Error detail carries: a
// remoteError with the message the other side wrote, wrapping the typed
// error when it names one this side knows.
func fromError(e *enginev1.Error) error {
	if e == nil {
		return nil
	}
	re := &remoteError{msg: e.GetMessage()}
	if s, ok := sentinels()[e.GetKind()]; ok {
		re.typed = s
		return re
	}
	var v error
	switch e.GetKind() {
	case kindCheck:
		var j checkJSON
		if json.Unmarshal(e.GetJson(), &j) == nil {
			c := &engine.CheckError{Engine: j.Engine}
			for _, p := range j.Problems {
				c.Problems = append(c.Problems, unwrapRemote(fromError(p)))
			}
			v = c
		}
	case kindBlock:
		v = decodeInto(e, &engine.BlockError{})
	case kindCapability:
		v = decodeInto(e, &engine.CapabilityError{})
	case kindSessionKind:
		v = decodeInto(e, &engine.SessionKindError{})
	case kindUnknown:
		v = decodeInto(e, &engine.UnknownError{})
	default:
	}
	re.typed = v
	return re
}

// unwrapRemote returns the typed error inside a remoteError, so a
// CheckError's problems are the engine's own types, as in process.
func unwrapRemote(err error) error {
	var re *remoteError
	if errors.As(err, &re) && re.typed != nil {
		return re.typed
	}
	return err
}

func decodeInto[T error](e *enginev1.Error, v T) error {
	if json.Unmarshal(e.GetJson(), v) != nil {
		return nil
	}
	return v
}

// remoteError is an error from the other side of the wire: its message as
// the other side wrote it, wrapping the typed error it carried, if any.
type remoteError struct {
	typed error
	msg   string
}

func (e *remoteError) Error() string { return e.msg }
func (e *remoteError) Unwrap() error { return e.typed }

// toStatus is err as a gRPC status carrying its Error detail.
func toStatus(err error) error {
	if err == nil {
		return nil
	}
	code := codes.Unknown
	switch {
	case errors.Is(err, context.Canceled):
		code = codes.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		code = codes.DeadlineExceeded
	case errors.Is(err, engine.ErrNotFound):
		code = codes.NotFound
	default:
	}
	st := status.New(code, err.Error())
	if withDetail, derr := st.WithDetails(toError(err)); derr == nil {
		st = withDetail
	}
	return st.Err()
}

// fromStatus rebuilds the error a call failed with. A canceled or timed-out
// call wraps the context's error.
func fromStatus(err error) error {
	if err == nil {
		return nil
	}
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	for _, d := range st.Details() {
		if e, ok := d.(*enginev1.Error); ok {
			if re := fromError(e); re != nil {
				return withContext(st.Code(), re)
			}
		}
	}
	return withContext(st.Code(), &remoteError{msg: st.Message()})
}

func withContext(c codes.Code, err error) error {
	re, ok := err.(*remoteError)
	if !ok || re.typed != nil {
		return err
	}
	switch c {
	case codes.Canceled:
		re.typed = context.Canceled
	case codes.DeadlineExceeded:
		re.typed = context.DeadlineExceeded
	default:
	}
	return re
}

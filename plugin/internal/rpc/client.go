// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin"
	"github.com/blairham/stack-spec/plugin/enginev1"
	"github.com/blairham/stack-spec/stack"
)

// remoteDriver is an engine plugin's driver.
type remoteDriver struct {
	client   enginev1.EngineClient
	schema   *plugin.Schema
	name     string
	sessions []engine.SessionKind
}

// Sessions implements engine.KindedDriver: the kinds the plugin's driver
// reported, empty (kubernetes alone) when it reported none.
func (d *remoteDriver) Sessions() []engine.SessionKind { return d.sessions }

// NewDriver asks the plugin on c for its driver and returns it as an
// engine.Driver.
func NewDriver(ctx context.Context, c *Conn) (engine.Driver, error) {
	client := enginev1.NewEngineClient(c.Conn)
	info, err := client.Driver(ctx, &enginev1.DriverRequest{})
	if err != nil {
		return nil, fromStatus(err)
	}
	d := &remoteDriver{client: client, name: info.GetName()}
	for _, k := range info.GetSessions() {
		d.sessions = append(d.sessions, engine.SessionKind(k))
	}
	if len(info.GetOptionsSchema()) > 0 {
		var s plugin.Schema
		if err := json.Unmarshal(info.GetOptionsSchema(), &s); err != nil {
			return nil, fmt.Errorf("the plugin's options schema: %w", err)
		}
		d.schema = &s
	}
	return d, nil
}

func (d *remoteDriver) Name() string { return d.name }

// Options returns new raw options checked against the plugin's schema, or
// nil when the plugin takes none.
func (d *remoteDriver) Options() any {
	if d.schema == nil {
		return nil
	}
	return plugin.NewRawOptions(d.schema)
}

// Open opens an engine in the plugin. The engine.Driver contract gives Open
// no context, so the call is bounded only by the plugin's lifetime.
func (d *remoteDriver) Open(options any) (engine.Engine, error) {
	var b []byte
	if options != nil && (reflect.ValueOf(options).Kind() != reflect.Pointer || !reflect.ValueOf(options).IsNil()) {
		o, ok := options.(*plugin.RawOptions)
		if !ok {
			return nil, fmt.Errorf("engine %q: options are %T, want *plugin.RawOptions", d.name, options)
		}
		var err error
		if b, err = o.YAML(); err != nil {
			return nil, err
		}
	}
	reply, err := d.client.Open(context.Background(), &enginev1.OpenRequest{OptionsYaml: b})
	if err != nil {
		return nil, fromStatus(err)
	}
	return &remoteServices{&remoteEngine{
		client: d.client, id: reply.GetId(), name: reply.GetName(), caps: fromCapabilities(reply.GetCapabilities()),
	}}, nil
}

// remoteEngine is an engine opened in a plugin: the engine.Engine half;
// remoteServices adds the engine.Services half.
type remoteEngine struct {
	client enginev1.EngineClient
	id     string
	name   string
	caps   engine.Capabilities
}

func (e *remoteEngine) Name() string                      { return e.name }
func (e *remoteEngine) Capabilities() engine.Capabilities { return e.caps }

func encodeStack(s *stack.Stack) ([]byte, error) {
	if s == nil {
		return nil, errors.New("no stack")
	}
	return stack.Encode(s)
}

func (e *remoteEngine) Check(ctx context.Context, s *stack.Stack, sess engine.Session) error {
	b, err := encodeStack(s)
	if err != nil {
		return err
	}
	_, err = e.client.Check(ctx, &enginev1.CheckRequest{Id: e.id, StackYaml: b, Session: toSession(ctx, sess)})
	return fromStatus(err)
}

// progress reads a Progress stream: events go to sink, and the environment
// message, if any, is returned.
func progress(stream interface {
	Recv() (*enginev1.Progress, error)
}, sink engine.EventSink,
) (*engine.Environment, error) {
	var env *engine.Environment
	for {
		m, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return env, nil
		}
		if err != nil {
			return nil, fromStatus(err)
		}
		switch k := m.GetKind().(type) {
		case *enginev1.Progress_Event:
			if sink != nil {
				sink.Event(fromEvent(k.Event))
			}
		case *enginev1.Progress_Environment:
			env = fromEnvironment(k.Environment)
		default:
		}
	}
}

func (e *remoteEngine) Up(
	ctx context.Context, s *stack.Stack, sess engine.Session, ref engine.Ref, opts engine.UpOptions,
) (*engine.Environment, error) {
	b, err := encodeStack(s)
	if err != nil {
		return nil, err
	}
	stream, err := e.client.Up(ctx, &enginev1.UpRequest{
		Id: e.id, StackYaml: b, Session: toSession(ctx, sess), Ref: toRef(ref),
	})
	if err != nil {
		return nil, fromStatus(err)
	}
	env, err := progress(stream, opts.Events)
	if err != nil {
		return nil, err
	}
	if env == nil {
		return nil, fmt.Errorf("engine %q: up ended without an environment", e.name)
	}
	return env, nil
}

func (e *remoteEngine) Down(ctx context.Context, sess engine.Session, ref engine.Ref, opts engine.DownOptions) error {
	stream, err := e.client.Down(ctx, &enginev1.DownRequest{
		Id: e.id, Session: toSession(ctx, sess), Ref: toRef(ref), KeepVolumes: opts.KeepVolumes,
	})
	if err != nil {
		return fromStatus(err)
	}
	_, err = progress(stream, opts.Events)
	return err
}

func (e *remoteEngine) envRequest(ctx context.Context, sess engine.Session, ref engine.Ref) *enginev1.EnvRequest {
	return &enginev1.EnvRequest{Id: e.id, Session: toSession(ctx, sess), Ref: toRef(ref)}
}

func (e *remoteEngine) Status(ctx context.Context, sess engine.Session, ref engine.Ref) (*engine.Status, error) {
	r, err := e.client.Status(ctx, e.envRequest(ctx, sess, ref))
	if err != nil {
		return nil, fromStatus(err)
	}
	return fromStatusReply(r), nil
}

func (e *remoteEngine) Describe(ctx context.Context, sess engine.Session, ref engine.Ref) (*engine.Description, error) {
	r, err := e.client.Describe(ctx, e.envRequest(ctx, sess, ref))
	if err != nil {
		return nil, fromStatus(err)
	}
	return fromDescribeReply(r), nil
}

func (e *remoteEngine) Endpoints(ctx context.Context, sess engine.Session, ref engine.Ref) ([]engine.Endpoint, error) {
	r, err := e.client.Endpoints(ctx, e.envRequest(ctx, sess, ref))
	if err != nil {
		return nil, fromStatus(err)
	}
	return fromEndpoints(r.GetEndpoints()), nil
}

// remoteServices is an engine opened in a plugin, with its service
// operations.
type remoteServices struct{ *remoteEngine }

func (e *remoteServices) svcRequest(
	ctx context.Context,
	sess engine.Session,
	svc engine.ServiceRef,
) *enginev1.ServiceRequest {
	return &enginev1.ServiceRequest{Id: e.id, Session: toSession(ctx, sess), Service: toServiceRef(svc)}
}

func (e *remoteServices) Scale(ctx context.Context, sess engine.Session, svc engine.ServiceRef, replicas int) error {
	_, err := e.client.Scale(ctx, &enginev1.ScaleRequest{
		Id: e.id, Session: toSession(ctx, sess), Service: toServiceRef(svc), Replicas: int64(replicas),
	})
	return fromStatus(err)
}

func (e *remoteServices) Restart(ctx context.Context, sess engine.Session, svc engine.ServiceRef) error {
	_, err := e.client.Restart(ctx, e.svcRequest(ctx, sess, svc))
	return fromStatus(err)
}

func (e *remoteServices) Kill(
	ctx context.Context,
	sess engine.Session,
	svc engine.ServiceRef,
	opts engine.KillOptions,
) error {
	_, err := e.client.Kill(ctx, &enginev1.KillRequest{
		Id: e.id, Session: toSession(ctx, sess), Service: toServiceRef(svc), Replica: toReplica(opts.Replica),
	})
	return fromStatus(err)
}

func (e *remoteServices) Ready(ctx context.Context, sess engine.Session, svc engine.ServiceRef) (bool, error) {
	r, err := e.client.Ready(ctx, e.svcRequest(ctx, sess, svc))
	if err != nil {
		return false, fromStatus(err)
	}
	return r.GetReady(), nil
}

func (e *remoteServices) Logs(
	ctx context.Context, sess engine.Session, svc engine.ServiceRef, opts engine.LogOptions, w io.Writer,
) error {
	stream, err := e.client.Logs(ctx, &enginev1.LogsRequest{
		Id: e.id, Session: toSession(ctx, sess), Service: toServiceRef(svc),
		Replica: toReplica(opts.Replica), Tail: int64(opts.Tail), Follow: opts.Follow,
	})
	if err != nil {
		return fromStatus(err)
	}
	for {
		c, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fromStatus(err)
		}
		if _, err := w.Write(c.GetData()); err != nil {
			return err
		}
	}
}

func (e *remoteServices) Exec(
	ctx context.Context, sess engine.Session, svc engine.ServiceRef, req engine.ExecRequest,
) (*engine.ExecResult, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := e.client.Exec(ctx)
	if err != nil {
		return nil, fromStatus(err)
	}
	if err := stream.Send(&enginev1.ExecInput{Kind: &enginev1.ExecInput_Request{Request: &enginev1.ExecRequest{
		Id: e.id, Session: toSession(ctx, sess), Service: toServiceRef(svc),
		Replica: toReplica(req.Replica), Command: req.Command, Stdin: req.Stdin != nil,
	}}}); err != nil {
		return nil, fromStatus(err)
	}
	if req.Stdin != nil {
		go sendStdin(stream, req.Stdin)
	} else if err := stream.CloseSend(); err != nil {
		return nil, fromStatus(err)
	}
	for {
		m, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("engine %q: exec ended without an exit code", e.name)
		}
		if err != nil {
			return nil, fromStatus(err)
		}
		switch k := m.GetKind().(type) {
		case *enginev1.ExecOutput_Stdout:
			if req.Stdout != nil {
				if _, err := req.Stdout.Write(k.Stdout); err != nil {
					return nil, err
				}
			}
		case *enginev1.ExecOutput_Stderr:
			if req.Stderr != nil {
				if _, err := req.Stderr.Write(k.Stderr); err != nil {
					return nil, err
				}
			}
		case *enginev1.ExecOutput_ExitCode:
			return &engine.ExecResult{ExitCode: int(k.ExitCode)}, nil
		default:
		}
	}
}

// sendStdin sends r as standard input messages, then closes it.
func sendStdin(stream enginev1.Engine_ExecClient, r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if serr := stream.Send(
				&enginev1.ExecInput{Kind: &enginev1.ExecInput_Stdin{Stdin: append([]byte(nil), buf[:n]...)}},
			); serr != nil {
				return
			}
		}
		if err != nil {
			_ = stream.Send(
				&enginev1.ExecInput{Kind: &enginev1.ExecInput_StdinClosed{StdinClosed: true}},
			) //nolint:errcheck // the command may be done already
			_ = stream.CloseSend() //nolint:errcheck // as above
			return
		}
	}
}

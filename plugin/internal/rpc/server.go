// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"

	goplugin "github.com/hashicorp/go-plugin"
	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin"
	"github.com/blairham/stack-spec/plugin/enginev1"
	"github.com/blairham/stack-spec/stack"
)

// Conn is what a launched engine plugin dispenses: its connection.
type Conn struct {
	Conn *grpc.ClientConn
}

// EnginePlugin adapts an engine driver to go-plugin, on both sides: the
// plugin sets Driver and serves; the caller leaves it nil and dispenses a
// *Conn.
type EnginePlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	Driver engine.Driver
}

// GRPCServer implements goplugin.GRPCPlugin.
func (p *EnginePlugin) GRPCServer(_ *goplugin.GRPCBroker, s *grpc.Server) error {
	enginev1.RegisterEngineServer(s, NewServer(p.Driver))
	return nil
}

// GRPCClient implements goplugin.GRPCPlugin.
func (*EnginePlugin) GRPCClient(_ context.Context, _ *goplugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return &Conn{Conn: c}, nil
}

// Server serves one engine driver: the engines it opened, by ID.
type Server struct {
	enginev1.UnimplementedEngineServer
	driver  engine.Driver
	engines map[string]engine.Engine
	mu      sync.Mutex
	next    int
}

// NewServer returns a server for d.
func NewServer(d engine.Driver) *Server {
	return &Server{driver: d, engines: map[string]engine.Engine{}}
}

// Driver implements enginev1.EngineServer.
func (s *Server) Driver(context.Context, *enginev1.DriverRequest) (*enginev1.DriverInfo, error) {
	info := &enginev1.DriverInfo{Name: s.driver.Name()}
	if k, ok := s.driver.(engine.KindedDriver); ok {
		for _, kind := range k.Sessions() {
			info.Sessions = append(info.Sessions, string(kind))
		}
	}
	if o := s.driver.Options(); o != nil {
		b, err := json.Marshal(plugin.SchemaOf(o))
		if err != nil {
			return nil, toStatus(err)
		}
		info.OptionsSchema = b
	}
	return info, nil
}

// Open implements enginev1.EngineServer: it decodes the options strictly
// into the driver's type and opens an engine.
func (s *Server) Open(_ context.Context, r *enginev1.OpenRequest) (*enginev1.OpenReply, error) {
	opts, err := decodeOptions(s.driver.Name(), s.driver.Options(), r.GetOptionsYaml())
	if err != nil {
		return nil, toStatus(err)
	}
	e, err := s.driver.Open(opts)
	if err != nil {
		return nil, toStatus(err)
	}
	s.mu.Lock()
	s.next++
	id := strconv.Itoa(s.next)
	s.engines[id] = e
	s.mu.Unlock()
	return &enginev1.OpenReply{Id: id, Name: e.Name(), Capabilities: toCapabilities(e.Capabilities())}, nil
}

// decodeOptions decodes b strictly into want, the driver's options value.
func decodeOptions(name string, want any, b []byte) (any, error) {
	empty := len(bytes.TrimSpace(b)) == 0
	if want == nil {
		var v any
		if !empty && yaml.Unmarshal(b, &v) == nil && v != nil {
			if m, ok := v.(map[string]any); !ok || len(m) > 0 {
				return nil, fmt.Errorf("engine %q takes no options", name)
			}
		}
		return nil, nil //nolint:nilnil // no options for a driver that takes none
	}
	if empty {
		return want, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(want); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("engine %q options: %w", name, err)
	}
	return want, nil
}

func (s *Server) engine(id string) (engine.Engine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.engines[id]
	if !ok {
		return nil, toStatus(fmt.Errorf("no engine %q is open", id))
	}
	return e, nil
}

func (s *Server) services(id string) (engine.Services, error) { return s.engine(id) }

func decodeStack(b []byte) (*stack.Stack, error) {
	s, err := stack.Decode("stack.yaml", b)
	if err != nil {
		return nil, toStatus(err)
	}
	return s, nil
}

// Check implements enginev1.EngineServer.
func (s *Server) Check(ctx context.Context, r *enginev1.CheckRequest) (*enginev1.Empty, error) {
	e, err := s.engine(r.GetId())
	if err != nil {
		return nil, err
	}
	st, err := decodeStack(r.GetStackYaml())
	if err != nil {
		return nil, err
	}
	return &enginev1.Empty{}, toStatus(e.Check(ctx, st, fromSession(r.GetSession())))
}

// progressSink sends events on a stream, one at a time.
type progressSink struct {
	send func(*enginev1.Progress) error
	mu   sync.Mutex
}

func (p *progressSink) Event(e engine.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.send(
		&enginev1.Progress{Kind: &enginev1.Progress_Event{Event: toEvent(e)}},
	) //nolint:errcheck // a lost event is not the call's failure
}

// Up implements enginev1.EngineServer.
func (s *Server) Up(r *enginev1.UpRequest, stream enginev1.Engine_UpServer) error {
	e, err := s.engine(r.GetId())
	if err != nil {
		return err
	}
	st, err := decodeStack(r.GetStackYaml())
	if err != nil {
		return err
	}
	sink := &progressSink{send: stream.Send}
	env, err := e.Up(
		stream.Context(),
		st,
		fromSession(r.GetSession()),
		fromRef(r.GetRef()),
		engine.UpOptions{Events: sink},
	)
	if err != nil {
		return toStatus(err)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return stream.Send(&enginev1.Progress{Kind: &enginev1.Progress_Environment{Environment: toEnvironment(env)}})
}

// Down implements enginev1.EngineServer.
func (s *Server) Down(r *enginev1.DownRequest, stream enginev1.Engine_DownServer) error {
	e, err := s.engine(r.GetId())
	if err != nil {
		return err
	}
	sink := &progressSink{send: stream.Send}
	return toStatus(e.Down(stream.Context(), fromSession(r.GetSession()), fromRef(r.GetRef()),
		engine.DownOptions{Events: sink, KeepVolumes: r.GetKeepVolumes()}))
}

// Status implements enginev1.EngineServer.
func (s *Server) Status(ctx context.Context, r *enginev1.EnvRequest) (*enginev1.StatusReply, error) {
	e, err := s.engine(r.GetId())
	if err != nil {
		return nil, err
	}
	st, err := e.Status(ctx, fromSession(r.GetSession()), fromRef(r.GetRef()))
	if err != nil {
		return nil, toStatus(err)
	}
	return toStatusReply(st), nil
}

// Describe implements enginev1.EngineServer.
func (s *Server) Describe(ctx context.Context, r *enginev1.EnvRequest) (*enginev1.DescribeReply, error) {
	e, err := s.engine(r.GetId())
	if err != nil {
		return nil, err
	}
	d, err := e.Describe(ctx, fromSession(r.GetSession()), fromRef(r.GetRef()))
	if err != nil {
		return nil, toStatus(err)
	}
	return toDescribeReply(d), nil
}

// Endpoints implements enginev1.EngineServer.
func (s *Server) Endpoints(ctx context.Context, r *enginev1.EnvRequest) (*enginev1.EndpointList, error) {
	e, err := s.engine(r.GetId())
	if err != nil {
		return nil, err
	}
	eps, err := e.Endpoints(ctx, fromSession(r.GetSession()), fromRef(r.GetRef()))
	if err != nil {
		return nil, toStatus(err)
	}
	return &enginev1.EndpointList{Endpoints: toEndpoints(eps)}, nil
}

// Scale implements enginev1.EngineServer.
func (s *Server) Scale(ctx context.Context, r *enginev1.ScaleRequest) (*enginev1.Empty, error) {
	svc, err := s.services(r.GetId())
	if err != nil {
		return nil, err
	}
	return &enginev1.Empty{}, toStatus(svc.Scale(ctx, fromSession(r.GetSession()),
		fromServiceRef(r.GetService()), int(r.GetReplicas())))
}

// Restart implements enginev1.EngineServer.
func (s *Server) Restart(ctx context.Context, r *enginev1.ServiceRequest) (*enginev1.Empty, error) {
	svc, err := s.services(r.GetId())
	if err != nil {
		return nil, err
	}
	return &enginev1.Empty{}, toStatus(svc.Restart(ctx, fromSession(r.GetSession()), fromServiceRef(r.GetService())))
}

// Kill implements enginev1.EngineServer.
func (s *Server) Kill(ctx context.Context, r *enginev1.KillRequest) (*enginev1.Empty, error) {
	svc, err := s.services(r.GetId())
	if err != nil {
		return nil, err
	}
	return &enginev1.Empty{}, toStatus(svc.Kill(ctx, fromSession(r.GetSession()), fromServiceRef(r.GetService()),
		engine.KillOptions{Replica: fromReplica(r.GetReplica())}))
}

// Ready implements enginev1.EngineServer.
func (s *Server) Ready(ctx context.Context, r *enginev1.ServiceRequest) (*enginev1.ReadyReply, error) {
	svc, err := s.services(r.GetId())
	if err != nil {
		return nil, err
	}
	ok, err := svc.Ready(ctx, fromSession(r.GetSession()), fromServiceRef(r.GetService()))
	if err != nil {
		return nil, toStatus(err)
	}
	return &enginev1.ReadyReply{Ready: ok}, nil
}

// writerFunc is an io.Writer that hands each write to f, one at a time.
type writerFunc struct {
	f  func([]byte) error
	mu *sync.Mutex
}

func (w writerFunc) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.f(bytes.Clone(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Logs implements enginev1.EngineServer.
func (s *Server) Logs(r *enginev1.LogsRequest, stream enginev1.Engine_LogsServer) error {
	svc, err := s.services(r.GetId())
	if err != nil {
		return err
	}
	w := writerFunc{mu: &sync.Mutex{}, f: func(b []byte) error { return stream.Send(&enginev1.Chunk{Data: b}) }}
	return toStatus(svc.Logs(stream.Context(), fromSession(r.GetSession()), fromServiceRef(r.GetService()),
		engine.LogOptions{Replica: fromReplica(r.GetReplica()), Tail: int(r.GetTail()), Follow: r.GetFollow()}, w))
}

// Exec implements enginev1.EngineServer: the first message is the request;
// the rest are standard input until it is closed.
func (s *Server) Exec(stream enginev1.Engine_ExecServer) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	req := first.GetRequest()
	if req == nil {
		return toStatus(errors.New("exec: the first message is not a request"))
	}
	svc, err := s.services(req.GetId())
	if err != nil {
		return err
	}
	var stdin io.Reader = bytes.NewReader(nil)
	if req.GetStdin() {
		pr, pw := io.Pipe()
		stdin = pr
		go pumpStdin(stream, pw)
		defer pr.Close() //nolint:errcheck // the command is done with its input
	}
	mu := &sync.Mutex{}
	stdout := writerFunc{mu: mu, f: func(b []byte) error {
		return stream.Send(&enginev1.ExecOutput{Kind: &enginev1.ExecOutput_Stdout{Stdout: b}})
	}}
	stderr := writerFunc{mu: mu, f: func(b []byte) error {
		return stream.Send(&enginev1.ExecOutput{Kind: &enginev1.ExecOutput_Stderr{Stderr: b}})
	}}
	res, err := svc.Exec(stream.Context(), fromSession(req.GetSession()), fromServiceRef(req.GetService()),
		engine.ExecRequest{
			Stdin: stdin, Stdout: stdout, Stderr: stderr,
			Replica: fromReplica(req.GetReplica()), Command: req.GetCommand(),
		})
	if err != nil {
		return toStatus(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return stream.Send(&enginev1.ExecOutput{Kind: &enginev1.ExecOutput_ExitCode{ExitCode: int64(res.ExitCode)}})
}

// pumpStdin copies the host's standard input messages into w until the host
// closes it or the stream ends.
func pumpStdin(stream enginev1.Engine_ExecServer, w *io.PipeWriter) {
	for {
		m, err := stream.Recv()
		if err != nil {
			_ = w.CloseWithError(err) //nolint:errcheck // nothing more to say
			return
		}
		switch k := m.GetKind().(type) {
		case *enginev1.ExecInput_Stdin:
			if _, werr := w.Write(k.Stdin); werr != nil {
				return
			}
		case *enginev1.ExecInput_StdinClosed:
			_ = w.Close() //nolint:errcheck // a pipe's close does not fail
			return
		default:
		}
	}
}

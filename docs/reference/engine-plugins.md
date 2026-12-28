# Engine plugins

An engine is written once, against `engine.Driver`, and runs either inside a tool's process or as a
plugin binary the tool downloads. The plugin protocol is the `plugin` module,
`github.com/blairham/stack-spec/plugin`, released on its own tags (`plugin/vX.Y.Z`). It is a separate
module so the main module stays free of dependencies: only a tool that hosts plugins, and an engine
that ships as one, import it.

## The family

| | |
|---|---|
| Family | `stack-engine` |
| Address type | `stack/engine`, so a published engine is `[<registry>/]<namespace>/stack/engine/<name>` |
| Protocol | `1` (`plugin.ProtocolVersion`) |
| Handshake cookie | `STACK_ENGINE_PLUGIN=stack-engine` |

Within protocol 1 messages only gain fields. A breaking change is protocol 2, and hosts keep
speaking 1 for at least a minor release.

## Writing a plugin

A plugin's `main` is one line; the driver is the same one a program registers in process:

```go
package main

import "github.com/blairham/stack-spec/plugin/serve"

func main() { serve.Engine(myengine.Driver()) }
```

Publish it with plugin-registry's `publish` at the `stack/engine/<name>` address, declaring family
`stack-engine` and protocol `1`.

## Hosting a plugin

```go
m := launch.New(launch.Options{Host: "mytool"}) // plugin-registry's shared plugin host
defer m.Close()
d, err := dial.Engine(ctx, m, launch.Spec{Path: path, Name: "stack/engine/web"})
err = engines.Register(d)                           // an engine.Registry
var sessions []backends.SessionKind
for _, k := range engine.SessionsOf(d) {                // what the plugin's driver reported
	sessions = append(sessions, backends.SessionKind(k))
}
err = backendsReg.AddEngine(backends.Entry{Name: d.Name(), Options: d.Options, Sessions: sessions})
```

The driver reports the session kinds its engines run on before one is opened: a plugin whose driver
is an `engine.KindedDriver` (a `Sessions` method) sends them with its name and options schema, and
the dialed driver is a `KindedDriver` too. `engine.SessionsOf` returns kubernetes alone for a driver
that says nothing. The kinds go in the backends entry, so `Resolve` knows that a docker-only engine
needs no cluster.

The driver's `Options` returns `*plugin.RawOptions`: YAML checked against the JSON schema the plugin
reports, so `backends.Resolve` and `backends.Override` decode a backend's `engineOptions` for it
without knowing their Go type. The plugin decodes them strictly into its own type when the engine
is opened.

## What crosses the wire

- **The stack** travels as a stack file (`stack.Encode`, read back with `stack.Decode`). The file
  format, not the Go types, is the contract, so host and plugin may build against different
  versions of this module.
- **The session** travels as data minted for each call: the cluster's provider, name and ID, its
  kind, and the kubeconfig its `Kubeconfig` returned or the Docker endpoint (host and TLS material)
  its `Docker` returned. An error from the session travels too, and the plugin's session returns it.
  The plugin runs on the host's machine, so a kubeconfig's credential plugins and a local Docker
  socket work as they do in process.
- **Progress**: `Up` and `Down` stream `engine.Event`s to the caller's `EventSink`, and `Up` ends
  with the environment.
- **Streams**: `Logs` streams output to the caller's writer; `Exec` streams standard input to the
  plugin and standard output and error back, ending with the exit code.
- **Errors**: `engine.ErrNotFound`, `ErrWrongCluster`, `ErrNotKubernetes`, `*CheckError` (with its
  `*BlockError` and `*CapabilityError` problems), `*SessionKindError` and `*UnknownError` cross as
  typed errors, so `errors.Is` and `errors.As` work as they do in process. Any other error crosses
  as its message.

The gRPC service is `stackspec.engine.v1.Engine`, in `plugin/proto/stackspec/engine/v1/engine.proto`
(generated with protoc-gen-go v1.36.11 and protoc-gen-go-grpc v1.6.1).

## Conformance

`plugin/dial`'s tests serve an in-memory engine as a real plugin process and run the
`conformance.Engine` suite against the dialed driver, so the protocol is held to the same contract
as an engine in process.

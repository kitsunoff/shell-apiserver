# ADR-0002: Provider Contract and Script I/O

## Status

Accepted

## Context

Shell API Server delegates all CRUD operations to shell scripts. We need a stable contract
between the Go layer and provider scripts that is:

- Simple to implement in any language
- Predictable for error handling
- Compatible with Kubernetes API semantics

## Decision

### Provider Layout

Each provider is a directory containing executable scripts:

```
/providers/
  dockercontainer/
    schema.yaml     # CRD manifest (resource definition)
    create.sh       # stdin: JSON object → stdout: JSON object
    read.sh         # args: <name> → stdout: JSON object
    list.sh         # stdout: JSON list
    update.sh       # args: <name>, stdin: JSON object → stdout: JSON object
    delete.sh       # args: <name> → exit 0 or error
    watch.sh        # stdout: stream of JSON events (long-running)
```

### schema.yaml

The schema file is a standard Kubernetes CRD manifest. See [ADR-0007](0007-crd-as-schema-format.md)
for full specification.

Minimal example:

```yaml
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: dockercontainers.shell.io
spec:
  group: shell.io
  names:
    kind: DockerContainer
    plural: dockercontainers
    shortNames: [dc]
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                image:
                  type: string
            status:
              type: object
              properties:
                phase:
                  type: string
      additionalPrinterColumns:
        - name: Image
          type: string
          jsonPath: .spec.image
        - name: Phase
          type: string
          jsonPath: .status.phase
      subresources:
        status: {}
```

### Input Contract

| Script     | Arguments     | Stdin         | Environment        |
|------------|---------------|---------------|--------------------|
| read.sh    | `<name>`      | —             | `NAMESPACE`        |
| list.sh    | —             | —             | `NAMESPACE`        |
| create.sh  | —             | JSON object   | `NAMESPACE`        |
| update.sh  | `<name>`      | JSON object   | `NAMESPACE`        |
| delete.sh  | `<name>`      | —             | `NAMESPACE`        |
| watch.sh   | —             | —             | `NAMESPACE`        |

### Output Contract

All scripts write JSON to stdout.

**Single object** (read.sh, create.sh, update.sh):

```json
{
  "apiVersion": "shell.io/v1",
  "kind": "DockerContainer",
  "metadata": {
    "name": "my-app",
    "namespace": "default"
  },
  "spec": { ... },
  "status": { ... }
}
```

**List object** (list.sh):

```json
{
  "apiVersion": "shell.io/v1",
  "kind": "DockerContainerList",
  "metadata": {},
  "items": [ ... ]
}
```

**Watch events** (watch.sh):

```json
{"type": "ADDED",    "object": { ... }}
{"type": "MODIFIED", "object": { ... }}
{"type": "DELETED",  "object": { ... }}
```

### Exit Codes

| Code | HTTP Status | Meaning              |
|------|-------------|----------------------|
| 0    | 200/201     | Success              |
| 1    | 500         | Generic error        |
| 2    | 404         | Not found            |
| 3    | 409         | Conflict             |
| 4    | 422         | Invalid input        |

Stderr is for debug logging only — not parsed, not converted to K8s Status.

## Consequences

### Positive

- **Language agnostic** — bash, python, ruby, compiled binaries all work
- **Easy to test** — run scripts directly from command line
- **Clear boundaries** — Go layer handles HTTP/K8s, scripts handle business logic
- **Debuggable** — stderr shows what went wrong

### Negative

- **Process overhead** — each request spawns a process
- **No connection pooling** — scripts must establish connections each time
- **Serialization overhead** — JSON encode/decode on every call

### Mitigations

- For high-throughput scenarios, providers can implement long-running daemons
  and scripts can communicate via Unix socket or similar
- Future: optional "daemon mode" where provider runs as a service

## Alternatives Considered

### gRPC/Protocol Buffers

Use gRPC for provider communication instead of JSON/stdin/stdout.

Rejected because:

- Requires code generation
- Higher barrier to entry for simple providers
- JSON is human-readable for debugging

### Plugin system (Go plugins or Wasm)

Load providers as compiled plugins.

Rejected because:

- Go plugins have version compatibility issues
- Wasm adds runtime complexity
- Loses the "edit script, reload" development experience

### HTTP-based providers

Each provider runs as HTTP server, Go layer proxies requests.

Not rejected, but deferred:

- Could be a future "provider protocol v2"
- Useful for high-performance providers
- Current stdin/stdout is simpler for getting started

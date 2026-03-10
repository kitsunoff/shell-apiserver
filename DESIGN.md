# Shell API Server — Design Document

## Concept

Shell API Server is a Kubernetes Aggregated API Server where all CRUD operations are
implemented as shell scripts. There is **no storage backend** — no etcd, no in-memory store.
Every operation reads from or writes to **reality directly**.

> See [ADR-0001](docs/adr/0001-shell-based-storage-backend.md) for the rationale.

```
kubectl get dockercontainer my-app
        ↓
aggregated apiserver
        ↓
   read.sh my-app
        ↓
   docker inspect my-app
        ↓
   JSON → runtime.Object → response
```

No reconcile loop. No desired state. No controller. The script IS the API handler.

---

## Architecture

```
┌─────────────────────────────────────────────────┐
│               kube-apiserver                    │
│         (aggregation layer)                     │
└──────────────────┬──────────────────────────────┘
                   │  APIService registration
                   ▼
┌─────────────────────────────────────────────────┐
│           shell-apiserver (Go)                  │
│                                                 │
│  HTTP verb → shell executor → runtime.Object   │
│                                                 │
│  GET    /resource/:name  →  read.sh   <name>   │
│  GET    /resource        →  list.sh            │
│  POST   /resource        →  create.sh  (stdin) │
│  PUT    /resource/:name  →  update.sh  (stdin) │
│  DELETE /resource/:name  →  delete.sh <name>   │
│  GET    ?watch=true      →  watch.sh           │
└──────────────────┬──────────────────────────────┘
                   │
        ┌──────────▼──────────┐
        │   provider scripts  │
        └─────────────────────┘
```

---

## Provider Contract

> Full specification in [ADR-0002](docs/adr/0002-provider-contract.md).

Each provider is a directory with a CRD schema and shell scripts:

```
/providers/dockercontainer/
  schema.yaml     # CRD manifest (defines resource)
  create.sh       # stdin: JSON → stdout: JSON
  read.sh         # args: <name> → stdout: JSON
  list.sh         # stdout: JSON list
  update.sh       # args: <name>, stdin: JSON → stdout: JSON
  delete.sh       # args: <name> → exit 0 or error
  watch.sh        # stdout: stream of JSON events
```

### Schema (CRD format)

> See [ADR-0007](docs/adr/0007-crd-as-schema-format.md) for details.

The `schema.yaml` is a standard Kubernetes CRD manifest:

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

This gives you:

- `kubectl api-resources` — shows dockercontainers with shortName `dc`
- `kubectl get dc` — custom columns (Image, Phase)
- `kubectl explain dc.spec` — field documentation
- `/status` subresource — separate RBAC for status updates

### Exit Codes

| Code | HTTP Status | Meaning         |
|------|-------------|-----------------|
| 0    | 200/201     | Success         |
| 1    | 500         | Generic error   |
| 2    | 404         | Not found       |
| 3    | 409         | Conflict        |
| 4    | 422         | Invalid input   |

---

## Go Layer

> Design philosophy in [ADR-0003](docs/adr/0003-thin-go-layer.md).

The Go layer is intentionally thin:

| Responsibility | Go Layer | Provider |
|---------------|----------|----------|
| HTTP routing | ✓ | |
| JSON ↔ Object | ✓ | |
| Exit code → HTTP | ✓ | |
| Watch streaming | ✓ | |
| Caching | | ✓ |
| Concurrency | | ✓ |
| Consistency | | ✓ |

---

## List Optimization

> Full strategy in [ADR-0004](docs/adr/0004-list-optimization.md).

**Preferred**: Atomic `list.sh` that returns all objects in one call.

**Fallback**: If absent, Go calls `list-names.sh` + parallel `read.sh`.

Filtering (labels, fields) happens in Go layer post-fetch.

---

## Watch

> Implementation details in [ADR-0005](docs/adr/0005-watch-implementation.md).

Each watcher spawns a `watch.sh` process. Events are streamed as newline-delimited JSON:

```json
{"type": "ADDED",    "object": {...}}
{"type": "MODIFIED", "object": {...}}
{"type": "DELETED",  "object": {...}}
```

Provider chooses event source: polling, `docker events`, `inotify`, database triggers, etc.

---

## Concurrency & Caching

> Decision rationale in [ADR-0006](docs/adr/0006-concurrency-and-caching.md).

**Not handled in Go layer.** Providers implement their own:

- Concurrency: `flock`, database locks, optimistic checks
- Caching: if needed, with appropriate TTL/invalidation

---

## Registration

```yaml
apiVersion: apiregistration.k8s.io/v1
kind: APIService
metadata:
  name: v1.shell.io
spec:
  group: shell.io
  version: v1
  service:
    name: shell-apiserver
    namespace: kube-system
  groupPriorityMinimum: 100
  versionPriority: 100
```

---

## What You Get for Free

- **RBAC** — standard ClusterRole/RoleBinding
- **Audit logging** — via kube-apiserver
- **kubectl** — get, describe, delete, watch, -o json/yaml
- **Admission webhooks** — can layer on top
- **OpenAPI / kubectl explain** — from schema.yaml

---

## Comparison

| | shell-apiserver | shell-operator | Crossplane Provider |
|---|---|---|---|
| State backend | None (reality) | etcd (CRs) | etcd (CRs) |
| Language | Shell | Shell | Go |
| Owns API | Yes (aggregated) | No (CRD) | Yes (aggregated) |
| Reconcile loop | No | Yes | Yes |
| Complexity | Minimal | Low | High |

---

## Non-Goals

- No storage — scripts may use their own persistence, apiserver does not
- No reconcile loop — use shell-operator if you need eventual consistency
- No GitOps — this is imperative, not declarative
- No auto-generated CRDs — schema defined manually

---

## Decisions

1. **Status subresource** — always in `read.sh` output, no separate script
2. **Multi-version** — single version only, no conversion
3. **Pagination** — deferred (not in v1)
4. **Multiple instances** — deferred (not in v1)
5. **Provider config** — no `provider.yaml`, all config from `schema.yaml`
6. **Error handling** — stderr is debug info only, not converted to K8s Status
7. **Provider discovery** — scan provider directories at startup, no hot reload

---

## Architecture Decision Records

All major decisions are documented in [docs/adr/](docs/adr/README.md):

- [ADR-0001: Shell-based Storage Backend](docs/adr/0001-shell-based-storage-backend.md)
- [ADR-0002: Provider Contract](docs/adr/0002-provider-contract.md)
- [ADR-0003: Thin Go Layer](docs/adr/0003-thin-go-layer.md)
- [ADR-0004: List Optimization](docs/adr/0004-list-optimization.md)
- [ADR-0005: Watch Implementation](docs/adr/0005-watch-implementation.md)
- [ADR-0006: Concurrency and Caching](docs/adr/0006-concurrency-and-caching.md)
- [ADR-0007: CRD as Schema Format](docs/adr/0007-crd-as-schema-format.md)

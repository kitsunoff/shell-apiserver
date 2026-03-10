# ADR-0001: Shell-based Storage Backend

## Status

Accepted

## Context

Kubernetes API servers typically use etcd as a storage backend. The standard flow is:

```
kubectl → kube-apiserver → etcd (source of truth)
                ↓
          controllers → reconcile → reality
```

This creates a separation between "desired state" (etcd) and "actual state" (reality).
Controllers continuously reconcile these two states.

For some use cases, this indirection is unnecessary:

- Exposing existing systems (Docker, cloud APIs, databases) via Kubernetes API
- Building imperative APIs where the action IS the side effect
- Prototyping without etcd infrastructure

## Decision

Shell API Server uses **reality as the storage backend**. There is no etcd, no in-memory
store, no desired state. Every API operation directly reads from or writes to the real world.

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

The source of truth is the real world: running containers, files on disk, cloud APIs,
databases, network state.

## Consequences

### Positive

- **No storage infrastructure** — no etcd cluster to manage
- **Always fresh data** — reads go directly to reality, no stale cache
- **Simpler mental model** — what you see is what exists
- **Language agnostic** — any script that outputs JSON works
- **Rapid prototyping** — bash script = working API in minutes

### Negative

- **No desired state** — cannot express "I want X to exist" and let a controller handle it
- **No reconciliation** — if reality changes outside the API, there's no drift detection
- **No transactions** — multiple operations are not atomic
- **No history** — no built-in audit trail of past states (unless scripts implement it)
- **Consistency is provider's responsibility** — see ADR-0006

### Neutral

- **Performance depends on scripts** — fast scripts = fast API, slow scripts = slow API
- **Watch implementation varies** — some realities have event streams (docker events),
  others require polling

## Alternatives Considered

### CRD + Controller (shell-operator pattern)

Store desired state in etcd via CRDs, run shell scripts in reconciliation loop.

Rejected because:

- Requires etcd
- Adds reconciliation complexity
- Designed for eventual consistency, not imperative operations

### In-memory cache with shell sync

Cache objects in memory, sync periodically with shell scripts.

Rejected because:

- Creates two sources of truth (cache vs reality)
- Cache invalidation is hard
- Contradicts "reality is storage" philosophy

## References

- [Kubernetes API Server Architecture](https://kubernetes.io/docs/concepts/overview/components/#kube-apiserver)
- [Aggregated API Servers](https://kubernetes.io/docs/concepts/extend-kubernetes/api-extension/apiserver-aggregation/)
- [shell-operator by Flant](https://github.com/flant/shell-operator) — alternative approach with reconciliation

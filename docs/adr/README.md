# Architecture Decision Records

This directory contains Architecture Decision Records (ADRs) for Shell API Server.

## What is an ADR?

An ADR is a document that captures an important architectural decision made along with
its context and consequences.

## Index

| ADR | Title | Status |
|-----|-------|--------|
| [0001](0001-shell-based-storage-backend.md) | Shell-based Storage Backend | Accepted |
| [0002](0002-provider-contract.md) | Provider Contract and Script I/O | Accepted |
| [0003](0003-thin-go-layer.md) | Thin Go Layer Philosophy | Accepted |
| [0004](0004-list-optimization.md) | List Optimization Strategy | Accepted |
| [0005](0005-watch-implementation.md) | Watch Implementation | Accepted |
| [0006](0006-concurrency-and-caching.md) | Concurrency and Caching Left to Providers | Accepted |
| [0007](0007-crd-as-schema-format.md) | CRD as Schema Format | Accepted |

## Summary

Shell API Server is built on these core principles:

1. **Reality is storage** (ADR-0001) — No etcd, scripts read/write directly to real systems
2. **Simple contract** (ADR-0002) — stdin/stdout/exit codes, any language works
3. **Thin Go layer** (ADR-0003) — Go handles K8s protocol, providers handle logic
4. **Optimized list** (ADR-0004) — Atomic list.sh preferred, parallel fallback available
5. **Simple watch** (ADR-0005) — One watch.sh per watcher, multiplexing optional
6. **Provider autonomy** (ADR-0006) — Caching and concurrency are provider's choice
7. **CRD as schema** (ADR-0007) — Standard CRD YAML defines resource schema

## Creating New ADRs

Use the template:

```markdown
# ADR-NNNN: Title

## Status

Proposed | Accepted | Deprecated | Superseded by ADR-XXXX

## Context

What is the issue we're addressing?

## Decision

What did we decide?

## Consequences

What are the positive and negative results?

## Alternatives Considered

What other options were evaluated?

## References

Links to related documents, code, or external resources.
```

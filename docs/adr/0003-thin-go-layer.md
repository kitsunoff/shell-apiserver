# ADR-0003: Thin Go Layer Philosophy

## Status

Accepted

## Context

The Go layer sits between Kubernetes API machinery and shell scripts. We must decide
how much logic belongs in Go vs in provider scripts.

Two extremes:

1. **Fat Go layer** — caching, queuing, concurrency control, retry logic, watch multiplexing
2. **Thin Go layer** — just routing and JSON conversion, everything else in scripts

## Decision

**The Go layer is intentionally thin.**

It handles only:

- HTTP verb → script routing
- JSON ↔ runtime.Object conversion
- Exit code → HTTP status mapping
- Streaming stdout → watch.Interface
- Configurable timeouts per provider
- SIGTERM propagation for graceful shutdown

It does NOT handle:

- Caching
- Concurrency control / locking
- Retry logic
- Watch event deduplication
- State consistency

### Provider Responsibility Matrix

| Concern              | Go Layer | Provider Scripts      |
|----------------------|----------|-----------------------|
| HTTP routing         | ✓        |                       |
| JSON serialization   | ✓        |                       |
| Exit code mapping    | ✓        |                       |
| Watch streaming      | ✓        |                       |
| Timeouts             | ✓        |                       |
| Caching              |          | If needed             |
| Concurrency/locking  |          | flock, advisory locks |
| Watch events         |          | Polling, inotify, etc |
| Consistency          |          | Provider's semantics  |
| Retry on failure     |          | If needed             |

## Consequences

### Positive

- **Predictability** — `GET /resource/foo` always calls `read.sh foo`, no hidden logic
- **Debuggability** — run scripts manually to reproduce issues
- **Flexibility** — each provider implements what it needs
- **Simplicity** — less Go code = fewer bugs
- **Provider autonomy** — provider author knows their "reality" best

### Negative

- **No shared optimizations** — each provider reinvents caching if needed
- **Inconsistent behavior** — different providers may handle concurrency differently
- **More work for provider authors** — must think about edge cases

### Why This Makes Sense

Shell API Server is a **framework**, not a complete solution. The Go layer provides
Kubernetes API compatibility. Providers bring domain knowledge.

A DockerContainer provider knows:

- `docker events` gives real-time notifications
- Container names are unique
- `docker inspect` is fast

A CloudVM provider knows:

- Cloud API has rate limits (needs caching)
- VM creation takes minutes (needs async handling)
- API is eventually consistent (needs retry)

The Go layer cannot know these things. Putting generic caching/retry in Go would be
wrong for some providers and insufficient for others.

## Future Considerations

### Provider SDKs

For common patterns (caching, locking), we could provide helper libraries:

```bash
# In provider script
source /usr/lib/shell-apiserver/cache.sh
cached_read "my-key" 30 "expensive-command"
```

This keeps complexity in provider space, not Go layer.

## Alternatives Considered

### Fat Go layer with shell-operator patterns

Implement queues, caching, watch multiplexing in Go (like shell-operator does).

Rejected because:

- shell-operator has different goals (reconciliation, eventual consistency)
- Adds complexity that not all providers need
- Hides behavior from provider authors

### Middleware pattern

Allow providers to compose Go middleware (cache, retry, log).

Deferred because:

- Requires Go knowledge from provider authors
- Can be added later without breaking changes
- Current shell-only approach is simpler to start

## References

- [shell-operator architecture](https://github.com/flant/shell-operator) — fat Go layer example
- [Unix philosophy](https://en.wikipedia.org/wiki/Unix_philosophy) — do one thing well

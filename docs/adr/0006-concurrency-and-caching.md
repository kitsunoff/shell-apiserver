# ADR-0006: Concurrency and Caching Left to Providers

## Status

Accepted

## Context

Two common concerns in API design:

1. **Concurrency** — what happens when two `update.sh` run simultaneously?
2. **Caching** — should we cache read results to reduce script calls?

Both could be handled in the Go layer. We chose not to.

## Decision

### Concurrency: Provider's Responsibility

The Go layer does NOT implement:

- Request queuing
- Locking between scripts
- Optimistic concurrency control
- Serialization of write operations

Providers implement their own concurrency strategy using:

- `flock` for file-based locking
- Database transactions
- Optimistic checks (read-modify-write with version check)
- External coordination (etcd, Redis, Consul)

Example with flock:

```bash
#!/usr/bin/env bash
# update.sh with file locking

exec 200>/var/lock/myresource.lock
flock 200

# Critical section
current=$(read_current_state)
new_state=$(apply_update "$current" "$(cat)")
write_state "$new_state"

# Lock released when script exits
```

### Caching: Provider's Responsibility

The Go layer does NOT implement:

- Response caching
- TTL-based invalidation
- Cache warming
- Stale-while-revalidate

If a provider needs caching, they implement it themselves:

```bash
#!/usr/bin/env bash
# read.sh with simple caching

CACHE_FILE="/tmp/cache/$NAME"
CACHE_TTL=30

if [[ -f "$CACHE_FILE" ]]; then
  age=$(($(date +%s) - $(stat -c %Y "$CACHE_FILE")))
  if [[ $age -lt $CACHE_TTL ]]; then
    cat "$CACHE_FILE"
    exit 0
  fi
fi

# Cache miss or stale
result=$(fetch_from_reality)
echo "$result" | tee "$CACHE_FILE"
```

## Rationale

### Why not handle concurrency in Go?

**Different providers need different strategies:**

| Provider | Concurrency Model |
|----------|-------------------|
| DockerContainer | Docker handles it (atomic API) |
| FileConfig | flock on file |
| CloudVM | Cloud API handles it (optimistic) |
| Database | SQL transactions |

A generic queue in Go would be:

- Too restrictive for providers with built-in concurrency
- Insufficient for providers needing distributed locks
- Wrong abstraction level

**shell-operator's approach (queues in Go) works because:**

- It controls the reconciliation loop
- All hooks go through the same queue system
- Eventual consistency is the goal

Shell-apiserver is imperative — the script IS the operation, not a reconciliation step.

### Why not handle caching in Go?

**Caching creates consistency problems:**

```
Reality: container deleted
Cache: container exists
kubectl get: returns stale data ← BAD
```

The "reality is storage" philosophy means:

- Reads should reflect current reality
- Cache invalidation is impossible without knowing when reality changes
- Only the provider knows its consistency requirements

**Some providers should NOT cache:**

- Real-time metrics (always fresh)
- Security-sensitive data (no stale reads)
- Fast backends (caching adds latency)

**Some providers SHOULD cache:**

- Slow cloud APIs (rate limits)
- Expensive computations
- Data with known staleness tolerance

Only the provider author knows which category they're in.

## Consequences

### Positive

- **No incorrect generic solutions** — providers implement what's right for them
- **Simpler Go layer** — less code, fewer bugs
- **Clear responsibility** — provider authors know they must handle this
- **Flexibility** — sophisticated providers can use sophisticated strategies

### Negative

- **More work for providers** — must think about concurrency/caching
- **Potential inconsistency** — different providers behave differently
- **Easy to forget** — naive providers may have race conditions

### Mitigations

**Documentation** — clearly document that providers must handle concurrency.

**Examples** — provide reference implementations with proper locking.

**Helpers** — optional shell libraries for common patterns:

```bash
source /usr/lib/shell-apiserver/locking.sh
with_lock "myresource" update_logic
```

## Comparison with shell-operator

| Aspect | shell-operator | shell-apiserver |
|--------|----------------|-----------------|
| Concurrency | Go queues per hook | Provider's choice |
| Caching | Snapshots in memory | Provider's choice |
| Model | Eventual consistency | Reality is truth |
| Complexity | In Go layer | In provider |

shell-operator's approach makes sense for reconciliation loops.
shell-apiserver's approach makes sense for imperative APIs.

## References

- [ADR-0003: Thin Go Layer](0003-thin-go-layer.md)
- [flock(1)](https://linux.die.net/man/1/flock)
- [Optimistic concurrency control](https://en.wikipedia.org/wiki/Optimistic_concurrency_control)
- [shell-operator queues](https://flant.github.io/shell-operator/HOOKS.html)

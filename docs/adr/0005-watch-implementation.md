# ADR-0005: Watch Implementation

## Status

Accepted

## Context

Kubernetes watch allows clients to receive real-time updates:

```bash
kubectl get pods --watch
```

Under the hood, this opens a long-lived HTTP connection that streams events.

For shell-apiserver, we need to bridge shell script output to Kubernetes watch semantics.

### How etcd/kube-apiserver does it

```
┌─────────────────────────────────────────────────┐
│                    Cacher                        │
│                                                  │
│  watchCache (ring buffer)  →  cacheWatcher #1   │
│           ↑                 →  cacheWatcher #2   │
│           │                 →  cacheWatcher #3   │
│      Reflector                                   │
│           ↑                                      │
│     single etcd watch                            │
└─────────────────────────────────────────────────┘
```

One watch connection to etcd is multiplexed to many client watchers via an in-memory
cache. This is necessary because etcd cannot handle thousands of watch connections.

## Decision

### Simple approach: One watch.sh per watcher

Each `kubectl get --watch` spawns a new `watch.sh` process:

```go
func (r *REST) Watch(ctx context.Context, opts *internalversion.ListOptions) (watch.Interface, error) {
    cmd := exec.CommandContext(ctx, r.scriptPath("watch.sh"))
    cmd.Env = append(os.Environ(), "NAMESPACE="+opts.Namespace)

    stdout, _ := cmd.StdoutPipe()
    cmd.Start()

    ch := make(chan watch.Event)
    go func() {
        defer close(ch)
        scanner := bufio.NewScanner(stdout)
        for scanner.Scan() {
            event := r.parseWatchEvent(scanner.Text())
            ch <- event
        }
    }()

    return &shellWatch{ch: ch, cmd: cmd}, nil
}
```

### watch.sh contract

Long-running process that outputs newline-delimited JSON events:

```json
{"type": "ADDED",    "object": {...}}
{"type": "MODIFIED", "object": {...}}
{"type": "DELETED",  "object": {...}}
```

Initial state: On startup, emit ADDED for all existing objects.

### Event sources (provider's choice)

Providers can implement watch.sh using whatever mechanism fits their reality:

**Polling** (simple, works everywhere):

```bash
while true; do
  # Compare current state to previous
  # Emit events for differences
  sleep 5
done
```

**Native events** (efficient, if available):

```bash
# Docker
docker events --format json | while read event; do
  # Transform to Kubernetes event format
done

# Filesystem
inotifywait -m /path | while read event; do
  # Transform to Kubernetes event format
done
```

**External stream** (databases, message queues):

```bash
psql -c "LISTEN changes" | while read notification; do
  # Transform to Kubernetes event format
done
```

## Consequences

### Positive

- **Simple implementation** — no complex multiplexing logic in Go
- **Provider flexibility** — use whatever event source fits
- **Process isolation** — crashed watch.sh doesn't affect others
- **Easy debugging** — run `watch.sh` directly in terminal

### Negative

- **Resource overhead** — 10 watchers = 10 watch.sh processes
- **No event deduplication** — same event may be computed multiple times
- **Polling is wasteful** — if provider uses polling, N watchers = N polling loops

### When this becomes a problem

For most use cases (few watchers, events from native sources), this is fine.

Problems emerge when:

- Hundreds of concurrent watchers
- Provider uses polling (each watcher polls independently)
- Events are expensive to compute

## Lifecycle Management

### Graceful shutdown

Go layer sends SIGTERM to watch.sh on:

- Client disconnect
- Context cancellation
- Server shutdown

watch.sh should handle SIGTERM gracefully:

```bash
trap 'exit 0' TERM
while true; do
  # watch logic
done
```

### Crash recovery

If watch.sh exits unexpectedly:

- Current approach: client receives error, must reconnect
- Future: auto-restart with backoff (opt-in per provider)

## Alternatives Considered

### Server-Sent Events (SSE) from provider

Provider runs HTTP server, Go layer proxies SSE stream.

Deferred because:

- Requires more infrastructure from provider
- Current approach is simpler
- Can be added as "provider protocol v2"

### Kubernetes-native watch via CRD

Store state in CRD, use built-in watch.

Rejected because:

- Requires etcd
- Contradicts "reality is storage" philosophy
- This is what shell-operator does

### No watch support

Make watch unsupported, return error.

Rejected because:

- `kubectl get --watch` is too useful
- Many Kubernetes tools expect watch to work
- Better to have simple polling than nothing

## References

- [Kubernetes Watch API](https://kubernetes.io/docs/reference/using-api/api-concepts/#efficient-detection-of-changes)
- [K8s ASA: Watching and Caching](https://danielmangum.com/posts/k8s-asa-watching-and-caching/)
- [docker events](https://docs.docker.com/reference/cli/docker/system/events/)
- [inotifywait](https://linux.die.net/man/1/inotifywait)

# ADR-0004: List Optimization Strategy

## Status

Accepted

## Context

The naive implementation of `list.sh` calls `read.sh` for each object:

```bash
# Naive list.sh — O(N) subprocess calls
for name in $(docker ps -a --format '{{.Names}}'); do
  read.sh "$name"
done
```

With 100 containers, this spawns 100 processes. With 1000 containers, kubectl times out.

This is the one place where Go-layer optimization is justified.

## Decision

### Primary: Atomic list.sh

The recommended approach is an **atomic list.sh** that returns all objects in one call:

```bash
#!/usr/bin/env bash
# list.sh — single process, all data

docker ps -a --format json | jq -s '{
  apiVersion: "shell.io/v1",
  kind: "DockerContainerList",
  items: [.[] | {
    apiVersion: "shell.io/v1",
    kind: "DockerContainer",
    metadata: {name: .Names, namespace: env.NAMESPACE},
    spec: {image: .Image},
    status: {phase: .State}
  }]
}'
```

This requires duplicating some logic between `read.sh` and `list.sh`, but eliminates
the O(N) process overhead.

### Fallback: Parallel read.sh

If `list.sh` is absent, Go layer falls back to:

1. Call `list-names.sh` to get resource names (fast, returns just names)
2. Call `read.sh` in parallel for each name (configurable concurrency)
3. Collect results into a list

```go
func (r *REST) List(ctx context.Context, opts *internalversion.ListOptions) (runtime.Object, error) {
    // Prefer atomic list.sh
    if r.hasScript("list.sh") {
        return r.execList("list.sh")
    }

    // Fallback: parallel read
    names, err := r.execListNames("list-names.sh")
    if err != nil {
        return nil, err
    }

    return r.parallelRead(ctx, names, r.config.ListConcurrency)
}
```

### New script: list-names.sh

Optional script that returns just names (lightweight):

```bash
#!/usr/bin/env bash
# list-names.sh — just names, no details

docker ps -a --format '{{.Names}}'
```

Output: newline-separated names (not JSON, for simplicity).

## Consequences

### Positive

- **Atomic list.sh is fast** — one process, one response
- **Fallback preserves DRY** — `read.sh` logic not duplicated
- **Parallel execution** — N objects in ~1 RTT instead of N RTTs
- **Provider choice** — use atomic for speed, fallback for simplicity

### Negative

- **Atomic list.sh duplicates read.sh logic** — potential inconsistency
- **Parallel fallback has concurrency limits** — can overwhelm resources
- **Two scripts to maintain** — `list-names.sh` + `read.sh` for fallback

### Filtering

Label and field selectors are applied **in Go layer** after receiving list results:

```go
func (r *REST) List(ctx context.Context, opts *internalversion.ListOptions) (runtime.Object, error) {
    list := r.execList("list.sh")  // Get all objects

    // Filter in Go
    filtered := []runtime.Object{}
    for _, item := range list.Items {
        if opts.LabelSelector.Matches(item.Labels) &&
           opts.FieldSelector.Matches(getFields(item)) {
            filtered = append(filtered, item)
        }
    }

    return &MyResourceList{Items: filtered}, nil
}
```

This means `list.sh` can be simple — return everything, let Go filter.

## Alternatives Considered

### Pass filter to list.sh

Let `list.sh` handle filtering via environment variables:

```bash
LABEL_SELECTOR="app=web" list.sh
```

Rejected because:

- Parsing label selectors in bash is complex
- Go already has this logic built in
- Simpler to filter post-fetch

### Streaming list

Return objects one per line, stream to client:

```bash
list.sh | while read obj; do
  send_to_client "$obj"
done
```

Deferred because:

- Kubernetes List API expects complete response
- Pagination (`continue` token) is complex without storage
- Can revisit for very large datasets

### Caching list results

Cache `list.sh` output briefly to speed up repeated requests.

Rejected per ADR-0003 (thin Go layer), but could be added as opt-in feature later.

## References

- [Kubernetes List pagination](https://kubernetes.io/docs/reference/using-api/api-concepts/#retrieving-large-results-sets-in-chunks)
- [ADR-0003: Thin Go Layer](0003-thin-go-layer.md)

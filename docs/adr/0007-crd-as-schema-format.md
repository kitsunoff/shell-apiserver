# ADR-0007: CRD as Schema Format

## Status

Accepted

## Context

Shell-apiserver needs a way to define resource schemas for:

- API discovery (`kubectl api-resources`)
- Validation (reject invalid objects)
- OpenAPI generation (`kubectl explain`)
- Table printing (`kubectl get` columns)
- Subresources (status, scale)

Options considered:

1. **Go types** — compile-time, requires rebuilding for new resources
2. **Custom YAML format** — another format to learn
3. **CRD YAML** — existing format, well-documented, tooling exists

## Decision

Use **CustomResourceDefinition YAML** as the schema format for providers.

Each provider includes a `schema.yaml` that is a valid CRD manifest:

```yaml
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: dockercontainers.shell.io
spec:
  group: shell.io
  names:
    kind: DockerContainer
    listKind: DockerContainerList
    plural: dockercontainers
    singular: dockercontainer
    shortNames:
      - dc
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
                  description: Container image to run
            status:
              type: object
              properties:
                phase:
                  type: string
                  enum: [Pending, Running, Stopped, Failed]
      additionalPrinterColumns:
        - name: Image
          type: string
          jsonPath: .spec.image
        - name: Phase
          type: string
          jsonPath: .status.phase
        - name: Age
          type: date
          jsonPath: .metadata.creationTimestamp
      subresources:
        status: {}
```

At startup, shell-apiserver:

1. Scans provider directories for `schema.yaml`
2. Parses as CRD
3. Extracts schema, columns, subresources
4. Registers dynamic types using `unstructured.Unstructured`
5. Generates OpenAPI spec for discovery
6. Routes CRUD operations to provider scripts

## Supported CRD Fields

### Required

| Field | Purpose |
|-------|---------|
| `spec.group` | API group (e.g., `shell.io`) |
| `spec.names.kind` | Resource kind (e.g., `DockerContainer`) |
| `spec.names.plural` | Plural name for URLs |
| `spec.scope` | `Namespaced` or `Cluster` |
| `spec.versions[].name` | Version string (e.g., `v1`) |
| `spec.versions[].schema.openAPIV3Schema` | Validation schema |

### Optional (supported)

| Field | Purpose |
|-------|---------|
| `spec.names.singular` | Singular name |
| `spec.names.shortNames` | Short aliases (e.g., `dc` for `dockercontainer`) |
| `spec.names.listKind` | List type name |
| `spec.versions[].additionalPrinterColumns` | Custom `kubectl get` columns |
| `spec.versions[].subresources.status` | Enable `/status` subresource |
| `spec.versions[].subresources.scale` | Enable `/scale` subresource |
| `spec.versions[].deprecated` | Mark version as deprecated |
| `spec.versions[].deprecationWarning` | Warning message |

### Not supported (ignored)

| Field | Reason |
|-------|--------|
| `spec.conversion` | No multi-version conversion in v1 |
| `spec.preserveUnknownFields` | Always preserve (scripts may return extra fields) |
| `metadata.annotations` | CRD metadata not used |

## Consequences

### Positive

- **Familiar format** — Kubernetes users know CRD syntax
- **Tooling** — kubebuilder, controller-gen can generate schemas
- **Copy-paste** — can reuse CRDs from existing projects
- **Documentation** — CRD spec is well-documented
- **Validation** — OpenAPI schema works out of the box
- **kubectl explain** — works with OpenAPI descriptions

### Negative

- **Verbosity** — CRD format is verbose for simple cases
- **Full CRD features not needed** — we ignore conversion webhooks, etc.
- **Potential confusion** — it's a CRD file but not applied to cluster

### Mitigations

- Document clearly that `schema.yaml` is CRD format but not registered as CRD
- Provide minimal examples for common cases
- Consider supporting a "minimal" format in future (auto-expand to full CRD)

## Implementation Notes

### Parsing

Use `apiextensions.k8s.io/v1` types directly:

```go
import apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"

func loadSchema(path string) (*apiextensionsv1.CustomResourceDefinition, error) {
    data, _ := os.ReadFile(path)
    crd := &apiextensionsv1.CustomResourceDefinition{}
    yaml.Unmarshal(data, crd)
    return crd, nil
}
```

### Dynamic Type Registration

Use `unstructured.Unstructured` for runtime objects:

```go
import "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

func (r *ShellREST) Get(ctx context.Context, name string) (runtime.Object, error) {
    jsonBytes := r.exec("read.sh", name)

    obj := &unstructured.Unstructured{}
    obj.UnmarshalJSON(jsonBytes)

    // Set GVK from schema
    obj.SetGroupVersionKind(r.gvk)

    return obj, nil
}
```

### OpenAPI Generation

Convert CRD schema to OpenAPI spec for discovery:

```go
import "k8s.io/kube-openapi/pkg/spec3"

func generateOpenAPI(crd *apiextensionsv1.CustomResourceDefinition) *spec3.OpenAPI {
    // Convert CRD openAPIV3Schema to OpenAPI spec
    // Register with generic apiserver
}
```

### Table Printing

Use `additionalPrinterColumns` for `kubectl get`:

```go
func (r *ShellREST) ConvertToTable(ctx context.Context, obj runtime.Object, opts runtime.Object) (*metav1.Table, error) {
    // Apply jsonPath from additionalPrinterColumns
    // Build table rows
}
```

## Example: Minimal schema.yaml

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
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
```

This minimal schema enables basic CRUD. Add `properties`, `additionalPrinterColumns`,
etc. as needed.

## References

- [CRD Specification](https://kubernetes.io/docs/reference/kubernetes-api/extend-resources/custom-resource-definition-v1/)
- [Structural Schemas](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#specifying-a-structural-schema)
- [Additional Printer Columns](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#additional-printer-columns)
- [Subresources](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#subresources)

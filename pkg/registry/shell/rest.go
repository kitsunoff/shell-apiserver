// Package shell provides REST storage backed by shell scripts.
package shell

import (
	"context"
	"encoding/json"
	"fmt"

	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/apiserver/pkg/registry/rest"
	metainternalversion "k8s.io/apimachinery/pkg/apis/meta/internalversion"

	"k8s.io/sample-apiserver/pkg/provider"
	"k8s.io/sample-apiserver/pkg/shell"
)

// REST implements rest.Storage backed by shell scripts.
type REST struct {
	provider     *provider.Provider
	groupVersion schema.GroupVersion
	newListFunc  func() runtime.Object
}

var (
	_ rest.Storage              = &REST{}
	_ rest.Getter               = &REST{}
	_ rest.Lister               = &REST{}
	_ rest.Creater              = &REST{}
	_ rest.Updater              = &REST{}
	_ rest.GracefulDeleter      = &REST{}
	_ rest.Watcher              = &REST{}
	_ rest.Scoper               = &REST{}
	_ rest.SingularNameProvider = &REST{}
	_ rest.TableConvertor       = &REST{}
)

// NewREST creates a new REST storage for a provider.
func NewREST(p *provider.Provider) *REST {
	gvk := p.GroupVersionKind()
	return &REST{
		provider: p,
		groupVersion: schema.GroupVersion{
			Group:   gvk.Group,
			Version: gvk.Version,
		},
		newListFunc: func() runtime.Object {
			list := &unstructured.UnstructuredList{}
			list.SetGroupVersionKind(schema.GroupVersionKind{
				Group:   gvk.Group,
				Version: gvk.Version,
				Kind:    gvk.Kind + "List",
			})
			return list
		},
	}
}

// New returns a new instance of the resource.
func (r *REST) New() runtime.Object {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(r.provider.GroupVersionKind())
	return u
}

// Destroy cleans up resources.
func (r *REST) Destroy() {}

// NewList returns a new list instance.
func (r *REST) NewList() runtime.Object {
	return r.newListFunc()
}

// NamespaceScoped returns true if the resource is namespace-scoped.
func (r *REST) NamespaceScoped() bool {
	return r.provider.IsNamespaced()
}

// GetSingularName returns the singular name of the resource.
func (r *REST) GetSingularName() string {
	if r.provider.CRD.Spec.Names.Singular != "" {
		return r.provider.CRD.Spec.Names.Singular
	}
	return r.provider.CRD.Spec.Names.Plural
}

// Get retrieves an object by name.
func (r *REST) Get(ctx context.Context, name string, options *metav1.GetOptions) (runtime.Object, error) {
	namespace := r.getNamespace(ctx)

	result, err := r.provider.Executor.Exec(ctx, "read.sh", shell.ExecOptions{
		Args: []string{name},
		Env:  r.buildEnv(namespace),
	})
	if err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to execute read.sh: %w", err))
	}

	return r.handleResult(result, name, namespace)
}

// List retrieves a list of objects.
func (r *REST) List(ctx context.Context, options *metainternalversion.ListOptions) (runtime.Object, error) {
	namespace := r.getNamespace(ctx)

	var result *shell.Result
	var err error

	// Prefer atomic list.sh if available
	if r.provider.Executor.HasScript("list.sh") {
		result, err = r.provider.Executor.Exec(ctx, "list.sh", shell.ExecOptions{
			Env: r.buildEnv(namespace),
		})
	} else if r.provider.Executor.HasScript("list-names.sh") {
		// Fallback: get names and parallel read
		return r.listViaNames(ctx, namespace)
	} else {
		return nil, errors.NewInternalError(fmt.Errorf("provider has no list.sh or list-names.sh"))
	}

	if err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to execute list.sh: %w", err))
	}

	if !result.IsSuccess() {
		return nil, r.exitCodeToError(result.ExitCode, "", namespace)
	}

	list := &unstructured.UnstructuredList{}
	if err := json.Unmarshal(result.Stdout, list); err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to parse list output: %w", err))
	}

	// Set GVK on list
	list.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   r.groupVersion.Group,
		Version: r.groupVersion.Version,
		Kind:    r.provider.CRD.Spec.Names.Kind + "List",
	})

	return list, nil
}

// Create creates a new object.
func (r *REST) Create(ctx context.Context, obj runtime.Object, createValidation rest.ValidateObjectFunc, options *metav1.CreateOptions) (runtime.Object, error) {
	namespace := r.getNamespace(ctx)

	if createValidation != nil {
		if err := createValidation(ctx, obj); err != nil {
			return nil, err
		}
	}

	data, err := json.Marshal(obj)
	if err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to marshal object: %w", err))
	}

	result, execErr := r.provider.Executor.Exec(ctx, "create.sh", shell.ExecOptions{
		Stdin: data,
		Env:   r.buildEnv(namespace),
	})
	if execErr != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to execute create.sh: %w", execErr))
	}

	accessor, _ := meta.Accessor(obj)
	name := ""
	if accessor != nil {
		name = accessor.GetName()
	}

	return r.handleResult(result, name, namespace)
}

// Update updates an existing object.
func (r *REST) Update(ctx context.Context, name string, objInfo rest.UpdatedObjectInfo, createValidation rest.ValidateObjectFunc, updateValidation rest.ValidateObjectUpdateFunc, forceAllowCreate bool, options *metav1.UpdateOptions) (runtime.Object, bool, error) {
	namespace := r.getNamespace(ctx)

	// Get current object
	existing, err := r.Get(ctx, name, &metav1.GetOptions{})
	if err != nil && !errors.IsNotFound(err) {
		return nil, false, err
	}

	// Apply update
	updated, err := objInfo.UpdatedObject(ctx, existing)
	if err != nil {
		return nil, false, err
	}

	if updateValidation != nil && existing != nil {
		if err := updateValidation(ctx, updated, existing); err != nil {
			return nil, false, err
		}
	}

	data, err := json.Marshal(updated)
	if err != nil {
		return nil, false, errors.NewInternalError(fmt.Errorf("failed to marshal object: %w", err))
	}

	result, execErr := r.provider.Executor.Exec(ctx, "update.sh", shell.ExecOptions{
		Args:  []string{name},
		Stdin: data,
		Env:   r.buildEnv(namespace),
	})
	if execErr != nil {
		return nil, false, errors.NewInternalError(fmt.Errorf("failed to execute update.sh: %w", execErr))
	}

	obj, resultErr := r.handleResult(result, name, namespace)
	if resultErr != nil {
		return nil, false, resultErr
	}

	return obj, false, nil
}

// Delete deletes an object.
func (r *REST) Delete(ctx context.Context, name string, deleteValidation rest.ValidateObjectFunc, options *metav1.DeleteOptions) (runtime.Object, bool, error) {
	namespace := r.getNamespace(ctx)

	// Get current object for validation
	existing, err := r.Get(ctx, name, &metav1.GetOptions{})
	if err != nil {
		return nil, false, err
	}

	if deleteValidation != nil {
		if err := deleteValidation(ctx, existing); err != nil {
			return nil, false, err
		}
	}

	result, execErr := r.provider.Executor.Exec(ctx, "delete.sh", shell.ExecOptions{
		Args: []string{name},
		Env:  r.buildEnv(namespace),
	})
	if execErr != nil {
		return nil, false, errors.NewInternalError(fmt.Errorf("failed to execute delete.sh: %w", execErr))
	}

	if !result.IsSuccess() {
		return nil, false, r.exitCodeToError(result.ExitCode, name, namespace)
	}

	return existing, true, nil
}

// Watch watches for changes to objects.
func (r *REST) Watch(ctx context.Context, options *metainternalversion.ListOptions) (watch.Interface, error) {
	namespace := r.getNamespace(ctx)

	if !r.provider.Executor.HasScript("watch.sh") {
		return nil, errors.NewMethodNotSupported(r.provider.GroupVersionResource().GroupResource(), "watch")
	}

	lines, errs, err := r.provider.Executor.ExecStream(ctx, "watch.sh", shell.ExecOptions{
		Env: r.buildEnv(namespace),
	})
	if err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to start watch.sh: %w", err))
	}

	return newShellWatch(r.provider.GroupVersionKind(), lines, errs), nil
}

// listViaNames implements the fallback list using list-names.sh + parallel read.sh
func (r *REST) listViaNames(ctx context.Context, namespace string) (runtime.Object, error) {
	result, err := r.provider.Executor.Exec(ctx, "list-names.sh", shell.ExecOptions{
		Env: r.buildEnv(namespace),
	})
	if err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to execute list-names.sh: %w", err))
	}

	if !result.IsSuccess() {
		return nil, r.exitCodeToError(result.ExitCode, "", namespace)
	}

	// Parse names (newline-separated)
	names := parseNames(result.Stdout)

	// Parallel read
	items := make([]unstructured.Unstructured, 0, len(names))
	for _, name := range names {
		obj, err := r.Get(ctx, name, &metav1.GetOptions{})
		if err != nil {
			// Skip not found errors (object may have been deleted)
			if errors.IsNotFound(err) {
				continue
			}
			return nil, err
		}

		u, ok := obj.(*unstructured.Unstructured)
		if ok {
			items = append(items, *u)
		}
	}

	list := &unstructured.UnstructuredList{Items: items}
	list.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   r.groupVersion.Group,
		Version: r.groupVersion.Version,
		Kind:    r.provider.CRD.Spec.Names.Kind + "List",
	})

	return list, nil
}

func (r *REST) handleResult(result *shell.Result, name, namespace string) (runtime.Object, error) {
	if !result.IsSuccess() {
		return nil, r.exitCodeToError(result.ExitCode, name, namespace)
	}

	obj := &unstructured.Unstructured{}
	if err := json.Unmarshal(result.Stdout, obj); err != nil {
		return nil, errors.NewInternalError(fmt.Errorf("failed to parse output: %w", err))
	}

	// Set GVK
	obj.SetGroupVersionKind(r.provider.GroupVersionKind())

	return obj, nil
}

func (r *REST) exitCodeToError(code shell.ExitCode, name, namespace string) error {
	gr := r.provider.GroupVersionResource().GroupResource()

	switch code {
	case shell.ExitNotFound:
		return errors.NewNotFound(gr, name)
	case shell.ExitConflict:
		return errors.NewConflict(gr, name, fmt.Errorf("resource conflict"))
	case shell.ExitInvalid:
		return errors.NewBadRequest("invalid input")
	default:
		return errors.NewInternalError(fmt.Errorf("script exited with code %d", code))
	}
}

func (r *REST) buildEnv(namespace string) map[string]string {
	env := map[string]string{}
	if namespace != "" {
		env["NAMESPACE"] = namespace
	}
	return env
}

func (r *REST) getNamespace(ctx context.Context) string {
	if r.provider.IsNamespaced() {
		ns, _ := request.NamespaceFrom(ctx)
		return ns
	}
	return ""
}

func parseNames(data []byte) []string {
	var names []string
	for _, line := range splitLines(data) {
		if line != "" {
			names = append(names, line)
		}
	}
	return names
}

func splitLines(data []byte) []string {
	var lines []string
	start := 0
	for i, b := range data {
		if b == '\n' {
			lines = append(lines, string(data[start:i]))
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

// ConvertToTable converts objects to table format for kubectl get.
func (r *REST) ConvertToTable(ctx context.Context, obj runtime.Object, tableOptions runtime.Object) (*metav1.Table, error) {
	return rest.NewDefaultTableConvertor(r.provider.GroupVersionResource().GroupResource()).ConvertToTable(ctx, obj, tableOptions)
}

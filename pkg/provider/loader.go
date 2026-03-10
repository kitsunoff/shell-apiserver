// Package provider handles discovery and loading of shell providers.
package provider

import (
	"fmt"
	"os"
	"path/filepath"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"k8s.io/sample-apiserver/pkg/shell"
)

// Provider represents a loaded shell provider with its schema and executor.
type Provider struct {
	// Name is the provider directory name (e.g., "dockercontainer").
	Name string
	// Dir is the absolute path to the provider directory.
	Dir string
	// CRD is the parsed CustomResourceDefinition from schema.yaml.
	CRD *apiextensionsv1.CustomResourceDefinition
	// Executor runs scripts for this provider.
	Executor *shell.Executor
}

// GroupVersionKind returns the GVK for the provider's resource.
// Uses the first served version from the CRD.
func (p *Provider) GroupVersionKind() schema.GroupVersionKind {
	version := ""
	for _, v := range p.CRD.Spec.Versions {
		if v.Served {
			version = v.Name
			break
		}
	}
	return schema.GroupVersionKind{
		Group:   p.CRD.Spec.Group,
		Version: version,
		Kind:    p.CRD.Spec.Names.Kind,
	}
}

// GroupVersionResource returns the GVR for the provider's resource.
func (p *Provider) GroupVersionResource() schema.GroupVersionResource {
	gvk := p.GroupVersionKind()
	return schema.GroupVersionResource{
		Group:    gvk.Group,
		Version:  gvk.Version,
		Resource: p.CRD.Spec.Names.Plural,
	}
}

// IsNamespaced returns true if the resource is namespace-scoped.
func (p *Provider) IsNamespaced() bool {
	return p.CRD.Spec.Scope == apiextensionsv1.NamespaceScoped
}

// Loader discovers and loads providers from a directory.
type Loader struct {
	// ProvidersDir is the base directory containing provider subdirectories.
	ProvidersDir string
}

// NewLoader creates a new Loader for the given providers directory.
func NewLoader(providersDir string) *Loader {
	return &Loader{
		ProvidersDir: providersDir,
	}
}

// LoadAll discovers and loads all providers from the providers directory.
// Each subdirectory containing a schema.yaml is treated as a provider.
func (l *Loader) LoadAll() ([]*Provider, error) {
	entries, err := os.ReadDir(l.ProvidersDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read providers directory %s: %w", l.ProvidersDir, err)
	}

	var providers []*Provider
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		providerDir := filepath.Join(l.ProvidersDir, entry.Name())
		schemaPath := filepath.Join(providerDir, "schema.yaml")

		// Skip directories without schema.yaml
		if _, err := os.Stat(schemaPath); os.IsNotExist(err) {
			continue
		}

		provider, err := l.Load(entry.Name())
		if err != nil {
			return nil, fmt.Errorf("failed to load provider %s: %w", entry.Name(), err)
		}

		providers = append(providers, provider)
	}

	return providers, nil
}

// Load loads a single provider by name.
func (l *Loader) Load(name string) (*Provider, error) {
	providerDir := filepath.Join(l.ProvidersDir, name)
	schemaPath := filepath.Join(providerDir, "schema.yaml")

	// Read and parse schema.yaml
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read schema.yaml: %w", err)
	}

	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := yaml.Unmarshal(data, crd); err != nil {
		return nil, fmt.Errorf("failed to parse schema.yaml: %w", err)
	}

	// Validate required fields
	if err := validateCRD(crd); err != nil {
		return nil, fmt.Errorf("invalid schema.yaml: %w", err)
	}

	return &Provider{
		Name:     name,
		Dir:      providerDir,
		CRD:      crd,
		Executor: shell.NewExecutor(providerDir),
	}, nil
}

func validateCRD(crd *apiextensionsv1.CustomResourceDefinition) error {
	if crd.Spec.Group == "" {
		return fmt.Errorf("spec.group is required")
	}
	if crd.Spec.Names.Kind == "" {
		return fmt.Errorf("spec.names.kind is required")
	}
	if crd.Spec.Names.Plural == "" {
		return fmt.Errorf("spec.names.plural is required")
	}
	if len(crd.Spec.Versions) == 0 {
		return fmt.Errorf("spec.versions is required")
	}

	hasServed := false
	for _, v := range crd.Spec.Versions {
		if v.Served {
			hasServed = true
			break
		}
	}
	if !hasServed {
		return fmt.Errorf("at least one version must be served")
	}

	return nil
}

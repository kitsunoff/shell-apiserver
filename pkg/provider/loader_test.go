package provider

import (
	"os"
	"path/filepath"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

const validSchema = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: dockercontainers.shell.io
spec:
  group: shell.io
  names:
    kind: DockerContainer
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
            status:
              type: object
              properties:
                phase:
                  type: string
      additionalPrinterColumns:
        - name: Image
          type: string
          jsonPath: .spec.image
`

const clusterScopedSchema = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: clusters.shell.io
spec:
  group: shell.io
  names:
    kind: Cluster
    plural: clusters
  scope: Cluster
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
`

func setupTestProviders(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	// Create dockercontainer provider
	dcDir := filepath.Join(dir, "dockercontainer")
	if err := os.MkdirAll(dcDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dcDir, "schema.yaml"), []byte(validSchema), 0644); err != nil {
		t.Fatal(err)
	}
	// Create dummy scripts
	if err := os.WriteFile(filepath.Join(dcDir, "read.sh"), []byte("#!/bin/sh\necho '{}'"), 0755); err != nil {
		t.Fatal(err)
	}

	// Create cluster provider (cluster-scoped)
	clusterDir := filepath.Join(dir, "cluster")
	if err := os.MkdirAll(clusterDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clusterDir, "schema.yaml"), []byte(clusterScopedSchema), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a directory without schema.yaml (should be skipped)
	emptyDir := filepath.Join(dir, "empty")
	if err := os.MkdirAll(emptyDir, 0755); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestLoader_LoadAll(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	providers, err := loader.LoadAll()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(providers))
	}

	// Find dockercontainer provider
	var dcProvider *Provider
	for _, p := range providers {
		if p.Name == "dockercontainer" {
			dcProvider = p
			break
		}
	}

	if dcProvider == nil {
		t.Fatal("dockercontainer provider not found")
	}

	if dcProvider.CRD.Spec.Group != "shell.io" {
		t.Errorf("expected group shell.io, got %s", dcProvider.CRD.Spec.Group)
	}

	if dcProvider.CRD.Spec.Names.Kind != "DockerContainer" {
		t.Errorf("expected kind DockerContainer, got %s", dcProvider.CRD.Spec.Names.Kind)
	}
}

func TestLoader_Load(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	provider, err := loader.Load("dockercontainer")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if provider.Name != "dockercontainer" {
		t.Errorf("expected name dockercontainer, got %s", provider.Name)
	}

	if provider.Dir != filepath.Join(dir, "dockercontainer") {
		t.Errorf("expected dir %s, got %s", filepath.Join(dir, "dockercontainer"), provider.Dir)
	}

	if provider.Executor == nil {
		t.Error("expected executor to be set")
	}
}

func TestLoader_Load_NotFound(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	_, err := loader.Load("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent provider")
	}
}

func TestProvider_GroupVersionKind(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	provider, err := loader.Load("dockercontainer")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	gvk := provider.GroupVersionKind()

	if gvk.Group != "shell.io" {
		t.Errorf("expected group shell.io, got %s", gvk.Group)
	}
	if gvk.Version != "v1" {
		t.Errorf("expected version v1, got %s", gvk.Version)
	}
	if gvk.Kind != "DockerContainer" {
		t.Errorf("expected kind DockerContainer, got %s", gvk.Kind)
	}
}

func TestProvider_GroupVersionResource(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	provider, err := loader.Load("dockercontainer")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	gvr := provider.GroupVersionResource()

	if gvr.Group != "shell.io" {
		t.Errorf("expected group shell.io, got %s", gvr.Group)
	}
	if gvr.Version != "v1" {
		t.Errorf("expected version v1, got %s", gvr.Version)
	}
	if gvr.Resource != "dockercontainers" {
		t.Errorf("expected resource dockercontainers, got %s", gvr.Resource)
	}
}

func TestProvider_IsNamespaced(t *testing.T) {
	dir := setupTestProviders(t)
	loader := NewLoader(dir)

	// Namespaced provider
	dc, err := loader.Load("dockercontainer")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dc.IsNamespaced() {
		t.Error("expected dockercontainer to be namespaced")
	}

	// Cluster-scoped provider
	cluster, err := loader.Load("cluster")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cluster.IsNamespaced() {
		t.Error("expected cluster to be cluster-scoped")
	}
}

func TestValidateCRD(t *testing.T) {
	tests := []struct {
		name    string
		crd     *apiextensionsv1.CustomResourceDefinition
		wantErr bool
	}{
		{
			name: "valid CRD",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group: "shell.io",
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Kind:   "Test",
						Plural: "tests",
					},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{
						{Name: "v1", Served: true},
					},
				},
			},
			wantErr: false,
		},
		{
			name: "missing group",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Kind:   "Test",
						Plural: "tests",
					},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{
						{Name: "v1", Served: true},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "missing kind",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group: "shell.io",
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Plural: "tests",
					},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{
						{Name: "v1", Served: true},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "missing plural",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group: "shell.io",
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Kind: "Test",
					},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{
						{Name: "v1", Served: true},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "no versions",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group: "shell.io",
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Kind:   "Test",
						Plural: "tests",
					},
				},
			},
			wantErr: true,
		},
		{
			name: "no served versions",
			crd: &apiextensionsv1.CustomResourceDefinition{
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group: "shell.io",
					Names: apiextensionsv1.CustomResourceDefinitionNames{
						Kind:   "Test",
						Plural: "tests",
					},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{
						{Name: "v1", Served: false},
					},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCRD(tt.crd)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateCRD() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoader_LoadAll_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	loader := NewLoader(dir)

	providers, err := loader.LoadAll()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(providers) != 0 {
		t.Errorf("expected 0 providers, got %d", len(providers))
	}
}

func TestLoader_LoadAll_InvalidSchema(t *testing.T) {
	dir := t.TempDir()

	// Create provider with invalid schema
	providerDir := filepath.Join(dir, "invalid")
	if err := os.MkdirAll(providerDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(providerDir, "schema.yaml"), []byte("not: valid: yaml: {{"), 0644); err != nil {
		t.Fatal(err)
	}

	loader := NewLoader(dir)
	_, err := loader.LoadAll()
	if err == nil {
		t.Fatal("expected error for invalid schema")
	}
}

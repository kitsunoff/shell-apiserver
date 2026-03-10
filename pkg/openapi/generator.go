// Package openapi provides OpenAPI schema generation from CRD definitions.
package openapi

import (
	"fmt"

	"k8s.io/apiextensions-apiserver/pkg/controller/openapi/builder"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"k8s.io/sample-apiserver/pkg/provider"
)

// GenerateOpenAPIV3Config creates an OpenAPIV3Config from shell providers.
// It extracts OpenAPI schemas from CRD definitions and merges them.
func GenerateOpenAPIV3Config(providers []*provider.Provider) (*common.OpenAPIV3Config, error) {
	// Build OpenAPI specs for each provider
	var specs []*spec3.OpenAPI
	ignorePrefixes := []string{}

	for _, p := range providers {
		for _, version := range p.CRD.Spec.Versions {
			if !version.Served {
				continue
			}
			openapi, err := builder.BuildOpenAPIV3(p.CRD, version.Name, builder.Options{})
			if err != nil {
				return nil, fmt.Errorf("failed to build OpenAPI for %s/%s: %w",
					p.CRD.Spec.Group, version.Name, err)
			}
			specs = append(specs, openapi)

			// Add paths to ignore for SSA model lookup
			ignorePrefixes = append(ignorePrefixes,
				fmt.Sprintf("/apis/%s/%s", p.CRD.Spec.Group, version.Name))
		}
	}

	// Merge all specs
	var mergedDefinitions map[string]*spec.Schema
	if len(specs) > 0 {
		merged, err := builder.MergeSpecsV3(specs...)
		if err != nil {
			return nil, fmt.Errorf("failed to merge OpenAPI specs: %w", err)
		}
		if merged.Components != nil {
			mergedDefinitions = merged.Components.Schemas
		}
	}

	// Convert to common.OpenAPIDefinition
	definitions := make(map[string]common.OpenAPIDefinition)
	for name, schema := range mergedDefinitions {
		definitions[name] = common.OpenAPIDefinition{
			Schema: *schema,
		}
	}

	return &common.OpenAPIV3Config{
		Info: &spec.Info{
			InfoProps: spec.InfoProps{
				Title:   "Shell API Server",
				Version: "0.1.0",
			},
		},
		GetDefinitions: func(_ common.ReferenceCallback) map[string]common.OpenAPIDefinition {
			return definitions
		},
		IgnorePrefixes: ignorePrefixes,
	}, nil
}

/*
Copyright 2016 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package apiserver

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/apiserver/pkg/registry/rest"
	genericapiserver "k8s.io/apiserver/pkg/server"
	"k8s.io/klog/v2"

	"k8s.io/sample-apiserver/pkg/provider"
	shellregistry "k8s.io/sample-apiserver/pkg/registry/shell"
)

var (
	// Scheme defines methods for serializing and deserializing API objects.
	Scheme = runtime.NewScheme()
	// Codecs provides methods for retrieving codecs and serializers for specific
	// versions and content types.
	Codecs = serializer.NewCodecFactory(Scheme)
)

func init() {
	// we need to add the options to empty v1
	metav1.AddToGroupVersion(Scheme, schema.GroupVersion{Version: "v1"})

	// Add unversioned types
	unversioned := schema.GroupVersion{Group: "", Version: "v1"}
	Scheme.AddUnversionedTypes(unversioned,
		&metav1.Status{},
		&metav1.APIVersions{},
		&metav1.APIGroupList{},
		&metav1.APIGroup{},
		&metav1.APIResourceList{},
	)
}

// ExtraConfig holds custom apiserver config
type ExtraConfig struct {
	// ProvidersDir is the directory containing shell providers.
	ProvidersDir string
	// Providers are the loaded shell providers.
	Providers []*provider.Provider
}

// Config defines the config for the apiserver
type Config struct {
	GenericConfig *genericapiserver.RecommendedConfig
	ExtraConfig   ExtraConfig
}

// ShellServer contains state for the shell API server.
type ShellServer struct {
	GenericAPIServer *genericapiserver.GenericAPIServer
}

type completedConfig struct {
	GenericConfig genericapiserver.CompletedConfig
	ExtraConfig   *ExtraConfig
}

// CompletedConfig embeds a private pointer that cannot be instantiated outside of this package.
type CompletedConfig struct {
	*completedConfig
}

// Complete fills in any fields not set that are required to have valid data. It's mutating the receiver.
func (cfg *Config) Complete() CompletedConfig {
	c := completedConfig{
		cfg.GenericConfig.Complete(),
		&cfg.ExtraConfig,
	}

	return CompletedConfig{&c}
}

// New returns a new instance of ShellServer from the given config.
func (c completedConfig) New() (*ShellServer, error) {
	genericServer, err := c.GenericConfig.New("shell-apiserver", genericapiserver.NewEmptyDelegate())
	if err != nil {
		return nil, err
	}

	s := &ShellServer{
		GenericAPIServer: genericServer,
	}

	providers := c.ExtraConfig.Providers
	if len(providers) == 0 {
		klog.Warning("No providers found in ", c.ExtraConfig.ProvidersDir)
	}

	// Register provider types in scheme and group by API group
	groupProviders := make(map[string][]*provider.Provider)
	for _, p := range providers {
		group := p.CRD.Spec.Group
		groupProviders[group] = append(groupProviders[group], p)

		// Register the dynamic type in the scheme
		gvk := p.GroupVersionKind()
		gv := schema.GroupVersion{Group: gvk.Group, Version: gvk.Version}
		Scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		Scheme.AddKnownTypeWithName(gv.WithKind(gvk.Kind+"List"), &unstructured.UnstructuredList{})
		metav1.AddToGroupVersion(Scheme, gv)
	}

	// Install each API group
	for group, providerList := range groupProviders {
		if err := s.installAPIGroup(group, providerList); err != nil {
			return nil, fmt.Errorf("failed to install API group %s: %w", group, err)
		}
		klog.Infof("Installed API group %s with %d resources", group, len(providerList))
	}

	return s, nil
}

func (s *ShellServer) installAPIGroup(group string, providers []*provider.Provider) error {
	apiGroupInfo := genericapiserver.NewDefaultAPIGroupInfo(group, Scheme, metav1.ParameterCodec, Codecs)

	// Group providers by version
	versionProviders := make(map[string][]*provider.Provider)
	for _, p := range providers {
		gvk := p.GroupVersionKind()
		versionProviders[gvk.Version] = append(versionProviders[gvk.Version], p)
	}

	// Collect versions and create storage for each version
	var versions []schema.GroupVersion
	for version, vProviders := range versionProviders {
		storage := make(map[string]rest.Storage)

		for _, p := range vProviders {
			resourceName := p.CRD.Spec.Names.Plural
			storage[resourceName] = shellregistry.NewREST(p)
			klog.V(2).Infof("Registered resource %s/%s/%s", group, version, resourceName)
		}

		apiGroupInfo.VersionedResourcesStorageMap[version] = storage
		versions = append(versions, schema.GroupVersion{Group: group, Version: version})
	}

	// Set prioritized versions
	apiGroupInfo.PrioritizedVersions = versions

	return s.GenericAPIServer.InstallAPIGroup(&apiGroupInfo)
}

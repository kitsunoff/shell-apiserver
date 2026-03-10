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

package server

import (
	"context"
	"fmt"
	"io"
	"net"

	"github.com/spf13/cobra"

	utilerrors "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/apiserver/pkg/server"
	genericoptions "k8s.io/apiserver/pkg/server/options"
	"k8s.io/apiserver/pkg/util/compatibility"
	utilfeature "k8s.io/apiserver/pkg/util/feature"
	basecompatibility "k8s.io/component-base/compatibility"
	baseversion "k8s.io/component-base/version"
	netutils "k8s.io/utils/net"

	"k8s.io/sample-apiserver/pkg/apiserver"
	"k8s.io/sample-apiserver/pkg/openapi"
	"k8s.io/sample-apiserver/pkg/provider"
)

// ShellServerOptions contains state for the shell API server
type ShellServerOptions struct {
	RecommendedOptions       *genericoptions.RecommendedOptions
	ComponentGlobalsRegistry basecompatibility.ComponentGlobalsRegistry
	ProvidersDir             string

	StdOut io.Writer
	StdErr io.Writer

	AlternateDNS []string
}

// NewShellServerOptions returns a new ShellServerOptions
func NewShellServerOptions(out, errOut io.Writer) *ShellServerOptions {
	o := &ShellServerOptions{
		RecommendedOptions: genericoptions.NewRecommendedOptions(
			"", // No etcd path prefix - we don't use etcd
			apiserver.Codecs.LegacyCodec(),
		),
		ComponentGlobalsRegistry: compatibility.DefaultComponentGlobalsRegistry,
		ProvidersDir:             "/providers",

		StdOut: out,
		StdErr: errOut,
	}
	// Disable etcd - we use shell scripts instead
	o.RecommendedOptions.Etcd = nil
	return o
}

// NewCommandStartShellServer provides a CLI handler for 'start' command
func NewCommandStartShellServer(ctx context.Context, defaults *ShellServerOptions) *cobra.Command {
	o := *defaults
	cmd := &cobra.Command{
		Short: "Launch a shell API server",
		Long:  "Launch a shell API server that delegates CRUD operations to shell scripts",
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return defaults.ComponentGlobalsRegistry.Set()
		},
		RunE: func(c *cobra.Command, args []string) error {
			if err := o.Complete(); err != nil {
				return err
			}
			if err := o.Validate(args); err != nil {
				return err
			}
			if err := o.RunShellServer(c.Context()); err != nil {
				return err
			}
			return nil
		},
	}
	cmd.SetContext(ctx)

	// Register kube component for effective version
	defaults.ComponentGlobalsRegistry.ComponentGlobalsOrRegister(
		basecompatibility.DefaultKubeComponent,
		basecompatibility.NewEffectiveVersionFromString(baseversion.DefaultKubeBinaryVersion, "", ""),
		utilfeature.DefaultMutableFeatureGate,
	)

	flags := cmd.Flags()
	o.RecommendedOptions.AddFlags(flags)
	defaults.ComponentGlobalsRegistry.AddFlags(flags)
	flags.StringVar(&o.ProvidersDir, "providers-dir", o.ProvidersDir, "Directory containing shell providers")

	return cmd
}

// Validate validates ShellServerOptions
func (o ShellServerOptions) Validate(args []string) error {
	errors := []error{}
	errors = append(errors, o.RecommendedOptions.Validate()...)
	errors = append(errors, o.ComponentGlobalsRegistry.Validate()...)
	return utilerrors.NewAggregate(errors)
}

// Complete fills in fields required to have valid data
func (o *ShellServerOptions) Complete() error {
	return nil
}

// Config returns config for the api server given ShellServerOptions
func (o *ShellServerOptions) Config() (*apiserver.Config, error) {
	if err := o.RecommendedOptions.SecureServing.MaybeDefaultWithSelfSignedCerts("localhost", o.AlternateDNS, []net.IP{netutils.ParseIPSloppy("127.0.0.1")}); err != nil {
		return nil, fmt.Errorf("error creating self-signed certificates: %v", err)
	}

	// Load providers first to generate OpenAPI config
	loader := provider.NewLoader(o.ProvidersDir)
	providers, err := loader.LoadAll()
	if err != nil {
		return nil, fmt.Errorf("failed to load providers: %w", err)
	}

	serverConfig := server.NewRecommendedConfig(apiserver.Codecs)

	serverConfig.FeatureGate = o.ComponentGlobalsRegistry.FeatureGateFor(basecompatibility.DefaultKubeComponent)
	serverConfig.EffectiveVersion = o.ComponentGlobalsRegistry.EffectiveVersionFor(basecompatibility.DefaultKubeComponent)

	// Generate OpenAPI config from CRD schemas
	openAPIConfig, err := openapi.GenerateOpenAPIV3Config(providers)
	if err != nil {
		return nil, fmt.Errorf("failed to generate OpenAPI config: %w", err)
	}
	serverConfig.OpenAPIV3Config = openAPIConfig
	serverConfig.SkipOpenAPIInstallation = true

	if err := o.RecommendedOptions.ApplyTo(serverConfig); err != nil {
		return nil, err
	}

	config := &apiserver.Config{
		GenericConfig: serverConfig,
		ExtraConfig: apiserver.ExtraConfig{
			ProvidersDir: o.ProvidersDir,
			Providers:    providers,
		},
	}
	return config, nil
}

// RunShellServer starts a new ShellServer given ShellServerOptions
func (o ShellServerOptions) RunShellServer(ctx context.Context) error {
	config, err := o.Config()
	if err != nil {
		return err
	}

	srv, err := config.Complete().New()
	if err != nil {
		return err
	}

	srv.GenericAPIServer.AddPostStartHookOrDie("start-shell-server-informers", func(context server.PostStartHookContext) error {
		config.GenericConfig.SharedInformerFactory.Start(context.Done())
		return nil
	})

	return srv.GenericAPIServer.PrepareRun().RunWithContext(ctx)
}

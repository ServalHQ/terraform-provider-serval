package internal

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func mergeResourceRegistrations(ctx context.Context, prefix string, legacy []func() resource.Resource, generated map[string]func() resource.Resource) []func() resource.Resource {
	registrations := make(map[string]func() resource.Resource, len(legacy)+len(generated))
	for _, factory := range legacy {
		var metadata resource.MetadataResponse
		factory().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: prefix}, &metadata)
		registrations[strings.TrimPrefix(metadata.TypeName, prefix+"_")] = factory
	}
	for name, factory := range generated {
		registrations[name] = factory
	}
	return sortedFactories(registrations)
}

func mergeDataSourceRegistrations(ctx context.Context, prefix string, legacy []func() datasource.DataSource, generated map[string]func() datasource.DataSource) []func() datasource.DataSource {
	registrations := make(map[string]func() datasource.DataSource, len(legacy)+len(generated))
	for _, factory := range legacy {
		var metadata datasource.MetadataResponse
		factory().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: prefix}, &metadata)
		registrations[strings.TrimPrefix(metadata.TypeName, prefix+"_")] = factory
	}
	for name, factory := range generated {
		registrations[name] = factory
	}
	return sortedFactories(registrations)
}

func sortedFactories[T any](factories map[string]func() T) []func() T {
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	slices.Sort(names)
	result := make([]func() T, 0, len(names))
	for _, name := range names {
		result = append(result, factories[name])
	}
	return result
}

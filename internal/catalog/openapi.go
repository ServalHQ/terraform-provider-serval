package catalog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

type Options struct {
	SpecPath string
}

func CompileFile(ctx context.Context, filename string, options Options) (*Catalog, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	definition, err := Parse(filename, data)
	if err != nil {
		return nil, err
	}
	specPath := options.SpecPath
	if specPath == "" {
		if definition.Spec == "" {
			return nil, Diagnostics{{Location: definition.location("spec"), Message: "spec is required"}}
		}
		specPath = definition.Spec
		if !filepath.IsAbs(specPath) {
			specPath = filepath.Join(filepath.Dir(filename), specPath)
		}
	}
	data, err = os.ReadFile(specPath)
	if err != nil {
		return nil, fmt.Errorf("read OpenAPI snapshot: %w", err)
	}
	loader := openapi3.NewLoader()
	loader.Context = ctx
	spec, err := loader.LoadFromData(data)
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI snapshot %s: %w", specPath, err)
	}
	compiled, err := Compile(ctx, definition, spec)
	if err != nil {
		return nil, err
	}
	if options.SpecPath != "" {
		compiled.Spec = options.SpecPath
	}
	return compiled, nil
}

type indexedOperation struct {
	method string
	path   string
	item   *openapi3.PathItem
	op     *openapi3.Operation
}

func indexOperations(spec *openapi3.T) map[string][]indexedOperation {
	operations := map[string][]indexedOperation{}
	if spec.Paths == nil {
		return operations
	}
	for _, path := range sortedKeys(spec.Paths.Map()) {
		item := spec.Paths.Value(path)
		if item == nil {
			continue
		}
		for _, method := range sortedKeys(item.Operations()) {
			op := item.GetOperation(method)
			if op.OperationID != "" {
				operations[op.OperationID] = append(operations[op.OperationID], indexedOperation{strings.ToUpper(method), path, item, op})
			}
		}
	}
	return operations
}

func parameters(operation indexedOperation) (map[string]*openapi3.Parameter, error) {
	result := map[string]*openapi3.Parameter{}
	for _, list := range []openapi3.Parameters{operation.item.Parameters, operation.op.Parameters} {
		seen := map[string]bool{}
		for _, ref := range list {
			if ref == nil || ref.Value == nil {
				return nil, fmt.Errorf("unresolved parameter reference")
			}
			param := ref.Value
			key := param.In + ":" + param.Name
			if seen[key] {
				return nil, fmt.Errorf("duplicate parameter %s", key)
			}
			seen[key] = true
			result[key] = param
		}
	}
	return result, nil
}

func jsonSchema(content openapi3.Content) (*openapi3.Schema, error) {
	media := content["application/json"]
	if media == nil || media.Schema == nil || media.Schema.Value == nil {
		return nil, fmt.Errorf("an application/json schema is required")
	}
	return media.Schema.Value, nil
}

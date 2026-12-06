package directgen

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type Resource struct {
	Type    string          // Terraform resource type (e.g., "serval_workflow")
	Name    string          // Terraform resource name (e.g., "alice_smith")
	RawJSON json.RawMessage // Raw API JSON response (the full {"data": {...}} envelope)
}

type GenerateResult struct {
	StateJSON json.RawMessage // Complete terraform.tfstate content
	HCL       string          // Generated HCL resource blocks
}

// stateFile is the top-level structure of a Terraform state file (v4).
type stateFile struct {
	Version          int             `json:"version"`
	TerraformVersion string          `json:"terraform_version"`
	Serial           uint64          `json:"serial"`
	Lineage          string          `json:"lineage"`
	Outputs          map[string]any  `json:"outputs"`
	Resources        []stateResource `json:"resources"`
}

type stateResource struct {
	Module    string          `json:"module,omitempty"`
	Mode      string          `json:"mode"`
	Type      string          `json:"type"`
	Name      string          `json:"name"`
	Provider  string          `json:"provider"`
	Instances []stateInstance `json:"instances"`
}

type stateInstance struct {
	SchemaVersion       uint64          `json:"schema_version"`
	Attributes          json.RawMessage `json:"attributes"`
	SensitiveAttributes json.RawMessage `json:"sensitive_attributes"`
}

type GenerateOptions struct {
	// ProviderAddress is the full provider address for the state file.
	// e.g., "registry.opentofu.org/servalhq/serval"
	ProviderAddress string

	// TerraformVersion is the version string for the state file.
	TerraformVersion string

	// Lineage is the unique identifier for the state lineage.
	// If empty, a placeholder will be used.
	Lineage string
}

func DefaultOptions() GenerateOptions {
	return GenerateOptions{
		ProviderAddress:  "registry.opentofu.org/servalhq/serval",
		TerraformVersion: "1.9.0",
		Lineage:          "direct-gen",
	}
}

func Generate(resources []Resource, opts GenerateOptions) (*GenerateResult, error) {
	if opts.ProviderAddress == "" {
		opts.ProviderAddress = DefaultOptions().ProviderAddress
	}
	if opts.TerraformVersion == "" {
		opts.TerraformVersion = DefaultOptions().TerraformVersion
	}
	if opts.Lineage == "" {
		opts.Lineage = DefaultOptions().Lineage
	}

	providerRef := fmt.Sprintf(`provider[%q]`, opts.ProviderAddress)

	stateResources := []stateResource{}
	var hclBlocks []string

	sorted := make([]Resource, len(resources))
	copy(sorted, resources)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Type != sorted[j].Type {
			return sorted[i].Type < sorted[j].Type
		}
		return sorted[i].Name < sorted[j].Name
	})

	for i, res := range sorted {
		if i > 0 && sorted[i-1].Type == res.Type && sorted[i-1].Name == res.Name {
			return nil, fmt.Errorf("directgen: duplicate address %s.%s", res.Type, res.Name)
		}
		item, err := decodeSnapshot(context.Background(), res)
		if err != nil {
			return nil, fmt.Errorf("directgen: %s.%s: %w", res.Type, res.Name, err)
		}
		sensitive, err := json.Marshal(item.sensitive)
		if err != nil {
			return nil, err
		}
		stateRes := stateResource{
			Mode: "managed", Type: res.Type, Name: res.Name, Provider: providerRef,
			Instances: []stateInstance{{SchemaVersion: item.schemaVersion, Attributes: item.attributes, SensitiveAttributes: sensitive}},
		}

		stateResources = append(stateResources, stateRes)
		hclBlocks = append(hclBlocks, item.hcl)
	}

	state := stateFile{
		Version:          4,
		TerraformVersion: opts.TerraformVersion,
		Serial:           1,
		Lineage:          opts.Lineage,
		Outputs:          map[string]any{},
		Resources:        stateResources,
	}

	stateJSON, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("directgen: marshal state: %w", err)
	}

	return &GenerateResult{
		StateJSON: stateJSON,
		HCL:       strings.Join(hclBlocks, "\n"),
	}, nil
}

func GenerateForSingleResource(resourceType, resourceName string, rawJSON json.RawMessage, opts GenerateOptions) (stateAttrs json.RawMessage, hcl string, err error) {
	item, err := decodeSnapshot(context.Background(), Resource{Type: resourceType, Name: resourceName, RawJSON: rawJSON})
	if err != nil {
		return nil, "", err
	}
	return item.attributes, item.hcl, nil
}

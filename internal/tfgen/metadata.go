package tfgen

import (
	"encoding/json"
	"fmt"
	"go/token"
	"io"
)

type OperationMetadata struct {
	OperationID    string              `json:"operation_id"`
	Method         string              `json:"method"`
	Path           string              `json:"path"`
	GoMethod       string              `json:"go_method"`
	HasBody        bool                `json:"has_body"`
	ParamsType     string              `json:"params_type"`
	PathParameters []PathParameter     `json:"path_parameters"`
	Parameters     []ParameterMetadata `json:"parameters"`
}

type PathParameter struct {
	Name   string `json:"name"`
	GoName string `json:"go_name"`
	GoType string `json:"go_type"`
}

type ParameterMetadata struct {
	In       string `json:"in"`
	Name     string `json:"name"`
	GoName   string `json:"go_name"`
	GoType   string `json:"go_type"`
	Required bool   `json:"required"`
}

type Metadata map[string]OperationMetadata

func ReadMetadata(reader io.Reader) (Metadata, error) {
	var document struct {
		Version    int                 `json:"version"`
		Operations []OperationMetadata `json:"operations"`
	}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("read operation metadata: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("operation metadata must contain exactly one JSON document")
	}
	if document.Version != 1 {
		return nil, fmt.Errorf("unsupported operation metadata version %d", document.Version)
	}
	result := Metadata{}
	for _, operation := range document.Operations {
		if operation.OperationID == "" || !token.IsIdentifier(operation.GoMethod) || operation.ParamsType != "" && !token.IsIdentifier(operation.ParamsType) {
			return nil, fmt.Errorf("invalid operation metadata for %q", operation.OperationID)
		}
		if _, exists := result[operation.OperationID]; exists {
			return nil, fmt.Errorf("duplicate operation metadata for %q", operation.OperationID)
		}
		for _, parameter := range operation.Parameters {
			if !token.IsIdentifier(parameter.GoName) {
				return nil, fmt.Errorf("invalid parameter metadata for %q", operation.OperationID)
			}
		}
		result[operation.OperationID] = operation
	}
	return result, nil
}

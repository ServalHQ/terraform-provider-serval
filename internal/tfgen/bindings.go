package tfgen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func renderBindings(item entry, metadata Metadata) ([]byte, error) {
	var functions strings.Builder
	renderInputDefaults(&functions, item)
	hasBody := false
	hasReadOnly := false
	for _, operation := range item.operations {
		operationMetadata, exists := metadata[operation.OperationID]
		if !exists {
			return nil, fmt.Errorf("%s: no generated client metadata for %s", operation.Role, operation.OperationID)
		}
		if operationMetadata.Method != operation.Method || operationMetadata.Path != operation.Path {
			return nil, fmt.Errorf("%s: generated client metadata does not match %s %s", operation.Role, operation.Method, operation.Path)
		}
		hasBody = hasBody || operationMetadata.HasBody
		hasReadOnly = hasReadOnly || operation.ReadOnly
		if err := renderOperation(&functions, item, operation, operationMetadata); err != nil {
			return nil, fmt.Errorf("%s: %w", operation.Role, err)
		}
		if operation.Response != nil && operation.Role != "resolve" {
			if err := renderResponse(&functions, item, operation); err != nil {
				return nil, fmt.Errorf("%s response: %w", operation.Role, err)
			}
		}
	}
	var output strings.Builder
	fmt.Fprintf(&output, "package %s\n\nimport (\n", item.name)
	if hasBody {
		fmt.Fprintln(&output, `"bytes"`)
	}
	if hasReadOnly {
		fmt.Fprintln(&output, `"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"`)
	}
	fmt.Fprintln(&output, `"context"; "encoding/json"; "fmt"; "net/http"`)
	fmt.Fprintln(&output, `"github.com/ServalHQ/terraform-provider-serval/internal/apijson"`)
	fmt.Fprintln(&output, `"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"`)
	fmt.Fprintln(&output, ")")
	output.WriteString(functions.String())
	return []byte(output.String()), nil
}

func renderOperation(output *strings.Builder, item entry, operation catalog.CompiledOperation, metadata OperationMetadata) error {
	fmt.Fprintf(output, "\nfunc %s(ctx context.Context, client papi.ClientInterface, model Model, presence map[string]bool) (*http.Response, error) {\n", GoName(operation.Role))
	paginated := item.pagination != nil && (operation.Role == "resolve" || len(item.selection.Selectors) == 0 && operation.Role == "read")
	if paginated {
		fmt.Fprintf(output, "return %sPage(ctx, client, model, presence, \"\")\n}\n", GoName(operation.Role))
		fmt.Fprintf(output, "func %sPage(ctx context.Context, client papi.ClientInterface, model Model, presence map[string]bool, pageToken string) (*http.Response, error) {\n", GoName(operation.Role))
	}
	fmt.Fprintln(output, "if err := ctx.Err(); err != nil { return nil, err }")
	if operation.ReadOnly {
		fmt.Fprintln(output, "ctx = apiclient.WithReadOnly(ctx)")
	}
	if len(operation.Inputs) > 0 {
		fmt.Fprintln(output, "var err error")
	}
	if metadata.HasBody {
		if operation.RequestBodyRequired {
			fmt.Fprintln(output, `body := json.RawMessage("{}")`)
		} else {
			fmt.Fprintln(output, "var body json.RawMessage")
		}
	}
	paths := map[string]int{}
	for index, parameter := range metadata.PathParameters {
		typeName, err := clientType(parameter.GoType)
		if err != nil {
			return fmt.Errorf("path parameter %s: %w", parameter.Name, err)
		}
		paths[parameter.Name] = index
		fmt.Fprintf(output, "var path%d %s\n", index, typeName)
	}
	if metadata.ParamsType != "" {
		fmt.Fprintf(output, "var parameters papi.%s\n", metadata.ParamsType)
	}
	parameters := map[string]ParameterMetadata{}
	for _, parameter := range metadata.Parameters {
		parameters[parameter.In+":"+parameter.Name] = parameter
	}
	bound := map[string]bool{}
	for index, input := range operation.Inputs {
		if input.In != "body" && (bytes.Equal(bytes.TrimSpace(input.Constant), []byte("null")) || input.Presence != nil && (input.Presence.Null == "send" || (input.Presence.Null == "clear" || input.Presence.Omitted == "clear") && bytes.Equal(bytes.TrimSpace(input.Presence.ClearValue), []byte("null")))) {
			return fmt.Errorf("%s parameter %s cannot represent explicit null with the generated client", input.In, input.Name)
		}
		label := input.Attribute
		if label == "" {
			label = input.In + ":" + input.Name + strings.Join(input.Path, ".")
		}
		if paginated && isPaginationToken(item.pagination, input) {
			fmt.Fprintf(output, "raw%d, _ := json.Marshal(pageToken)\nincluded%d := pageToken != \"\"\n", index, index)
		} else if len(input.Constant) > 0 {
			fmt.Fprintf(output, "raw%d := json.RawMessage(%q)\nincluded%d := true\n", index, string(input.Constant), index)
		} else {
			field := GoName(input.Attribute)
			fmt.Fprintf(output, "present%d := !model.%s.IsNull()\nif override, exists := presence[%q]; exists { present%d = override }\n", index, field, input.Attribute, index)
			projection, err := renderProjection(input.Type, attributeFields(item, input.Attribute))
			if err != nil {
				return fmt.Errorf("%s: %w", label, err)
			}
			policy := "apijson.Presence{}"
			if input.Presence != nil {
				policy = fmt.Sprintf("apijson.Presence{Omitted:%q, Null:%q, Empty:%q, ClearValue:json.RawMessage(%q)}", input.Presence.Omitted, input.Presence.Null, input.Presence.Empty, string(input.Presence.ClearValue))
			}
			fmt.Fprintf(output, "raw%d, included%d, err := apijson.EncodeInput(ctx, model.%s, present%d, %s, %s)\n", index, index, field, index, policy, projection)
			fmt.Fprintf(output, "if err != nil { return nil, fmt.Errorf(%q, err) }\n", label+": %w")
		}
		fmt.Fprintf(output, "if included%d {\n", index)
		if input.Singleton {
			fmt.Fprintf(output, "raw%d, err = json.Marshal([]json.RawMessage{raw%d})\nif err != nil { return nil, fmt.Errorf(%q, err) }\n", index, index, label+": %w")
		}
		switch input.In {
		case "body":
			if !metadata.HasBody {
				return fmt.Errorf("body binding has no generated body operation")
			}
			fmt.Fprintf(output, "body, err = apijson.SetPath(body, %s, raw%d)\n", stringSlice(input.Path), index)
		case "path":
			parameterIndex, exists := paths[input.Name]
			if !exists {
				return fmt.Errorf("path parameter %s missing from generated client", input.Name)
			}
			bound["path:"+input.Name] = true
			fmt.Fprintf(output, "err = json.Unmarshal(raw%d, &path%d)\n", index, parameterIndex)
		case "query", "header", "cookie":
			parameter, exists := parameters[input.In+":"+input.Name]
			if !exists || metadata.ParamsType == "" {
				return fmt.Errorf("%s parameter %s missing from generated client", input.In, input.Name)
			}
			bound[input.In+":"+input.Name] = true
			fmt.Fprintf(output, "err = json.Unmarshal(raw%d, &parameters.%s)\n", index, parameter.GoName)
		default:
			return fmt.Errorf("unsupported parameter location %q", input.In)
		}
		fmt.Fprintf(output, "if err != nil { return nil, fmt.Errorf(\"%%s\", %q) }\n}\n", label+": cannot encode API input")
	}
	for _, parameter := range metadata.PathParameters {
		if !bound["path:"+parameter.Name] {
			return fmt.Errorf("unbound generated path parameter %s", parameter.Name)
		}
	}
	for _, parameter := range metadata.Parameters {
		if parameter.Required && !bound[parameter.In+":"+parameter.Name] {
			return fmt.Errorf("unbound required generated parameter %s", parameter.Name)
		}
	}
	fmt.Fprintf(output, "return client.%s(ctx", metadata.GoMethod)
	for index := range metadata.PathParameters {
		fmt.Fprintf(output, ", path%d", index)
	}
	if metadata.ParamsType != "" {
		fmt.Fprint(output, ", &parameters")
	}
	if metadata.HasBody {
		fmt.Fprint(output, `, "application/json", bytes.NewReader(body)`)
	}
	fmt.Fprintln(output, ")\n}")
	return nil
}

func renderResponse(output *strings.Builder, item entry, operation catalog.CompiledOperation) error {
	fmt.Fprintf(output, "\nfunc Decode%s(data json.RawMessage, inputs Model) (Model, error) {\nresult := inputs\n", GoName(operation.Role))
	if hasPreservedInputs(item) {
		fmt.Fprintln(output, "var err error\nresult, err = inputDefaults(result)\nif err != nil { return Model{}, err }")
	}
	view := "_"
	if slices.ContainsFunc(operation.Response.Fields, func(field catalog.CompiledField) bool { return !field.FromRoot }) {
		view = "view"
	}
	responsePath := operation.Response.Path
	if operation.Response.Items {
		responsePath = nil
	}
	pathExpression := stringSlice(responsePath)
	emptyExpression := strconv.FormatBool(operation.Response.NullView == "empty")
	if condition := operation.Response.PathWhen; condition != nil {
		fmt.Fprintf(output, "responsePath := %s\nallowEmpty := %s\n", pathExpression, emptyExpression)
		fmt.Fprintf(output, "if result.%s.ValueBool() == %t { responsePath = %s; allowEmpty = %t }\n", GoName(condition.Attribute), condition.Value, stringSlice(condition.Path), condition.NullView == "empty")
		pathExpression, emptyExpression = "responsePath", "allowEmpty"
	}
	assign := ":="
	if view == "_" && hasPreservedInputs(item) {
		assign = "="
	}
	fmt.Fprintf(output, "%s, err %s apijson.ObjectView(data, %s, %s)\n", view, assign, pathExpression, emptyExpression)
	fmt.Fprintln(output, `if err != nil { return Model{}, err }`)
	for index, field := range operation.Response.Fields {
		projection, err := renderResponseProjection(field.Type, attributeFields(item, field.Attribute))
		if err != nil {
			return fmt.Errorf("%s: %w", field.Attribute, err)
		}
		source := "view"
		if field.FromRoot {
			source = "data"
		}
		fmt.Fprintf(output, "raw%d, exists%d, err := apijson.GetPath(%s, %s)\n", index, index, source, stringSlice(field.Path))
		fmt.Fprintf(output, "if err != nil { return Model{}, fmt.Errorf(%q, err) }\n", field.Attribute+": %w")
		preserveScope := field.Attribute != item.identity && slices.Contains(item.imports, field.Attribute)
		if preserveScope {
			fmt.Fprintf(output, "if exists%d {\n", index)
		} else {
			fmt.Fprintf(output, "if !exists%d { raw%d = json.RawMessage(\"null\") }\n", index, index)
		}
		if projection == "nil" {
			fmt.Fprintf(output, "if err := apijson.DecodeValue(raw%d, &result.%s); err != nil { return Model{}, fmt.Errorf(%q, err) }\n", index, GoName(field.Attribute), field.Attribute+": %w")
		} else {
			fmt.Fprintf(output, "if err := apijson.DecodeResponseValue(raw%d, &result.%s, %s); err != nil { return Model{}, fmt.Errorf(%q, err) }\n", index, GoName(field.Attribute), projection, field.Attribute+": %w")
		}
		if preserveScope {
			fmt.Fprintln(output, "}")
		}
	}
	fmt.Fprintln(output, "return result, nil\n}")
	return nil
}

func hasPreservedInputs(item entry) bool {
	return slices.ContainsFunc(item.attributes, func(attribute catalog.CompiledAttribute) bool { return attribute.PreserveInput })
}

func renderInputDefaults(output *strings.Builder, item entry) {
	if !hasPreservedInputs(item) {
		return
	}
	fmt.Fprintln(output, "func inputDefaults(model Model) (Model, error) {")
	for _, attribute := range item.attributes {
		if !attribute.PreserveInput {
			continue
		}
		field := GoName(attribute.Name)
		fmt.Fprintf(output, "if model.%s.IsUnknown() { return Model{}, fmt.Errorf(%q) }\n", field, attribute.Name+": value must be known")
		if len(attribute.Default) > 0 {
			fmt.Fprintf(output, "if model.%s.IsNull() { if err := apijson.DecodeValue(json.RawMessage(%q), &model.%s); err != nil { return Model{}, err } }\n", field, string(attribute.Default), field)
		} else {
			fmt.Fprintf(output, "if model.%s.IsNull() { return Model{}, fmt.Errorf(%q) }\n", field, attribute.Name+": value is required")
		}
	}
	fmt.Fprintln(output, "return model, nil\n}")
}

func attributeFields(item entry, name string) map[string]catalog.CompiledFieldOverride {
	for _, attribute := range item.attributes {
		if attribute.Name == name {
			return attribute.Fields
		}
	}
	return nil
}

func renderProjection(value *catalog.TerraformType, fields ...map[string]catalog.CompiledFieldOverride) (string, error) {
	var overrides map[string]catalog.CompiledFieldOverride
	if len(fields) > 0 {
		overrides = fields[0]
	}
	return renderProjectionActive(value, overrides, map[*openapi3.Schema]bool{})
}

func renderProjectionActive(value *catalog.TerraformType, overrides map[string]catalog.CompiledFieldOverride, active map[*openapi3.Schema]bool) (string, error) {
	if value == nil {
		return "nil", fmt.Errorf("missing input type")
	}
	if value.Schema != nil {
		if active[value.Schema] && len(overrides) == 0 {
			return "", fmt.Errorf("recursive input requires an explicit supported projection")
		}
		schema, previous := value.Schema, active[value.Schema]
		active[value.Schema] = true
		defer func() { active[schema] = previous }()
	}
	var err error
	value, err = staticProjectionWithFields(value, overrides)
	if err != nil {
		return "", err
	}
	metadata, err := effectiveTypeSchema(value)
	if err != nil {
		return "", err
	}
	var fields []string
	if metadata != nil && metadata.PermitsNull() {
		fields = append(fields, "Nullable:true")
	}
	switch value.Kind {
	case "string", "boolean", "integer", "number":
	case "array":
		child, err := renderProjectionActive(value.Items, overrides, active)
		if err != nil {
			return "", err
		}
		fields = append(fields, "Element:"+child)
	case "object":
		if len(value.Properties) > 0 && value.AdditionalProperties != nil {
			return "", fmt.Errorf("mixed object properties and additional properties are unsupported")
		}
		if value.AdditionalProperties != nil {
			child, err := renderProjectionActive(value.AdditionalProperties, overrides, active)
			if err != nil {
				return "", err
			}
			fields = append(fields, "AdditionalProperties:"+child)
		} else {
			var properties []string
			for _, property := range value.Properties {
				if overrides[property.Name].Exclude {
					if property.Required {
						return "", fmt.Errorf("%s: required API fields cannot be excluded", property.Name)
					}
					continue
				}
				propertySchema, err := effectiveTypeSchema(property.Type)
				if err != nil {
					return "", fmt.Errorf("%s: %w", property.Name, err)
				}
				if propertySchema != nil && propertySchema.ReadOnly {
					continue
				}
				child, err := renderProjectionActive(property.Type, overrides[property.Name].Fields, active)
				if err != nil {
					return "", fmt.Errorf("%s: %w", property.Name, err)
				}
				nullable := propertySchema != nil && propertySchema.PermitsNull()
				properties = append(properties, fmt.Sprintf("%q:{Name:%q, Required:%t, Nullable:%t, Projection:%s}", overrides[property.Name].TerraformName(property.Name), property.Name, property.Required, nullable, child))
			}
			fields = append(fields, "Fields:map[string]apijson.ProjectionField{"+strings.Join(properties, ",")+"}")
		}
	default:
		return "", fmt.Errorf("%s input requires unsupported variant or recursive conversion", value.Kind)
	}
	return "&apijson.Projection{" + strings.Join(fields, ",") + "}", nil
}

func stringSlice(values []string) string {
	var quoted []string
	for _, value := range values {
		quoted = append(quoted, strconv.Quote(value))
	}
	return "[]string{" + strings.Join(quoted, ",") + "}"
}

func clientType(name string) (string, error) {
	expression, err := parser.ParseExpr(name)
	if err != nil {
		return "", fmt.Errorf("invalid generated parameter type")
	}
	var qualify func(ast.Expr) (ast.Expr, error)
	qualify = func(value ast.Expr) (ast.Expr, error) {
		switch value := value.(type) {
		case *ast.Ident:
			if slices.Contains([]string{"string", "bool", "int", "int32", "int64", "float32", "float64", "uint", "uint32", "uint64", "byte"}, value.Name) {
				return value, nil
			}
			return &ast.SelectorExpr{X: ast.NewIdent("papi"), Sel: value}, nil
		case *ast.StarExpr:
			child, err := qualify(value.X)
			return &ast.StarExpr{X: child}, err
		case *ast.ArrayType:
			if value.Len != nil {
				return nil, fmt.Errorf("fixed-length generated path parameter is unsupported")
			}
			child, err := qualify(value.Elt)
			return &ast.ArrayType{Elt: child}, err
		default:
			return nil, fmt.Errorf("generated path parameter type %q is unsupported", name)
		}
	}
	expression, err = qualify(expression)
	if err != nil {
		return "", err
	}
	var output strings.Builder
	if err := format.Node(&output, token.NewFileSet(), expression); err != nil {
		return "", err
	}
	return output.String(), nil
}

func isPaginationToken(p *catalog.Pagination, input catalog.CompiledInput) bool {
	if p == nil {
		return false
	}
	if p.RequestIn == "body" {
		return input.In == "body" && slices.Equal(input.Path, []string{p.RequestToken})
	}
	return input.In == "query" && input.Name == p.RequestToken
}

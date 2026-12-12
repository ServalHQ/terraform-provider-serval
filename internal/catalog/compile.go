package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

type compiler struct {
	definition *Definition
	spec       *openapi3.T
	operations map[string][]indexedOperation
	errors     Diagnostics
}

func Compile(ctx context.Context, definition *Definition, spec *openapi3.T) (*Catalog, error) {
	if definition == nil || spec == nil {
		return nil, fmt.Errorf("catalog definition and OpenAPI document are required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := spec.Validate(ctx, openapi3.DisableExamplesValidation()); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI document: %w", err)
	}
	c := &compiler{definition: definition, spec: spec, operations: indexOperations(spec)}
	if definition.Version != 1 {
		c.error("version", "unsupported catalog version %d; expected 1", definition.Version)
	}
	if len(definition.Resources)+len(definition.DataSources) == 0 {
		c.error("", "catalog must declare a resource or data source")
	}
	result := &Catalog{Version: definition.Version, Spec: definition.Spec, Resources: []CompiledResource{}, DataSources: []CompiledDataSource{}}
	for _, name := range sortedKeys(definition.Resources) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resource := definition.Resources[name]
		path := "resources." + name
		resource = c.inferResource(path, resource)
		if !identifier.MatchString(name) {
			c.error(path, "invalid resource name")
		}
		c.validateAttributes(path, resource.Attributes, false)
		identity, exists := resource.Attributes[resource.Identity.Attribute]
		if !exists || identity.Mode != "computed" {
			c.error(path+".identity.attribute", "identity must name a computed attribute")
		}
		compiled := CompiledResource{Name: name, SchemaVersion: resource.SchemaVersion, StateUpgrades: c.stateUpgrades(path, resource), Identity: resource.Identity, Constraints: resource.Constraints, Operations: []CompiledOperation{}}
		roles := []struct {
			name      string
			operation *Operation
		}{{"create", resource.Operations.Create}, {"read", resource.Operations.Read}, {"update", resource.Operations.Update}, {"delete", resource.Operations.Delete}}
		for _, role := range roles {
			if role.operation == nil {
				if role.name != "update" {
					c.error(path+".operations."+role.name, "operation is required")
				}
				continue
			}
			op := c.operation(path+".operations."+role.name, role.name, *role.operation, resource.Attributes)
			if op.Response != nil && op.Response.Items {
				c.error(path+".operations."+role.name+".response.items", "item responses require a selector resolver")
			}
			compiled.Operations = append(compiled.Operations, op)
		}
		compiled.Attributes = c.attributes(path, resource.Attributes, compiled.Operations, false, resource.Identity.Import)
		c.validateResponseSelectors(path, compiled.Attributes, compiled.Operations)
		c.validateOptionalImport(path, compiled)
		compiled.Example = c.compileExample(path, resource.Example, compiled.Attributes)
		c.validateStateUpgradePaths(path, compiled)
		c.validateLifecycle(path, resource, compiled)
		c.validateConstraints(path, resource)
		result.Resources = append(result.Resources, compiled)
	}
	for _, name := range sortedKeys(definition.DataSources) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := definition.DataSources[name]
		path := "data_sources." + name
		source = c.inferDataSource(path, source)
		if !identifier.MatchString(name) {
			c.error(path, "invalid data-source name")
		}
		c.validateAttributes(path, source.Attributes, true)
		if source.Lookup.Mode != "id" && source.Lookup.Mode != "list" {
			c.error(path+".lookup.mode", "lookup mode must be id or list")
		}
		lookup, exists := source.Attributes[source.Lookup.Attribute]
		if source.Lookup.Mode == "id" && source.Resolve == nil && (!exists || lookup.Mode != "required") {
			c.error(path+".lookup.attribute", "known-ID lookup must name a required attribute")
		}
		for attribute, config := range source.Attributes {
			if config.Mode != "computed" && config.Mode != "required" && !(source.Lookup.Mode == "list" && config.Mode == "optional") && !(source.Resolve != nil && config.Mode == "optional_computed") {
				c.error(path+".fields."+attribute, "known-ID data sources support only required inputs and computed outputs")
			}
		}
		var conditionalInputs []string
		if source.Resolve != nil {
			conditionalInputs = []string{source.Lookup.Attribute}
		}
		operation := c.operation(path+".read", "read", source.Read, source.Attributes, conditionalInputs...)
		found := false
		for _, input := range operation.Inputs {
			if input.Attribute == source.Lookup.Attribute && input.Required {
				found = true
			}
			if source.Lookup.Mode == "id" && source.Resolve == nil && input.Attribute != "" && source.Attributes[input.Attribute].Mode != "required" {
				c.error(path+".read.inputs", "known-ID reads may only use required inputs or constants")
			}
		}
		if source.Lookup.Mode == "id" && !found {
			c.error(path+".lookup.attribute", "lookup attribute must supply a required read parameter")
		}
		compiled := CompiledDataSource{Name: name, Lookup: source.Lookup, Read: operation, Pagination: source.Pagination, Constraints: source.Constraints}
		operations := []CompiledOperation{operation}
		if source.Resolve != nil {
			resolve := c.operation(path+".resolve", "resolve", *source.Resolve, source.Attributes, source.Lookup.Required...)
			compiled.Resolve = &resolve
			operations = append(operations, resolve)
		}
		compiled.Attributes = c.attributes(path, source.Attributes, operations, true, nil)
		c.validateResponseSelectors(path, compiled.Attributes, operations)
		compiled.Example = c.compileExample(path, source.Example, compiled.Attributes)
		c.validateConstraints(path, Resource{Attributes: source.Attributes, Constraints: source.Constraints})
		c.validatePagination(path, source, compiled)
		c.validateLookup(path, source, compiled)
		for _, attribute := range compiled.Attributes {
			if attribute.Name == source.Lookup.Attribute && attribute.Type != nil && attribute.Type.Kind != "string" {
				c.error(path+".lookup.attribute", "v1 known-ID lookups require a string attribute")
			}
		}
		result.DataSources = append(result.DataSources, compiled)
	}
	if len(c.errors) > 0 {
		sort.SliceStable(c.errors, func(i, j int) bool {
			if c.errors[i].Path == c.errors[j].Path {
				return c.errors[i].Message < c.errors[j].Message
			}
			return c.errors[i].Path < c.errors[j].Path
		})
		return nil, c.errors
	}
	return result, nil
}

func (c *compiler) error(path, format string, args ...any) {
	c.errors = append(c.errors, Diagnostic{Location: c.definition.location(path), Message: fmt.Sprintf(format, args...)})
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (c *compiler) validateAttributes(path string, attributes map[string]Attribute, dataSource bool) {
	if len(attributes) == 0 {
		c.error(path+".fields", "at least one attribute is required")
	}
	for _, name := range sortedKeys(attributes) {
		attribute := attributes[name]
		location := path + ".fields." + name
		if !identifier.MatchString(name) {
			c.error(location, "invalid attribute name")
		}
		if !slices.Contains([]string{"required", "optional", "computed", "optional_computed"}, attribute.Mode) {
			c.error(location+".mode", "mode must be required, optional, computed, or optional_computed")
		}
		if attribute.RequiresReplace && (attribute.Mode == "computed" || dataSource) {
			c.error(location+".requires_replace", "replacement applies only to configurable resource attributes")
		}
		if attribute.UseStateForUnknown && (dataSource || attribute.Mode != "computed" && attribute.Mode != "optional_computed" || attribute.Default.Kind != 0) {
			c.error(location+".use_state_for_unknown", "use_state_for_unknown requires a computed or optional_computed resource field without a default")
		}
		if attribute.PreserveInput {
			var defaultValue any
			err := attribute.Default.Decode(&defaultValue)
			if dataSource || attribute.Mode != "optional_computed" || attribute.Default.Kind == 0 || err != nil || defaultValue == nil {
				c.error(location+".preserve_input", "preserve_input requires an optional_computed resource field with a non-null default")
			}
		}
		if attribute.Collection != "" && attribute.Collection != "list" && attribute.Collection != "set" {
			c.error(location+".collection", "collection must be list or set")
		}
		if attribute.Default.Kind != 0 && attribute.Mode != "optional_computed" {
			c.error(location+".default", "defaults require optional_computed mode")
		}
	}
}

func (c *compiler) operation(path, role string, definition Operation, attributes map[string]Attribute, conditionalInputs ...string) CompiledOperation {
	result := CompiledOperation{ReadOnly: definition.ReadOnly, Role: role, OperationID: definition.OperationID, Inputs: []CompiledInput{}}
	matches := c.operations[definition.OperationID]
	if len(matches) != 1 {
		c.error(path+".operation_id", "operation ID %q resolves to %d operations; expected exactly one", definition.OperationID, len(matches))
		return result
	}
	operation := matches[0]
	result.Method, result.Path = operation.method, operation.path
	allowed := map[string][]string{"create": {"POST"}, "read": {"GET"}, "resolve": {"GET"}, "update": {"PUT", "PATCH", "POST"}, "delete": {"DELETE"}}
	if definition.ReadOnly && (role != "read" && role != "resolve" || operation.method != "POST") {
		c.error(path+".read_only", "read_only is only valid on POST read operations")
	}
	if !slices.Contains(allowed[role], operation.method) && !((role == "read" || role == "resolve") && operation.method == "POST" && definition.ReadOnly) {
		c.error(path+".operation_id", "%s operation cannot use HTTP %s", role, operation.method)
	}
	params, err := parameters(operation)
	if err != nil {
		c.error(path+".operation_id", "%s", err)
		return result
	}
	var body *openapi3.Schema
	if operation.op.RequestBody != nil {
		if operation.op.RequestBody.Value == nil {
			c.error(path+".operation_id", "unresolved request body")
		} else {
			result.RequestBodyRequired = operation.op.RequestBody.Value.Required
			body, err = jsonSchema(operation.op.RequestBody.Value.Content)
			result.RequestSchema = body
			if err != nil {
				c.error(path+".operation_id", "request body: %s", err)
			}
		}
	}
	used := map[string]bool{}
	for index, input := range definition.Inputs {
		location := fmt.Sprintf("%s.inputs[%d]", path, index)
		compiled := CompiledInput{Singleton: input.Singleton, In: input.In, Name: input.Name, Path: input.Path, Attribute: input.Attribute}
		var target *openapi3.Schema
		switch input.In {
		case "body":
			if input.Name != "" || input.Path == nil {
				c.error(location, "body inputs require path and must not have name")
				continue
			}
			if body == nil {
				c.error(location, "operation has no supported JSON body")
				continue
			}
			target, compiled.Ancestors, err = fieldSchema(body, input.Path)
			if err != nil {
				c.error(location+".path", "%s", err)
				continue
			}
			compiled.Required = len(compiled.Ancestors) == 0
			if len(compiled.Ancestors) > 0 {
				compiled.Required = true
				for _, step := range compiled.Ancestors {
					compiled.Required = compiled.Required && step.Required
				}
			}
			for priorIndex, previous := range definition.Inputs[:index] {
				if previous.In == "body" && (pathPrefix(previous.Path, input.Path) || pathPrefix(input.Path, previous.Path)) {
					c.error(location+".path", "body path overlaps inputs[%d]", priorIndex)
				}
			}
		case "path", "query":
			if input.Name == "" || input.Path != nil {
				c.error(location, "parameter inputs require name and must not have path")
				continue
			}
			key := input.In + ":" + input.Name
			parameter := params[key]
			if parameter == nil || parameter.Schema == nil || parameter.Schema.Value == nil {
				c.error(location+".name", "parameter %s does not exist or has no supported schema", key)
				continue
			}
			if used[key] {
				c.error(location, "parameter %s is mapped more than once", key)
			}
			used[key] = true
			target = parameter.Schema.Value
			compiled.Required = parameter.Required
			serialization, serializationErr := parameter.SerializationMethod()
			if serializationErr != nil {
				c.error(location, "parameter serialization: %s", serializationErr)
				continue
			}
			compiled.Style, compiled.Explode = serialization.Style, serialization.Explode
		default:
			c.error(location+".in", "only body, path, and query input locations are supported")
			continue
		}
		compiled.Type, err = projectTerraformType(target, map[*openapi3.Schema]bool{})
		if err != nil {
			c.error(location, "%s", err)
			continue
		}
		view, _ := effectiveSchema(target, map[*openapi3.Schema]bool{})
		if input.In == "body" && view != nil && view.ReadOnly {
			c.error(location, "cannot write a read-only API field")
		}
		if input.Singleton {
			if input.In != "body" || input.Attribute == "" || compiled.Type.Kind != "array" || compiled.Type.Items == nil || compiled.Type.Items.Kind != "string" {
				c.error(location+".singleton", "singleton requires a body-bound string attribute and an array of strings")
				continue
			}
			if view != nil && (view.MinItems > 1 || view.MaxItems != nil && *view.MaxItems < 1) {
				c.error(location+".singleton", "singleton requires an array schema that permits exactly one item")
			}
			compiled.Type = compiled.Type.Items
			target = compiled.Type.Schema
		}
		if (input.Attribute != "") == (input.Constant.Kind != 0) {
			c.error(location, "exactly one of attribute or constant is required")
			continue
		}
		if input.Constant.Kind != 0 {
			if input.Presence != nil {
				c.error(location+".presence", "constant inputs must not declare presence behavior")
			}
			compiled.Constant = c.constant(location+".constant", input.Constant, target)
		} else {
			attribute, exists := attributes[input.Attribute]
			if !exists {
				c.error(location+".attribute", "unknown attribute %q", input.Attribute)
			}
			if role == "create" && attribute.Mode == "computed" {
				c.error(location+".attribute", "create cannot consume a computed attribute")
			}
			if compiled.Required && (attribute.Mode == "optional" || attribute.Mode == "optional_computed") && attribute.Default.Kind == 0 && !slices.Contains(conditionalInputs, input.Attribute) {
				c.error(location+".attribute", "required API input needs a required attribute or a validated default")
			}
			if input.In == "body" && attribute.Mode == "computed" {
				c.error(location+".attribute", "request bodies cannot consume computed-only attributes")
			}
			compiled.Presence = c.presence(location, input.Presence, compiled.Type, target, compiled.Required)
			if input.Presence != nil && input.Presence.Omitted == "clear" && attribute.Mode != "optional" {
				c.error(location+".presence.omitted", "omitted: clear requires an ordinary optional attribute")
			}
			if attribute.Default.Kind != 0 {
				c.constant(location+".attribute.default", attribute.Default, target)
				if input.Presence != nil {
					var value any
					if attribute.Default.Decode(&value) == nil {
						if value == nil && input.Presence.Null == "reject" {
							c.error(location+".attribute.default", "default null conflicts with null: reject")
						}
						if emptyValue(value) && input.Presence.Empty == "reject" {
							c.error(location+".attribute.default", "empty default conflicts with empty: reject")
						}
					}
				}
			}
		}
		result.Inputs = append(result.Inputs, compiled)
	}
	for _, key := range sortedKeys(params) {
		if params[key].Required && !used[key] {
			c.error(path+".inputs", "required parameter %s is not mapped", key)
		}
	}
	if body != nil {
		if result.RequestBodyRequired {
			mapped := false
			for _, input := range definition.Inputs {
				if input.In == "body" {
					mapped = true
				}
			}
			if !mapped {
				c.error(path+".inputs", "required request body needs an explicit mapping, including an empty-object constant if applicable")
			}
		}
		c.requiredBody(path, body, definition.Inputs, attributes)
	}
	if definition.Response == nil {
		if role != "delete" {
			c.error(path+".response", "a response mapping is required")
		}
		return result
	}
	response := definition.Response
	if len(response.Status) != 3 || response.Status[0] != '2' || response.Status[1] < '0' || response.Status[1] > '9' || response.Status[2] < '0' || response.Status[2] > '9' {
		c.error(path+".response.status", "response status must be an explicit 2xx status")
		return result
	}
	if operation.op.Responses == nil || operation.op.Responses.Value(response.Status) == nil || operation.op.Responses.Value(response.Status).Value == nil {
		c.error(path+".response.status", "response status %s does not exist", response.Status)
		return result
	}
	root, err := jsonSchema(operation.op.Responses.Value(response.Status).Value.Content)
	if err != nil {
		c.error(path+".response", "%s", err)
		return result
	}
	envelope, _, err := fieldSchema(root, response.Path)
	if err != nil {
		c.error(path+".response.path", "%s", err)
		return result
	}
	if response.Items {
		envelope, err = responseItemSchema(envelope)
		if err != nil {
			c.error(path+".response.items", "%s", err)
			return result
		}
		if response.NullView != "" || len(response.RootFields) != 0 {
			c.error(path+".response", "item responses cannot use null_view or root_fields")
		}
	}
	resolved, err := effectiveSchema(envelope, map[*openapi3.Schema]bool{})
	if err != nil {
		c.error(path+".response.path", "%s", err)
		return result
	}
	if resolved.WriteOnly {
		c.error(path+".response.path", "cannot read a write-only API envelope")
	}
	_, _, err = objectProperties(envelope)
	if err != nil {
		c.error(path+".response.path", "response envelope must be an object")
		return result
	}
	if response.NullView != "" && response.NullView != "error" && response.NullView != "empty" {
		c.error(path+".response.null_view", "null_view must be error or empty")
	}
	if response.NullView == "empty" && len(response.Path) == 0 {
		c.error(path+".response.null_view", "an empty view requires a containing response object")
	}
	result.Response = &CompiledResponse{Items: response.Items, Status: response.Status, Path: response.Path, NullView: response.NullView, Type: &TerraformType{Kind: "object", Schema: envelope}, Fields: []CompiledField{}}
	for _, mapping := range []struct {
		fields   map[string][]string
		root     *openapi3.Schema
		fromRoot bool
		key      string
	}{{response.Fields, envelope, false, "fields"}, {response.RootFields, root, true, "root_fields"}} {
		for _, attribute := range sortedKeys(mapping.fields) {
			location := path + ".response." + mapping.key + "." + attribute
			if mapping.fromRoot {
				if _, duplicate := response.Fields[attribute]; duplicate {
					c.error(location, "attribute is mapped more than once in the response")
				}
			}
			if _, exists := attributes[attribute]; !exists {
				c.error(location, "unknown attribute %q", attribute)
				continue
			}
			if attributes[attribute].PreserveInput {
				c.error(location, "preserved input fields cannot have response mappings")
				continue
			}
			field, steps, err := fieldSchema(mapping.root, mapping.fields[attribute])
			if err != nil {
				c.error(location, "%s", err)
				continue
			}
			typeInfo, err := projectTerraformType(field, map[*openapi3.Schema]bool{})
			if err != nil {
				c.error(location, "%s", err)
				continue
			}
			view, _ := effectiveSchema(field, map[*openapi3.Schema]bool{})
			if view != nil && view.WriteOnly {
				c.error(location, "cannot read a write-only API field")
			}
			result.Response.Fields = append(result.Response.Fields, CompiledField{Attribute: attribute, FromRoot: mapping.fromRoot, Path: mapping.fields[attribute], Type: typeInfo, Ancestors: steps})
		}
	}
	result.Response.PathWhen = c.responsePathWhen(path+".response.path_when", response.PathWhen, root, result.Response)
	return result
}

func emptyValue(value any) bool {
	switch value := value.(type) {
	case string:
		return value == ""
	case []any:
		return len(value) == 0
	case map[string]any:
		return len(value) == 0
	case map[any]any:
		return len(value) == 0
	}
	return false
}

func (c *compiler) constant(path string, node yaml.Node, schema *openapi3.Schema) json.RawMessage {
	var value any
	if err := node.Decode(&value); err != nil {
		c.error(path, "invalid constant: %s", err)
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		c.error(path, "constant must be a JSON value: %s", err)
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		c.error(path, "invalid JSON constant: %s", err)
		return nil
	}
	if err := c.validateValue(schema, value); err != nil {
		c.error(path, "constant does not match the API schema: %s", err)
		return nil
	}
	return data
}

func (c *compiler) validateValue(schema *openapi3.Schema, value any) error {
	var options []openapi3.SchemaValidationOption
	if c.spec.IsOpenAPI31OrLater() {
		options = append(options, openapi3.EnableJSONSchema2020())
	}
	return c.spec.ValidateSchemaJSON(schema, value, options...)
}

func (c *compiler) presence(path string, definition *Presence, kind *TerraformType, schema *openapi3.Schema, required bool) *CompiledPresence {
	if definition == nil {
		c.error(path+".presence", "attribute inputs require explicit omitted, null, and empty behavior")
		return nil
	}
	result := &CompiledPresence{Omitted: definition.Omitted, Null: definition.Null, Empty: definition.Empty}
	if definition.Omitted != "omit" && definition.Omitted != "error" && definition.Omitted != "clear" {
		c.error(path+".presence.omitted", "omitted must be omit, error, or clear")
	}
	if required && definition.Omitted != "error" {
		c.error(path+".presence.omitted", "required API inputs must error when omitted")
	}
	switch definition.Null {
	case "reject":
	case "send":
		if err := c.validateValue(schema, nil); err != nil {
			c.error(path+".presence.null", "null does not satisfy the API schema: %s", err)
		}
	case "clear":
	default:
		c.error(path+".presence.null", "null must be reject, send, or clear")
	}
	if definition.Null == "clear" || definition.Omitted == "clear" {
		if definition.ClearValue.Kind == 0 {
			c.error(path+".presence.clear_value", "clear requires an explicit clear_value")
		} else {
			result.ClearValue = c.constant(path+".presence.clear_value", definition.ClearValue, schema)
		}
	} else if definition.ClearValue.Kind != 0 {
		c.error(path+".presence.clear_value", "clear_value requires null: clear or omitted: clear")
	}
	if definition.Empty != "send" && definition.Empty != "reject" {
		c.error(path+".presence.empty", "empty must be send or reject")
	}
	return result
}

func (c *compiler) attributes(path string, definitions map[string]Attribute, operations []CompiledOperation, allowInputOnly bool, importFields []string) []CompiledAttribute {
	types := map[string]*TerraformType{}
	for _, operation := range operations {
		if operation.Role == "read" && operation.Response != nil {
			for _, field := range operation.Response.Fields {
				types[field.Attribute] = field.Type
			}
		}
	}
	if allowInputOnly || len(importFields) > 1 {
		for _, operation := range operations {
			if operation.Role == "read" {
				for _, input := range operation.Inputs {
					if input.Attribute != "" && (allowInputOnly || slices.Contains(importFields, input.Attribute)) && definitions[input.Attribute].Mode != "computed" && types[input.Attribute] == nil {
						types[input.Attribute] = input.Type
					}
				}
			}
		}
	}
	for _, operation := range operations {
		if operation.Role != "create" && operation.Role != "update" {
			continue
		}
		for _, input := range operation.Inputs {
			if input.Attribute != "" && definitions[input.Attribute].PreserveInput && types[input.Attribute] == nil {
				types[input.Attribute] = input.Type
			}
		}
	}
	result := make([]CompiledAttribute, 0, len(definitions))
	for _, name := range sortedKeys(definitions) {
		definition := definitions[name]
		location := path + ".fields." + name
		if definition.RequireConfiguration {
			c.error(location+".require_configuration", "require_configuration applies only to nested fields")
		}
		if definition.ResponseDefault {
			c.error(location+".response_default", "response_default applies only to nested fields")
		}
		kind := types[name]
		if kind == nil {
			c.error(location, "attribute has no resolved read response mapping")
		}
		if definition.PreserveInput && kind != nil && !slices.Contains([]string{"boolean", "string", "integer", "number"}, kind.Kind) {
			c.error(location+".preserve_input", "preserved inputs support only primitive field types")
		}
		if definition.Collection != "" && kind != nil && kind.Kind != "array" {
			c.error(location+".collection", "collection applies only to array attributes")
		}
		collection := definition.Collection
		if kind != nil && kind.Kind == "array" && collection == "" {
			collection = "list"
		}
		compiled := CompiledAttribute{Reference: definition.Reference, Artifact: definition.Artifact, Name: name, Description: definition.Description, PreserveInput: definition.PreserveInput, Mode: definition.Mode, RequiresReplace: definition.RequiresReplace, UseStateForUnknown: definition.UseStateForUnknown, Sensitive: definition.Sensitive, Collection: collection, Type: kind}
		if definition.Default.Kind != 0 {
			var value any
			if err := definition.Default.Decode(&value); err == nil {
				compiled.Default, _ = json.Marshal(value)
			}
		}
		for _, operation := range operations {
			for _, input := range operation.Inputs {
				if input.Attribute == name && kind != nil {
					if merged, err := mergeTerraformTypes(compiled.Type, input.Type); err != nil {
						c.error(location, "read type is incompatible with %s input mapping", operation.Role)
					} else {
						compiled.Type = merged
					}
				}
			}
			if operation.Response != nil {
				for _, field := range operation.Response.Fields {
					if field.Attribute == name && kind != nil && !compatibleTypes(kind, field.Type) {
						c.error(location, "read type is incompatible with %s response mapping", operation.Role)
					}
				}
			}
		}
		c.validateExportField(location, definition, compiled.Type)
		compiled.Fields = c.nestedFields(location+".fields", definition.Fields, compiled.Type)
		compiled.AllowedValues, compiled.Minimum = c.fieldRules(location, definition, compiled.Type, compiled.Default)
		c.nestedDefaultRules(location+".default", compiled.Type, compiled.Fields, compiled.Default)
		for _, operation := range operations {
			for _, input := range operation.Inputs {
				if input.Attribute == name {
					c.validateExcludedInputs(location+".fields", compiled.Fields, input.Type)
				}
			}
		}
		result = append(result, compiled)
	}
	artifacts := 0
	for _, attribute := range result {
		if attribute.Artifact != nil {
			artifacts++
		}
	}
	if artifacts > 1 {
		c.error(path, "only one top-level artifact field is supported")
	}
	return result
}

func (c *compiler) nestedFields(path string, definitions map[string]Attribute, value *TerraformType) map[string]CompiledFieldOverride {
	if len(definitions) == 0 || value == nil {
		return nil
	}
	for value != nil && (value.Kind == "array" || value.Kind == "object" && value.AdditionalProperties != nil && len(value.Properties) == 0) {
		if value.Kind == "array" {
			value = value.Items
		} else {
			value = value.AdditionalProperties
		}
	}
	if value != nil && value.Kind == "dynamic" {
		var err error
		value, err = ObjectProjection(value.Schema)
		if err != nil {
			c.error(path, "nested fields require object properties: %v", err)
			return nil
		}
	}
	if value == nil || value.Kind != "object" {
		c.error(path, "nested fields require object properties")
		return nil
	}
	properties := map[string]Property{}
	for _, property := range value.Properties {
		properties[property.Name] = property
	}
	result := map[string]CompiledFieldOverride{}
	for _, name := range sortedKeys(definitions) {
		definition := definitions[name]
		location := path + "." + name
		propertyInfo, exists := properties[name]
		if !exists {
			c.error(location, "nested field override does not match an API property")
			continue
		}
		property := propertyInfo.Type
		if definition.Exclude {
			if definition.Name != "" || definition.Description != "" || definition.PreserveInput || definition.Mode != "" || definition.RequiresReplace || definition.RequireConfiguration || definition.UseStateForUnknown || definition.Sensitive || definition.Collection != "" || definition.Default.Kind != 0 || definition.ResponseDefault || len(definition.Fields) > 0 || definition.AllowedValues != nil || definition.Minimum != nil || definition.Reference != nil || definition.Artifact != nil {
				c.error(location, "excluded nested fields cannot have other settings")
			}
			if propertyInfo.Required || variantProperty(value.Schema, name, map[*openapi3.Schema]bool{}) {
				c.error(location, "required API fields and variant members cannot be excluded")
			}
			result[name] = CompiledFieldOverride{Exclude: true}
			continue
		}
		if definition.RequiresReplace || definition.Sensitive {
			c.error(location, "nested field overrides do not support requires_replace or sensitive")
		}
		if definition.UseStateForUnknown {
			c.error(location+".use_state_for_unknown", "use_state_for_unknown applies only to root fields")
		}
		if definition.PreserveInput {
			c.error(location+".preserve_input", "preserve_input applies only to root fields")
		}
		if definition.Description != "" {
			c.error(location+".description", "description overrides apply only to root fields")
		}
		if definition.Name != "" && !identifier.MatchString(definition.Name) {
			c.error(location+".name", "name must be a Terraform attribute name")
		}
		if definition.Mode != "" && !slices.Contains([]string{"required", "optional", "computed", "optional_computed"}, definition.Mode) {
			c.error(location+".mode", "mode must be required, optional, computed, or optional_computed")
		}
		if definition.RequireConfiguration && (definition.Mode != "optional_computed" || definition.Default.Kind != 0) {
			c.error(location+".require_configuration", "require_configuration requires optional_computed mode without a default")
		}
		if definition.Mode == "optional_computed" && definition.Default.Kind == 0 && !definition.RequireConfiguration {
			c.error(location+".default", "nested optional_computed fields require an explicit default or require_configuration")
		}
		if definition.ResponseDefault && (definition.Mode != "optional_computed" || definition.Default.Kind == 0) {
			c.error(location+".response_default", "response_default requires optional_computed with an explicit non-null default")
		}
		if definition.Collection != "" {
			if definition.Collection != "list" && definition.Collection != "set" {
				c.error(location+".collection", "collection must be list or set")
			}
			if property == nil || property.Kind != "array" {
				c.error(location+".collection", "collection applies only to array attributes")
			}
		}
		compiled := CompiledFieldOverride{Reference: definition.Reference, Artifact: definition.Artifact, Name: definition.Name, Mode: definition.Mode, Collection: definition.Collection, RequireConfiguration: definition.RequireConfiguration, ResponseDefault: definition.ResponseDefault, Fields: c.nestedFields(location+".fields", definition.Fields, property)}
		if definition.Default.Kind != 0 {
			if definition.Mode != "optional_computed" {
				c.error(location+".default", "defaults require optional_computed mode")
			}
			if property != nil {
				compiled.Default = c.constant(location+".default", definition.Default, property.Schema)
				if bytes.Equal(compiled.Default, []byte("null")) {
					c.error(location+".default", "nested optional_computed fields require a non-null default")
				}
			}
		}
		if definition.Artifact != nil {
			c.error(location+".artifact", "only top-level artifact fields are supported")
		}
		c.validateExportField(location, definition, property)
		compiled.AllowedValues, compiled.Minimum = c.fieldRules(location, definition, property, compiled.Default)
		c.nestedDefaultRules(location+".default", property, compiled.Fields, compiled.Default)
		result[name] = compiled
	}
	names := map[string]string{}
	for _, property := range value.Properties {
		override := result[property.Name]
		if override.Exclude {
			continue
		}
		name := override.TerraformName(property.Name)
		if previous, exists := names[name]; exists {
			c.error(path+"."+property.Name+".name", "Terraform name %q collides with %q", name, previous)
		}
		names[name] = property.Name
	}
	return result
}

func (c *compiler) validateLifecycle(path string, definition Resource, compiled CompiledResource) {
	c.validateImportIdentity(path, definition, compiled)
	for _, attribute := range compiled.Attributes {
		if attribute.Name == definition.Identity.Attribute && attribute.Type != nil && attribute.Type.Kind != "string" {
			c.error(path+".identity.attribute", "v1 identities require a string attribute")
		}
		if attribute.Mode == "computed" {
			continue
		}
		create, update := false, false
		for _, operation := range compiled.Operations {
			for _, input := range operation.Inputs {
				if input.Attribute == attribute.Name {
					if operation.Role == "create" {
						create = true
					}
					if operation.Role == "update" {
						update = true
					}
				}
			}
		}
		if !create {
			c.error(path+".fields."+attribute.Name, "configurable resource attribute must have a create input mapping")
		}
		if !attribute.RequiresReplace && !update {
			c.error(path+".fields."+attribute.Name, "attribute without an update mapping must require replacement")
		}
	}
	for _, operation := range compiled.Operations {
		if operation.Role == "create" && operation.Response != nil {
			found := false
			for _, field := range operation.Response.Fields {
				if field.Attribute == definition.Identity.Attribute {
					found = true
				}
			}
			if !found {
				c.error(path+".operations.create.response", "create response must return the identity attribute")
			}
		}
		if operation.Role == "read" || operation.Role == "update" || operation.Role == "delete" {
			found := false
			for _, input := range operation.Inputs {
				if input.Attribute == definition.Identity.Attribute && input.Required {
					found = true
				}
				if operation.Role == "read" && (input.Required || (input.Presence != nil && input.Presence.Omitted == "error")) && input.Attribute != "" && !slices.Contains(definition.Identity.Import, input.Attribute) && definition.Attributes[input.Attribute].Default.Kind == 0 {
					c.error(path+".identity.import", "required read input %q is unavailable during import", input.Attribute)
				}
			}
			if !found {
				c.error(path+".operations."+operation.Role+".inputs", "%s must bind the identity to a required parameter", operation.Role)
			}
		}
	}
}

func (c *compiler) validateImportIdentity(path string, definition Resource, compiled CompiledResource) {
	location := path + ".identity.import"
	if len(definition.Identity.ImportOptional) > 0 && !slices.Equal(definition.Identity.Import, []string{definition.Identity.Attribute}) {
		c.error(path+".identity.import_optional", "optional import segments require a single canonical identity import")
	}
	if !slices.Contains(definition.Identity.Import, definition.Identity.Attribute) {
		c.error(location, "import must include the canonical identity attribute")
	}
	seen := map[string]bool{}
	for _, name := range definition.Identity.Import {
		if seen[name] {
			c.error(location, "duplicate import attribute %q", name)
		}
		seen[name] = true
		found := false
		for _, attribute := range compiled.Attributes {
			if attribute.Name != name {
				continue
			}
			found = true
			if attribute.Type == nil || attribute.Type.Kind != "string" {
				c.error(location, "import attribute %q must be a string", name)
			}
			if name != definition.Identity.Attribute && (attribute.Mode != "required" || !attribute.RequiresReplace) {
				c.error(location, "import scope %q must be required and require replacement", name)
			}
		}
		if !found {
			c.error(location, "unknown import attribute %q", name)
		}
		if name != definition.Identity.Attribute {
			used := false
			for _, operation := range compiled.Operations {
				for _, input := range operation.Inputs {
					if operation.Role == "read" && input.Attribute == name && (input.Required || input.Presence != nil && input.Presence.Omitted == "error") {
						used = true
					}
				}
			}
			if !used {
				c.error(location, "import scope %q must bind a required read input", name)
			}
		}
	}
}

func (c *compiler) validateConstraints(path string, definition Resource) {
	for index, constraint := range definition.Constraints {
		kind, names := "exactly_one_of", constraint.ExactlyOneOf
		if len(constraint.AtLeastOneOf) > 0 {
			kind, names = "at_least_one_of", constraint.AtLeastOneOf
			if len(constraint.ExactlyOneOf) > 0 {
				c.error(fmt.Sprintf("%s.constraints[%d]", path, index), "declare exactly one constraint kind")
			}
		}
		location := fmt.Sprintf("%s.constraints[%d].%s", path, index, kind)
		if len(names) < 2 {
			c.error(location, "%s needs at least two configurable fields", kind)
		}
		seen := map[string]bool{}
		guaranteed := 0
		for _, name := range names {
			attribute, exists := definition.Attributes[name]
			if !exists || attribute.Mode == "computed" {
				c.error(location, "unknown or computed-only field %q", name)
			}
			if seen[name] {
				c.error(location, "duplicate field %q", name)
			}
			seen[name] = true
			var defaultValue any
			if attribute.Default.Kind != 0 {
				_ = attribute.Default.Decode(&defaultValue)
			}
			if attribute.Mode == "required" || defaultValue != nil {
				guaranteed++
			}
		}
		if kind == "exactly_one_of" && guaranteed > 1 {
			c.error(location, "exactly_one_of cannot contain multiple required or defaulted fields")
		}
	}
}

func pathPrefix(prefix, path []string) bool {
	return len(prefix) <= len(path) && slices.Equal(prefix, path[:len(prefix)])
}

func (c *compiler) requiredBody(path string, schema *openapi3.Schema, inputs []Input, attributes map[string]Attribute) {
	body := []Input{}
	for _, input := range inputs {
		if input.In == "body" {
			body = append(body, input)
		}
	}
	if len(body) == 0 {
		_, required, err := objectProperties(schema)
		if err == nil && len(required) > 0 {
			c.error(path+".inputs", "required request body fields are not mapped")
		}
		return
	}
	var visit func(*openapi3.Schema, []string, bool)
	visit = func(current *openapi3.Schema, prefix []string, required bool) {
		for _, input := range body {
			if slices.Equal(input.Path, prefix) {
				if required && input.Constant.Kind == 0 && (input.Presence == nil || input.Presence.Omitted != "error") {
					c.error(path+".inputs", "required body path %s must be guaranteed", strings.Join(prefix, "."))
				}
				return
			}
		}
		materialized := false
		for _, input := range body {
			if pathPrefix(prefix, input.Path) {
				materialized = true
				break
			}
		}
		if !materialized {
			if required {
				c.error(path+".inputs", "required body path %s is not mapped", strings.Join(prefix, "."))
			}
			return
		}
		properties, requiredFields, err := objectProperties(current)
		if err != nil {
			c.error(path+".inputs", "%s", err)
			return
		}
		for _, name := range sortedKeys(properties) {
			ref := properties[name]
			if ref == nil || ref.Value == nil {
				continue
			}
			visit(ref.Value, append(slices.Clone(prefix), name), slices.Contains(requiredFields, name))
		}
	}
	visit(schema, nil, true)
}

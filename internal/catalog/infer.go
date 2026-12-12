package catalog

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

var acronymBoundary = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
var wordBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func attributeName(name string) string {
	name = acronymBoundary.ReplaceAllString(name, `${1}_${2}`)
	return strings.ToLower(wordBoundary.ReplaceAllString(name, `${1}_${2}`))
}

func TerraformName(name string) string {
	return attributeName(name)
}

type inferredField struct {
	apiName    string
	definition Attribute
	create     bool
	update     bool
	required   bool
	readInput  bool
}

type operationShape struct {
	definition   Operation
	parameters   map[string]*openapi3.Parameter
	body         openapi3.Schemas
	bodyRequired []string
	response     openapi3.Schemas
}

func (c *compiler) inferResource(path string, resource Resource) Resource {
	ops := map[string]*Operation{"create": resource.Operations.Create, "read": resource.Operations.Read, "update": resource.Operations.Update, "delete": resource.Operations.Delete}
	resource.Attributes, ops = c.inferFields(path, resource.Attributes, ops, resource.Identity.Attribute, false)
	resource.Operations = Operations{Create: ops["create"], Read: ops["read"], Update: ops["update"], Delete: ops["delete"]}
	return resource
}

func (c *compiler) inferDataSource(path string, source DataSource) DataSource {
	operations := map[string]*Operation{"read": &source.Read}
	paginationOperation := &source.Read
	if source.Resolve != nil {
		resolve := *source.Resolve
		source.Resolve = &resolve
		operations["resolve"] = source.Resolve
		paginationOperation = source.Resolve
	}
	if (source.Lookup.Mode == "list" || source.Resolve != nil) && source.Pagination != nil {
		p := source.Pagination
		paginationOperation.Inputs = slices.Clone(paginationOperation.Inputs)
		source.Attributes = maps.Clone(source.Attributes)
		if source.Attributes == nil {
			source.Attributes = map[string]Attribute{}
		}
		for _, binding := range []struct {
			name  string
			value any
		}{{p.RequestToken, ""}, {p.RequestPageSize, p.PageSize}} {
			if p.Mode == "single_page" {
				break
			}
			var constant yaml.Node
			_ = constant.Encode(binding.value)
			input := Input{In: "query", Name: binding.name, Constant: constant}
			if p.RequestIn == "body" {
				input.In, input.Name, input.Path = "body", "", []string{binding.name}
			}
			paginationOperation.Inputs = append(paginationOperation.Inputs, input)
		}
		if matches := c.operations[paginationOperation.OperationID]; len(matches) == 1 {
			parameters, _ := parameters(matches[0])
			for _, key := range sortedKeys(parameters) {
				parameter := parameters[key]
				if source.Lookup.Mode != "list" || parameter.In != "query" || parameterCovered(paginationOperation.Inputs, parameter) || source.Attributes[parameter.Name].Exclude {
					continue
				}
				field := source.Attributes[parameter.Name]
				if field.Mode == "" {
					field.Mode = "optional"
					if parameter.Required {
						field.Mode = "required"
					}
				}
				source.Attributes[parameter.Name] = field
				paginationOperation.Inputs = append(paginationOperation.Inputs, Input{In: "query", Name: parameter.Name, Attribute: fieldName(parameter.Name, source.Attributes)})
			}
		}
	}
	attributes, ops := c.inferFields(path, source.Attributes, operations, source.Lookup.Attribute, true)
	source.Attributes, source.Read = attributes, *ops["read"]
	source.Resolve = ops["resolve"]
	return source
}

func (c *compiler) operationShape(path string, definition Operation) operationShape {
	shape := operationShape{definition: definition}
	shape.definition.Inputs = slices.Clone(definition.Inputs)
	if definition.Response != nil {
		response := *definition.Response
		response.Fields = maps.Clone(response.Fields)
		response.RootFields = maps.Clone(response.RootFields)
		shape.definition.Response = &response
	}
	matches := c.operations[definition.OperationID]
	if len(matches) != 1 {
		return shape
	}
	op := matches[0]
	shape.parameters, _ = parameters(op)
	if op.op.RequestBody != nil && op.op.RequestBody.Value != nil {
		if body, err := jsonSchema(op.op.RequestBody.Value.Content); err == nil {
			shape.body, shape.bodyRequired, err = objectProperties(body)
			if err != nil {
				c.error(path+".inputs", "cannot infer request fields: %s", err)
			}
		}
	}
	if response := definition.Response; response != nil && op.op.Responses != nil {
		if ref := op.op.Responses.Value(response.Status); ref != nil && ref.Value != nil {
			if root, err := jsonSchema(ref.Value.Content); err == nil {
				if view, _, err := fieldSchema(root, response.Path); err == nil {
					if response.Items {
						view, err = responseItemSchema(view)
					}
					if err == nil {
						shape.response, _, err = objectProperties(view)
					}
					if err != nil {
						c.error(path+".response", "cannot infer response fields: %s", err)
					}
				}
			}
		}
	}
	return shape
}

func (c *compiler) inferFields(path string, overrides map[string]Attribute, operations map[string]*Operation, identity string, dataSource bool) (map[string]Attribute, map[string]*Operation) {
	shapes := map[string]operationShape{}
	for _, role := range sortedKeys(operations) {
		if operations[role] != nil {
			location := path + ".operations." + role
			if dataSource {
				location = path + "." + role
			}
			shapes[role] = c.operationShape(location, *operations[role])
		}
	}
	fields := map[string]*inferredField{}
	seen := map[string]bool{}
	add := func(apiName string) *inferredField {
		seen[apiName] = true
		definition := overrides[apiName]
		if definition.Exclude {
			return nil
		}
		name := definition.Name
		if name == "" {
			name = attributeName(apiName)
		}
		if prior, exists := fields[name]; exists {
			if prior.apiName != apiName {
				c.error(path+".fields."+apiName, "field name %q collides with %q; provide an explicit name override", name, prior.apiName)
			}
			return prior
		}
		fields[name] = &inferredField{apiName: apiName, definition: definition}
		return fields[name]
	}
	read := shapes["read"]
	for _, name := range sortedKeys(read.response) {
		view, _ := effectiveSchema(read.response[name].Value, map[*openapi3.Schema]bool{})
		if view != nil && view.WriteOnly {
			continue
		}
		add(name)
	}
	for _, role := range sortedKeys(shapes) {
		shape := shapes[role]
		for _, name := range sortedKeys(shape.body) {
			view, _ := effectiveSchema(shape.body[name].Value, map[*openapi3.Schema]bool{})
			if inputCoversPath(shape.definition.Inputs, []string{name}) || view != nil && view.ReadOnly {
				seen[name] = true
				c.checkNestedOverrides(path+".operations."+role+".inputs", shape.body[name].Value, []string{name}, shape.definition.Inputs)
				continue
			}
			field := add(name)
			if field != nil {
				field.create = field.create || role == "create"
				field.update = field.update || role == "update"
				field.required = field.required || role == "create" && slices.Contains(shape.bodyRequired, name)
			}
		}
		for _, key := range sortedKeys(shape.parameters) {
			parameter := shape.parameters[key]
			if overrides[parameter.Name].Exclude {
				seen[parameter.Name] = true
			}
			if parameterCovered(shape.definition.Inputs, parameter) || !parameter.Required {
				continue
			}
			field := add(parameter.Name)
			if field != nil {
				field.readInput = field.readInput || role == "read"
				field.create = field.create || role == "create"
				field.update = field.update || role == "update"
				field.required = field.required || role == "create"
			}
		}
		for _, input := range shape.definition.Inputs {
			if input.Attribute == "" {
				continue
			}
			field := fields[input.Attribute]
			if field == nil {
				apiName := input.Attribute
				if input.In == "path" || input.In == "query" {
					apiName = input.Name
				} else if len(input.Path) == 1 {
					apiName = input.Path[0]
				}
				field = add(apiName)
				if field != nil && fieldName(apiName, overrides) != input.Attribute {
					c.error(path+".fields."+apiName, "explicit input attribute %q needs a matching field name override", input.Attribute)
				}
			} else {
				seen[field.apiName] = true
			}
			if field == nil {
				c.error(path+".fields."+input.Attribute, "excluded field has an explicit input mapping")
				continue
			}
			field.create = field.create || role == "create"
			field.update = field.update || role == "update"
			field.readInput = field.readInput || role == "read"
			if role == "create" {
				field.required = field.required || inputRequired(input, shape)
			}
		}
		if shape.definition.Response != nil {
			for _, bindings := range []map[string][]string{shape.definition.Response.Fields, shape.definition.Response.RootFields} {
				for _, name := range sortedKeys(bindings) {
					if fields[name] == nil {
						add(name)
					}
				}
			}
		}
	}
	for _, name := range sortedKeys(overrides) {
		if !seen[name] {
			c.error(path+".fields."+name, "field override does not match an API field or explicit binding")
		}
		if override := overrides[name]; override.Exclude && (override.Name != "" || override.Description != "" || override.PreserveInput || override.Mode != "" || override.RequiresReplace || override.RequireConfiguration || override.UseStateForUnknown || override.Sensitive || override.Collection != "" || override.Default.Kind != 0 || override.ResponseDefault || len(override.Fields) != 0 || override.AllowedValues != nil || override.Minimum != nil || override.Reference != nil || override.Artifact != nil) {
			c.error(path+".fields."+name, "excluded fields cannot declare Terraform behavior")
		}
	}
	attributes := map[string]Attribute{}
	for _, name := range sortedKeys(fields) {
		field := fields[name]
		definition := field.definition
		if definition.Mode == "" {
			switch {
			case dataSource && field.readInput:
				definition.Mode = "required"
			case dataSource || name == identity || !field.create && !field.update:
				definition.Mode = "computed"
			case field.required:
				definition.Mode = "required"
			default:
				definition.Mode = "optional"
			}
		}
		attributes[name] = definition
	}
	resolved := map[string]*Operation{}
	for _, role := range sortedKeys(shapes) {
		shape := shapes[role]
		op := shape.definition
		for _, key := range sortedKeys(shape.parameters) {
			parameter := shape.parameters[key]
			if parameterCovered(op.Inputs, parameter) || !parameter.Required {
				continue
			}
			name := fieldName(parameter.Name, overrides)
			if _, exists := attributes[name]; exists {
				op.Inputs = append(op.Inputs, Input{In: parameter.In, Name: parameter.Name, Attribute: name})
			}
		}
		for _, apiName := range sortedKeys(shape.body) {
			name := fieldName(apiName, overrides)
			attribute, exists := attributes[name]
			if !exists || attribute.Mode == "computed" || inputCoversPath(op.Inputs, []string{apiName}) || attributeInputExists(op.Inputs, name) {
				continue
			}
			op.Inputs = append(op.Inputs, Input{In: "body", Path: []string{apiName}, Attribute: name})
		}
		for i, input := range op.Inputs {
			if input.Attribute == "" || input.Presence != nil {
				continue
			}
			presence := &Presence{Omitted: "omit", Null: "reject", Empty: "send"}
			if inputRequired(input, shape) || attributes[input.Attribute].Mode == "required" {
				presence.Omitted = "error"
			}
			if input.In == "path" {
				presence.Empty = "reject"
			}
			op.Inputs[i].Presence = presence
		}
		if op.Response != nil {
			if op.Response.Fields == nil {
				op.Response.Fields = map[string][]string{}
			}
			for _, apiName := range sortedKeys(shape.response) {
				name := fieldName(apiName, overrides)
				view, _ := effectiveSchema(shape.response[apiName].Value, map[*openapi3.Schema]bool{})
				if _, exists := attributes[name]; !exists || attributes[name].PreserveInput || overrides[apiName].Exclude || view != nil && view.WriteOnly {
					continue
				}
				if _, overridden := op.Response.Fields[name]; !overridden {
					if _, fromRoot := op.Response.RootFields[name]; !fromRoot {
						op.Response.Fields[name] = []string{apiName}
					}
				}
			}
		}
		resolved[role] = &op
	}
	return attributes, resolved
}

func (c *compiler) checkNestedOverrides(location string, schema *openapi3.Schema, path []string, inputs []Input) {
	descendant := false
	for _, input := range inputs {
		if input.In != "body" {
			continue
		}
		if pathPrefix(input.Path, path) {
			return
		}
		descendant = descendant || pathPrefix(path, input.Path)
	}
	if !descendant {
		return
	}
	properties, _, err := objectProperties(schema)
	if err != nil {
		return
	}
	for _, name := range sortedKeys(properties) {
		childPath := append(slices.Clone(path), name)
		view, _ := effectiveSchema(properties[name].Value, map[*openapi3.Schema]bool{})
		if view != nil && view.ReadOnly {
			continue
		}
		if !inputCoversPath(inputs, childPath) {
			c.error(location, "partial object override leaves writable field %s unmapped; bind the remaining fields explicitly", strings.Join(childPath, "."))
			continue
		}
		c.checkNestedOverrides(location, properties[name].Value, childPath, inputs)
	}
}

func fieldName(apiName string, overrides map[string]Attribute) string {
	if override := overrides[apiName]; override.Name != "" {
		return override.Name
	}
	return attributeName(apiName)
}

func inputCoversPath(inputs []Input, path []string) bool {
	return slices.ContainsFunc(inputs, func(input Input) bool {
		return input.In == "body" && (pathPrefix(input.Path, path) || pathPrefix(path, input.Path))
	})
}

func attributeInputExists(inputs []Input, attribute string) bool {
	return slices.ContainsFunc(inputs, func(input Input) bool { return input.Attribute == attribute })
}

func parameterCovered(inputs []Input, parameter *openapi3.Parameter) bool {
	return slices.ContainsFunc(inputs, func(input Input) bool { return input.In == parameter.In && input.Name == parameter.Name })
}

func inputRequired(input Input, shape operationShape) bool {
	if input.In == "body" {
		return len(input.Path) == 1 && slices.Contains(shape.bodyRequired, input.Path[0])
	}
	parameter := shape.parameters[input.In+":"+input.Name]
	return parameter != nil && parameter.Required
}

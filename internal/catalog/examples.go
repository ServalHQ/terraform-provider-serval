package catalog

import (
	"encoding/json"

	"gopkg.in/yaml.v3"
)

type Example struct {
	Values map[string]yaml.Node `yaml:"values,omitempty"`
}

type CompiledExample struct {
	Values map[string]json.RawMessage `json:"values,omitempty"`
}

func (c *compiler) compileExample(path string, example Example, attributes []CompiledAttribute) CompiledExample {
	result := CompiledExample{Values: map[string]json.RawMessage{}}
	fields := map[string]CompiledAttribute{}
	for _, attribute := range attributes {
		fields[attribute.Name] = attribute
	}
	for _, name := range sortedKeys(example.Values) {
		location := path + ".example.values." + name
		attribute, ok := fields[name]
		if !ok || attribute.Mode == "computed" {
			c.error(location, "example must name a configurable Terraform attribute")
			continue
		}
		node := example.Values[name]
		var value any
		if err := node.Decode(&value); err != nil {
			c.error(location, "invalid example value: %s", err)
			continue
		}
		data, err := json.Marshal(value)
		if err != nil {
			c.error(location, "example must be a JSON value: %s", err)
			continue
		}
		result.Values[name] = data
	}
	return result
}

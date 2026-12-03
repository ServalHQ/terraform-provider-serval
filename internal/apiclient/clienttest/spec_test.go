package clienttest

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type document map[string]any

func readSpec(t *testing.T, filename string) document {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	return document(spec)
}

func object(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func keys(value map[string]any) []string {
	result := make([]string, 0, len(value))
	for key := range value {
		result = append(result, key)
	}
	sort.Strings(result)
	return result
}

func (spec document) resolve(t *testing.T, node map[string]any) map[string]any {
	t.Helper()
	seen := map[string]bool{}
	for {
		ref, ok := node["$ref"].(string)
		if !ok {
			return node
		}
		if seen[ref] || !strings.HasPrefix(ref, "#/") {
			t.Fatalf("unsupported or circular reference %q", ref)
		}
		seen[ref] = true
		var value any = map[string]any(spec)
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			value = object(value)[part]
		}
		node = object(value)
		if node == nil {
			t.Fatalf("unresolved reference %q", ref)
		}
	}
}

// Samples deliberately ignore examples/defaults, which may contain real identifiers.
func (spec document) sample(t *testing.T, node map[string]any, depth int, seen map[string]bool) any {
	t.Helper()
	if ref, ok := node["$ref"].(string); ok {
		if seen[ref] {
			return nil
		}
		next := make(map[string]bool, len(seen)+1)
		for key, value := range seen {
			next[key] = value
		}
		next[ref] = true
		return spec.sample(t, spec.resolve(t, node), depth, next)
	}
	if values, ok := node["enum"].([]any); ok {
		for _, value := range values {
			if value != nil {
				return value
			}
		}
	}
	for _, union := range []string{"oneOf", "anyOf"} {
		if variants, ok := node[union].([]any); ok {
			for _, variant := range variants {
				kind, _ := spec.resolve(t, object(variant))["type"].(string)
				if kind != "null" {
					return spec.sample(t, object(variant), depth, seen)
				}
			}
			return nil
		}
	}
	if variants, ok := node["allOf"].([]any); ok {
		result := map[string]any{}
		for _, variant := range variants {
			sample := spec.sample(t, object(variant), depth, seen)
			if fields, ok := sample.(map[string]any); ok {
				for key, value := range fields {
					result[key] = value
				}
			} else if sample != nil {
				return sample
			}
		}
		if node["properties"] != nil {
			own := map[string]any{"type": "object", "properties": node["properties"]}
			for key, value := range object(spec.sample(t, own, depth, seen)) {
				result[key] = value
			}
		}
		return result
	}
	kind, _ := node["type"].(string)
	if kinds, ok := node["type"].([]any); ok {
		kind = "null"
		for _, candidate := range kinds {
			if candidate != "null" {
				kind, _ = candidate.(string)
				break
			}
		}
	}
	switch kind {
	case "null":
		return nil
	case "string":
		formats := map[string]string{
			"duration": "60s", "date-time": "2026-12-01T12:34:56Z", "date": "2026-12-01",
			"uuid": "00000000-0000-4000-8000-000000000001", "byte": "c3ludGhldGlj",
			"binary": "c3ludGhldGlj", "email": "synthetic@example.test", "uri": "https://example.test/synthetic",
		}
		if value, ok := formats[fmt.Sprint(node["format"])]; ok {
			return value
		}
		return "synthetic-value"
	case "integer":
		return json.Number("7")
	case "number":
		return json.Number("1.25")
	case "boolean":
		return true
	case "array":
		if depth >= 4 {
			return []any{}
		}
		value := spec.sample(t, object(node["items"]), depth+1, seen)
		if value == nil {
			return []any{}
		}
		return []any{value}
	default:
		result := map[string]any{}
		if depth >= 4 {
			return result
		}
		for _, key := range keys(object(node["properties"])) {
			value := spec.sample(t, object(object(node["properties"])[key]), depth+1, seen)
			if value != nil {
				result[key] = value
			}
		}
		switch additional := node["additionalProperties"].(type) {
		case map[string]any:
			result["syntheticKey"] = spec.sample(t, additional, depth+1, seen)
		case bool:
			if additional {
				result["syntheticKey"] = "synthetic-value"
			}
		default:
			if len(object(node["properties"])) == 0 {
				result["syntheticKey"] = "synthetic-value"
			}
		}
		return result
	}
}

func marshal(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

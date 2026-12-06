package catalog

import (
	"path"
	"slices"
	"strings"
)

func (c *compiler) validateExportField(location string, definition Attribute, kind *TerraformType) {
	if reference := definition.Reference; reference != nil {
		valid := kind != nil && (kind.Kind == "string" || kind.Kind == "array" && kind.Items != nil && kind.Items.Kind == "string")
		if !valid {
			c.error(location+".reference", "references require IDs or collections of IDs")
		}
		if len(reference.ResourceTypes) == 0 {
			c.error(location+".reference.resource_types", "at least one target resource or data source is required")
		}
		for i, target := range reference.ResourceTypes {
			_, managed := c.definition.Resources[target]
			_, readable := c.definition.DataSources[target]
			if !managed && !readable || slices.Contains(reference.ResourceTypes[:i], target) {
				c.error(location+".reference.resource_types", "unknown or duplicate target %q", target)
			}
		}
		if reference.Parent && (kind == nil || kind.Kind != "string" || len(reference.ResourceTypes) != 1) {
			c.error(location+".reference.parent", "parent references require a single scalar target")
		}
	}
	if artifact := definition.Artifact; artifact != nil {
		if kind == nil || kind.Kind != "string" || definition.Mode == "computed" || definition.Sensitive {
			c.error(location+".artifact", "artifacts require configurable non-sensitive strings")
		}
		pattern := artifact.PathPattern
		if pattern == "" || path.IsAbs(pattern) || path.Clean(pattern) != pattern || strings.Contains(pattern, "\\") || strings.HasPrefix(pattern, "../") || !strings.Contains(pattern, "{slug}") || strings.Count(pattern, "{") != 1 || strings.Count(pattern, "}") != 1 {
			c.error(location+".artifact.path_pattern", "path_pattern must be a clean relative path with one {slug} placeholder")
		}
	}
}

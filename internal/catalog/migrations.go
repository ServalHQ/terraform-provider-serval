package catalog

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func (c *compiler) stateUpgrades(path string, resource Resource) []StateUpgrade {
	if resource.SchemaVersion < 0 {
		c.error(path+".schema_version", "schema version cannot be negative")
	}
	seen := map[int64]bool{}
	result := make([]StateUpgrade, 0, len(resource.StateUpgrades))
	for index, upgrade := range resource.StateUpgrades {
		location := fmt.Sprintf("%s.state_upgrades[%d]", path, index)
		if upgrade.FromVersion < 0 || upgrade.FromVersion >= resource.SchemaVersion {
			c.error(location+".from_version", "upgrade version must be nonnegative and older than schema_version")
		}
		if seen[upgrade.FromVersion] {
			c.error(location+".from_version", "duplicate upgrade for schema version %d", upgrade.FromVersion)
		}
		seen[upgrade.FromVersion] = true
		targets := map[string]string{}
		for _, from := range sortedKeys(upgrade.Renames) {
			to := upgrade.Renames[from]
			fieldPath := location + ".renames." + from
			if !identifier.MatchString(from) || !identifier.MatchString(to) {
				c.error(fieldPath, "state renames require root Terraform attribute names")
			}
			if _, exists := resource.Attributes[to]; !exists {
				c.error(fieldPath, "rename target %q is not a current Terraform attribute", to)
			}
			if _, exists := resource.Attributes[from]; exists {
				c.error(fieldPath, "rename source %q must not be a current Terraform attribute", from)
			}
			if from == resource.Identity.Attribute || to == resource.Identity.Attribute {
				c.error(fieldPath, "state upgrades must preserve the identity attribute")
			}
			if previous, exists := targets[to]; exists {
				c.error(fieldPath, "rename target %q is already used by %q", to, previous)
			}
			targets[to] = from
		}
		for _, from := range sortedKeys(upgrade.Moves) {
			to := upgrade.Moves[from]
			location := location + ".moves." + from
			fromPath, toPath := strings.Split(from, "."), strings.Split(to, ".")
			for _, path := range [][]string{fromPath, toPath} {
				for _, name := range path {
					if !identifier.MatchString(name) {
						c.error(location, "state moves require dot-separated attribute names")
					}
				}
				if path[0] == resource.Identity.Attribute {
					c.error(location, "state upgrades must preserve the identity attribute")
				}
			}
			if _, exists := resource.Attributes[toPath[0]]; !exists {
				c.error(location, "move target must name a current Terraform attribute")
			}
			if pathPrefix(fromPath, toPath) || pathPrefix(toPath, fromPath) {
				c.error(location, "state move source and target must not overlap")
			}
			if _, renamed := upgrade.Renames[fromPath[0]]; renamed {
				c.error(location, "state move source is consumed by an earlier rename; use the renamed path")
			}
			for other, target := range upgrade.Moves {
				if other == from {
					continue
				}
				otherPath := strings.Split(other, ".")
				if pathPrefix(fromPath, otherPath) || pathPrefix(otherPath, fromPath) {
					c.error(location, "state move sources must not overlap")
				}
				for _, candidate := range [][]string{strings.Split(other, "."), strings.Split(target, ".")} {
					if pathPrefix(toPath, candidate) || pathPrefix(candidate, toPath) {
						c.error(location, "state move target overlaps another move")
					}
				}
			}
		}
		var decodes [][]string
		for index, path := range upgrade.JSONDecodes {
			location := fmt.Sprintf("%s.json_decodes[%d]", location, index)
			if len(path) == 0 {
				c.error(location, "JSON decoding requires an attribute path")
				continue
			}
			if path[0] == resource.Identity.Attribute {
				c.error(location, "state upgrades must preserve the identity attribute")
			}
			if _, exists := resource.Attributes[path[0]]; !exists {
				c.error(location, "JSON decoding must name a current Terraform attribute")
			}
			for _, name := range path {
				if !identifier.MatchString(name) {
					c.error(location, "JSON decoding requires attribute names")
				}
			}
			for _, prior := range upgrade.JSONDecodes[:index] {
				if pathPrefix(prior, path) || pathPrefix(path, prior) {
					c.error(location, "JSON decoding paths must not overlap")
				}
			}
			for _, target := range upgrade.Moves {
				if pathPrefix(strings.Split(target, "."), path) {
					c.error(location, "JSON decoding runs before moves and cannot decode a move destination")
				}
			}
			decodes = append(decodes, slices.Clone(path))
		}
		removed := map[string]bool{}
		for _, name := range upgrade.Removals {
			if !identifier.MatchString(name) || removed[name] {
				c.error(location+".removals", "removals require distinct root attribute names")
			}
			removed[name] = true
			if name == resource.Identity.Attribute {
				c.error(location+".removals", "state upgrades must preserve the identity attribute")
			}
			if _, exists := resource.Attributes[name]; exists {
				c.error(location+".removals", "cannot remove a current Terraform attribute")
			}
			if _, renamed := upgrade.Renames[name]; renamed {
				c.error(location+".removals", "cannot remove an attribute consumed by a rename")
			}
			for source := range upgrade.Moves {
				if strings.Split(source, ".")[0] == name {
					c.error(location+".removals", "cannot remove a root used by a move")
				}
			}
		}
		result = append(result, StateUpgrade{FromVersion: upgrade.FromVersion, Renames: maps.Clone(upgrade.Renames), Moves: maps.Clone(upgrade.Moves), JSONDecodes: decodes, Removals: slices.Clone(upgrade.Removals)})
	}
	if resource.SchemaVersion >= 0 && int64(len(seen)) != resource.SchemaVersion {
		c.error(path+".state_upgrades", "declare a direct upgrade to the current schema from every earlier schema version")
	}
	slices.SortFunc(result, func(a, b StateUpgrade) int { return cmp.Compare(a.FromVersion, b.FromVersion) })
	return result
}

func (c *compiler) validateStateUpgradePaths(location string, resource CompiledResource) {
	for index, upgrade := range resource.StateUpgrades {
		for _, target := range upgrade.Moves {
			if !migrationPathExists(resource.Attributes, strings.Split(target, ".")) {
				c.error(fmt.Sprintf("%s.state_upgrades[%d].moves", location, index), "move target %q does not name a current attribute", target)
			}
		}
		for _, path := range upgrade.JSONDecodes {
			if !migrationPathExists(resource.Attributes, path) {
				c.error(fmt.Sprintf("%s.state_upgrades[%d].json_decodes", location, index), "JSON decoding path %q does not name a current attribute", strings.Join(path, "."))
			}
		}
	}
}

func migrationPathExists(attributes []CompiledAttribute, path []string) bool {
	if len(path) == 0 {
		return false
	}
	var current *TerraformType
	var overrides map[string]CompiledFieldOverride
	for _, attribute := range attributes {
		if attribute.Name == path[0] {
			current = attribute.Type
			overrides = attribute.Fields
			break
		}
	}
	for _, name := range path[1:] {
		if current == nil {
			return false
		}
		if current.Kind == "dynamic" {
			var err error
			current, err = ObjectProjection(current.Schema)
			if err != nil {
				return false
			}
		}
		var next *TerraformType
		for _, property := range current.Properties {
			field := overrides[property.Name]
			if !field.Exclude && field.TerraformName(property.Name) == name {
				next = property.Type
				overrides = field.Fields
				break
			}
		}
		current = next
	}
	return current != nil
}

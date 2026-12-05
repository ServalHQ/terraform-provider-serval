package catalog

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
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
		result = append(result, StateUpgrade{FromVersion: upgrade.FromVersion, Renames: maps.Clone(upgrade.Renames)})
	}
	if resource.SchemaVersion >= 0 && int64(len(seen)) != resource.SchemaVersion {
		c.error(path+".state_upgrades", "declare a direct upgrade to the current schema from every earlier schema version")
	}
	slices.SortFunc(result, func(a, b StateUpgrade) int { return cmp.Compare(a.FromVersion, b.FromVersion) })
	return result
}

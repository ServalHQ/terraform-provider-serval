package catalog

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/acceptance/testfixtures/legacy"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestStateUpgradeContracts(t *testing.T) {
	definition, spec := fixture(t)
	resource := definition.Resources["example"]
	resource.SchemaVersion = 2
	resource.StateUpgrades = []StateUpgrade{
		{FromVersion: 1},
		{FromVersion: 0, Renames: map[string]string{"old_name": "name"}},
	}
	definition.Resources["example"] = resource
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	got := compiled.Resources[0]
	if got.SchemaVersion != 2 || len(got.StateUpgrades) != 2 || got.StateUpgrades[0].FromVersion != 0 || got.StateUpgrades[1].FromVersion != 1 {
		t.Fatalf("unexpected compiled migrations: %+v", got)
	}
	if got.StateUpgrades[0].Renames["old_name"] != "name" {
		t.Fatalf("rename was lost: %+v", got.StateUpgrades)
	}
	got.StateUpgrades[0].Renames["old_name"] = "changed"
	if resource.StateUpgrades[0].FromVersion != 1 || resource.StateUpgrades[1].Renames["old_name"] != "name" {
		t.Fatal("compilation shares mutable migration data with the input")
	}
}

func TestStateUpgradeContractValidation(t *testing.T) {
	tests := []struct {
		name     string
		version  int64
		upgrades []StateUpgrade
		want     string
	}{
		{"negative version", -1, nil, "schema version cannot be negative"},
		{"missing upgrade", 1, nil, "every earlier schema version"},
		{"missing intermediate upgrade", 2, []StateUpgrade{{FromVersion: 1}}, "every earlier schema version"},
		{"negative source version", 1, []StateUpgrade{{FromVersion: -1}}, "nonnegative and older"},
		{"same version", 1, []StateUpgrade{{FromVersion: 1}}, "nonnegative and older"},
		{"future version", 1, []StateUpgrade{{FromVersion: 2}}, "nonnegative and older"},
		{"duplicate version", 1, []StateUpgrade{{FromVersion: 0}, {FromVersion: 0}}, "duplicate upgrade"},
		{"unknown target", 1, []StateUpgrade{{Renames: map[string]string{"old": "missing"}}}, "not a current Terraform attribute"},
		{"current source", 1, []StateUpgrade{{Renames: map[string]string{"name": "name"}}}, "must not be a current Terraform attribute"},
		{"nested source", 1, []StateUpgrade{{Renames: map[string]string{"old.name": "name"}}}, "root Terraform attribute names"},
		{"nested target", 1, []StateUpgrade{{Renames: map[string]string{"old": "name.child"}}}, "root Terraform attribute names"},
		{"identity target", 1, []StateUpgrade{{Renames: map[string]string{"old_id": "id"}}}, "preserve the identity"},
		{"identity source", 1, []StateUpgrade{{Renames: map[string]string{"id": "name"}}}, "preserve the identity"},
		{"colliding target", 1, []StateUpgrade{{Renames: map[string]string{"old": "name", "older": "name"}}}, "already used"},
		{"empty JSON path", 1, []StateUpgrade{{JSONDecodes: [][]string{{}}}}, "requires an attribute path"},
		{"identity JSON path", 1, []StateUpgrade{{JSONDecodes: [][]string{{"id"}}}}, "preserve the identity"},
		{"unknown nested JSON path", 1, []StateUpgrade{{JSONDecodes: [][]string{{"name", "missing"}}}}, "does not name a current attribute"},
		{"overlapping JSON paths", 1, []StateUpgrade{{JSONDecodes: [][]string{{"name"}, {"name"}}}}, "must not overlap"},
		{"unknown nested move target", 1, []StateUpgrade{{Moves: map[string]string{"old": "name.missing"}}}, "does not name a current attribute"},
		{"overlapping move", 1, []StateUpgrade{{Moves: map[string]string{"name": "name.child"}}}, "must not overlap"},
		{"move identity", 1, []StateUpgrade{{Moves: map[string]string{"id": "name"}}}, "preserve the identity"},
		{"remove identity", 1, []StateUpgrade{{Removals: []string{"id"}}}, "preserve the identity"},
		{"remove current", 1, []StateUpgrade{{Removals: []string{"name"}}}, "cannot remove a current"},
		{"duplicate removal", 1, []StateUpgrade{{Removals: []string{"legacy", "legacy"}}}, "distinct root"},
		{"nested removal", 1, []StateUpgrade{{Removals: []string{"legacy.child"}}}, "distinct root"},
		{"renamed removal", 1, []StateUpgrade{{Renames: map[string]string{"legacy": "name"}, Removals: []string{"legacy"}}}, "consumed by a rename"},
		{"moved removal", 1, []StateUpgrade{{Moves: map[string]string{"legacy.child": "name"}, Removals: []string{"legacy"}}}, "root used by a move"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := fixture(t)
			resource := definition.Resources["example"]
			resource.SchemaVersion = test.version
			resource.StateUpgrades = test.upgrades
			definition.Resources["example"] = resource
			_, err := Compile(context.Background(), definition, spec)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("wanted %q, got %v", test.want, err)
			}
		})
	}
}

func TestStateUpgradeYAMLContract(t *testing.T) {
	input := strings.Replace(basicCatalog, "    identity:", "    schema_version: 1\n    state_upgrades:\n      - from_version: 0\n        renames: {old_name: name}\n    identity:", 1)
	definition, err := Parse("migration.yaml", []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	_, spec := fixture(t)
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Resources[0].SchemaVersion != 1 || compiled.Resources[0].StateUpgrades[0].Renames["old_name"] != "name" {
		t.Fatalf("state upgrade metadata was not parsed: %+v", compiled.Resources[0])
	}
	for _, replacement := range []string{
		"from_version: 0\n        arbitrary_script: clear()",
		"from_version: 0\n        from_version: 1",
	} {
		_, err := Parse("invalid.yaml", []byte(strings.Replace(input, "from_version: 0", replacement, 1)))
		if err == nil {
			t.Fatal("accepted unknown or duplicate migration settings")
		}
	}
}

func TestStateUpgradeTransformationOrder(t *testing.T) {
	for _, test := range []struct {
		name    string
		upgrade StateUpgrade
		want    string
	}{
		{"overlapping sources", StateUpgrade{Moves: map[string]string{"old": "container", "old.leaf": "label"}}, "move sources must not overlap"},
		{"renamed source", StateUpgrade{Renames: map[string]string{"old": "container"}, Moves: map[string]string{"old.leaf": "label"}}, "consumed by an earlier rename"},
		{"decode moved value", StateUpgrade{Moves: map[string]string{"old": "label"}, JSONDecodes: [][]string{{"label"}}}, "cannot decode a move destination"},
		{"decode moved child", StateUpgrade{Moves: map[string]string{"old": "container"}, JSONDecodes: [][]string{{"container", "leaf"}}}, "cannot decode a move destination"},
		{"rename then decode then move", StateUpgrade{Renames: map[string]string{"old": "container"}, JSONDecodes: [][]string{{"container"}}, Moves: map[string]string{"container.leaf": "label"}}, ""},
		{"decode parent before inserting child", StateUpgrade{JSONDecodes: [][]string{{"container"}}, Moves: map[string]string{"old": "container.leaf"}}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, _ := fixture(t)
			c := &compiler{definition: definition}
			resource := Resource{SchemaVersion: 1, Identity: Identity{Attribute: "id"}, Attributes: map[string]Attribute{"id": {}, "container": {}, "label": {}}, StateUpgrades: []StateUpgrade{test.upgrade}}
			c.stateUpgrades("resources.example", resource)
			if test.want == "" {
				if len(c.errors) != 0 {
					t.Fatal(c.errors)
				}
			} else if len(c.errors) == 0 || !strings.Contains(c.errors.Error(), test.want) {
				t.Fatalf("wanted %q, got %v", test.want, c.errors)
			}
		})
	}
}

func TestCustomServiceMigrationAndComputedScopedID(t *testing.T) {
	compiled, err := CompileFile(context.Background(), "../../terraform.yaml", Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range compiled.Resources {
		if resource.Name != "custom_service" {
			continue
		}
		want := []StateUpgrade{{FromVersion: 0, Renames: map[string]string{"team_id": "workspace_id"}}}
		if resource.SchemaVersion != 1 || !reflect.DeepEqual(resource.StateUpgrades, want) {
			t.Fatalf("missing compatibility contract: %+v", resource)
		}
		for _, attribute := range resource.Attributes {
			if attribute.Name == "scoped_id" {
				if attribute.Mode != "optional_computed" {
					t.Fatalf("server-generated identity must be accepted in state: %s", attribute.Mode)
				}
				return
			}
		}
		t.Fatal("missing scoped_id field")
	}
	t.Fatal("missing custom_service resource")
}

func TestFrozenCustomServiceVersionZeroSchema(t *testing.T) {
	data, err := os.ReadFile("testdata/custom_service_v0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var frozen struct {
		Version    int64 `json:"version"`
		Attributes map[string]struct {
			Type     string `json:"type"`
			Required bool   `json:"required"`
			Optional bool   `json:"optional"`
			Computed bool   `json:"computed"`
		} `json:"attributes"`
	}
	if err := json.Unmarshal(data, &frozen); err != nil {
		t.Fatal(err)
	}
	existing := legacy.CustomServiceSchema(context.Background())
	if frozen.Version != 0 || frozen.Version != existing.Version || len(frozen.Attributes) != len(existing.Attributes) {
		t.Fatal("frozen schema does not match the legacy schema")
	}
	for name, expected := range frozen.Attributes {
		attribute, exists := existing.Attributes[name]
		if !exists || expected.Type != "string" || !attribute.GetType().Equal(types.StringType) || attribute.IsRequired() != expected.Required || attribute.IsOptional() != expected.Optional || attribute.IsComputed() != expected.Computed {
			t.Errorf("legacy schema changed for %s", name)
		}
	}
}

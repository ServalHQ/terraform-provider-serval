package tfruntime

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestNestedStateMigrationPreservesUnmovedFields(t *testing.T) {
	current := schema.Schema{Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true},
		"settings": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
			"empty": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{}},
			"routing": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
				"members": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Required: true},
				}},
			}},
			"retained": schema.BoolAttribute{Optional: true},
		}},
	}}
	upgrade := StateUpgrade{Moves: map[string]string{"settings.old_name": "settings.routing.members.name"}, JSONDecodes: [][]string{{"settings", "empty"}}}
	for _, test := range []struct{ name, raw, want, error string }{
		{"move and decode", `{"id":"keep","settings":{"old_name":"alice","empty":"{}","retained":false}}`, `{"id":"keep","settings":{"empty":{},"routing":{"members":{"name":"alice"}},"retained":false}}`, ""},
		{"null parent", `{"id":"keep","settings":null}`, `{"id":"keep","settings":null}`, ""},
		{"null source", `{"id":"keep","settings":{"old_name":null,"empty":null}}`, `{"id":"keep","settings":{"empty":null}}`, ""},
		{"collision", `{"id":"keep","settings":{"old_name":"alice","routing":{"members":{"name":"bob"}}}}`, "", "overwrite"},
		{"malformed JSON", `{"id":"keep","settings":{"empty":"{"}}`, "", "not valid encoded JSON"},
		{"wrong encoded type", `{"id":"keep","settings":{"empty":"42"}}`, "", "does not match"},
		{"unexpected attribute", `{"id":"keep","settings":{"old_name":"alice","orphan":true}}`, "", "does not match"},
		{"nonobject parent", `{"id":"keep","settings":"invalid"}`, "", "requires an object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, err := upgradeState(context.Background(), []byte(test.raw), current, upgrade)
			if test.error != "" {
				if err == nil || !strings.Contains(err.Error(), test.error) {
					t.Fatalf("want %q, got %v", test.error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want, err := tftypes.ValueFromJSON([]byte(test.want), current.Type().TerraformType(context.Background()))
			if err != nil || !value.Equal(want) {
				t.Fatalf("migration changed identity or lost values: %s %v", value, err)
			}
		})
	}
}

func TestStateUpgradeRenamesBeforeDecodingAndMoving(t *testing.T) {
	ctx := context.Background()
	current := schema.Schema{Attributes: map[string]schema.Attribute{
		"id":   schema.StringAttribute{Computed: true},
		"name": schema.StringAttribute{Optional: true},
		"settings": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
			"retained": schema.BoolAttribute{Optional: true},
		}},
	}}
	upgrade := StateUpgrade{
		Renames:     map[string]string{"old": "settings"},
		JSONDecodes: [][]string{{"settings"}},
		Moves:       map[string]string{"settings.leaf": "name"},
	}
	value, err := upgradeState(ctx, []byte(`{"id":"keep","old":"{\"leaf\":\"alice\",\"retained\":false}"}`), current, upgrade)
	if err != nil {
		t.Fatal(err)
	}
	want, err := tftypes.ValueFromJSON([]byte(`{"id":"keep","name":"alice","settings":{"retained":false}}`), current.Type().TerraformType(ctx))
	if err != nil || !value.Equal(want) {
		t.Fatalf("ordered transformations lost state: %s %v", value, err)
	}
}

func TestStateUpgradeRemovesOnlyDeclaredLegacyFields(t *testing.T) {
	ctx := context.Background()
	current := schema.Schema{Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true}, "name": schema.StringAttribute{Required: true},
	}}
	upgrade := StateUpgrade{Removals: []string{"retired", "absent"}}
	result, err := upgradeState(ctx, []byte(`{"id":"keep","name":"same","retired":["old"]}`), current, upgrade)
	want, _ := tftypes.ValueFromJSON([]byte(`{"id":"keep","name":"same"}`), current.Type().TerraformType(ctx))
	if err != nil || !result.Equal(want) {
		t.Fatalf("explicit removal lost retained state: %v %v", result, err)
	}
	if _, err := upgradeState(ctx, []byte(`{"id":"keep","name":"same","unexpected":true}`), current, upgrade); err == nil {
		t.Fatal("undeclared old field was silently discarded")
	}
}

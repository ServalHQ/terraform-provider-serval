package catalog

import (
	"context"
	"strings"
	"testing"
)

func TestResourceExportCapability(t *testing.T) {
	for _, value := range []string{"", "true", "false"} {
		t.Run("export="+value, func(t *testing.T) {
			raw := basicCatalog
			if value != "" {
				raw = strings.Replace(raw, "    identity:", "    export: "+value+"\n    identity:", 1)
			}
			d, err := Parse("fixture.yaml", []byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			_, spec := fixture(t)
			compiled, err := Compile(context.Background(), d, spec)
			if err != nil {
				t.Fatal(err)
			}
			if len(compiled.Resources) != 1 {
				t.Fatal("export capability removed managed resource")
			}
			capability := compiled.Resources[0].Export
			if value == "" && capability != nil || value != "" && (capability == nil || *capability != (value == "true")) {
				t.Fatalf("export setting lost: %v", capability)
			}
		})
	}
	if _, err := Parse("fixture.yaml", []byte(strings.Replace(basicCatalog, "    identity:", "    export: unsupported\n    identity:", 1))); err == nil {
		t.Fatal("invalid export capability accepted")
	}
}

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotProvenance(t *testing.T) {
	const snapshot = "openapi: 3.1.0\n"
	for _, test := range []struct {
		name, contents, path, commit, wantError string
	}{
		{"matching", snapshot, "spec/openapi.yaml", strings.Repeat("a", 40), ""},
		{"changed snapshot", snapshot + "info: {}\n", "spec/openapi.yaml", strings.Repeat("a", 40), "snapshot hash mismatch"},
		{"untracked input", snapshot, "spec/auth-openapi.yaml", strings.Repeat("a", 40), "missing provenance"},
		{"mutable source revision", snapshot, "spec/openapi.yaml", "main", "full commit SHA"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "spec"), 0755); err != nil {
				t.Fatal(err)
			}
			manifest := fmt.Sprintf(`{
				"repository": "example/api",
				"commit": %q,
				"files": [{"path": "spec/openapi.yaml", "source_path": "public/api.yaml", "sha256": "%x"}]
			}`, test.commit, sha256.Sum256([]byte(snapshot)))
			for path, contents := range map[string]string{
				"spec/provenance.json": manifest,
				"spec/openapi.yaml":    test.contents,
			} {
				if err := os.WriteFile(filepath.Join(root, path), []byte(contents), 0644); err != nil {
					t.Fatal(err)
				}
			}
			err := verify(root, []string{test.path})
			if test.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("got %v, want error containing %q", err, test.wantError)
			}
		})
	}
}

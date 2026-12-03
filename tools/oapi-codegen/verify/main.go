package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type provenance struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	Files      []struct {
		Path       string `json:"path"`
		SourcePath string `json:"source_path"`
		SHA256     string `json:"sha256"`
	} `json:"files"`
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: verify <repository root> <spec paths...>")
		os.Exit(2)
	}
	if err := verify(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func verify(root string, paths []string) error {
	data, err := os.ReadFile(filepath.Join(root, "spec", "provenance.json"))
	if err != nil {
		return err
	}
	var manifest provenance
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("read provenance: %w", err)
	}
	commit, err := hex.DecodeString(manifest.Commit)
	if manifest.Repository == "" || err != nil || len(commit) != 20 {
		return fmt.Errorf("provenance must identify a source repository and full commit SHA")
	}
	hashes := make(map[string]string, len(manifest.Files))
	for _, file := range manifest.Files {
		if _, exists := hashes[file.Path]; exists {
			return fmt.Errorf("duplicate provenance entry for %s", file.Path)
		}
		if file.SourcePath == "" {
			return fmt.Errorf("missing original source path for %s", file.Path)
		}
		hashes[file.Path] = file.SHA256
	}
	for _, path := range paths {
		expected, exists := hashes[path]
		if !exists {
			return fmt.Errorf("missing provenance for %s", path)
		}
		contents, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return err
		}
		actual := fmt.Sprintf("%x", sha256.Sum256(contents))
		if expected != actual {
			return fmt.Errorf("snapshot hash mismatch for %s: recorded %s, actual %s", path, expected, actual)
		}
	}
	return nil
}

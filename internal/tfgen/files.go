package tfgen

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func WriteFiles(directory string, files map[string][]byte, check bool) error {
	var names []string
	for name := range files {
		if !filepath.IsLocal(name) || filepath.Ext(name) != ".go" || !bytes.HasPrefix(files[name], []byte(generatedHeader)) {
			return fmt.Errorf("invalid generated file %q", name)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	var obsolete []string
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) && path == directory {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("generated output contains symlink: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(data, []byte(generatedHeader)) {
			return fmt.Errorf("refusing to overwrite handwritten file: %s", path)
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		if _, exists := files[relative]; !exists {
			obsolete = append(obsolete, relative)
		}
		return nil
	})
	if err != nil {
		return err
	}
	var changed []string
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !bytes.Equal(data, files[name]) {
			changed = append(changed, name)
		}
	}
	if check {
		changed = append(changed, obsolete...)
		slices.Sort(changed)
		if len(changed) > 0 {
			return fmt.Errorf("generated Terraform files are stale: %s; run ./scripts/generate-terraform", strings.Join(changed, ", "))
		}
		return nil
	}
	for _, name := range changed {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := writeFile(path, files[name]); err != nil {
			return err
		}
	}
	for _, name := range obsolete {
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tfgen-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(0o644); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

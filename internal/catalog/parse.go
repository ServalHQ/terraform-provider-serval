package catalog

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

type Location struct {
	Filename string `json:"filename"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
}

type Diagnostic struct {
	Location
	Message string `json:"message"`
}

type Diagnostics []Diagnostic

func (d Diagnostics) Error() string {
	lines := make([]string, len(d))
	for i, item := range d {
		lines[i] = fmt.Sprintf("%s:%d:%d: %s: %s", item.Filename, item.Line, item.Column, item.Path, item.Message)
	}
	return strings.Join(lines, "\n")
}

func Parse(filename string, data []byte) (*Definition, error) {
	var node yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&node); err != nil {
		return nil, fmt.Errorf("%s: parse catalog: %w", filename, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("%s: parse catalog: %w", filename, err)
		}
		return nil, fmt.Errorf("%s:%d: catalog must contain one YAML document", filename, extra.Line)
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: catalog must be a YAML mapping", filename)
	}
	definition := &Definition{filename: filename, locations: map[string]Location{}}
	if err := indexLocations(node.Content[0], "", filename, definition.locations); err != nil {
		return nil, err
	}
	decoder = yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(definition); err != nil {
		return nil, fmt.Errorf("%s: decode catalog: %w", filename, err)
	}
	return definition, nil
}

func indexLocations(node *yaml.Node, path, filename string, locations map[string]Location) error {
	locations[path] = Location{Filename: filename, Path: path, Line: node.Line, Column: node.Column}
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		return Diagnostics{{Location: locations[path], Message: "YAML aliases and anchors are not supported"}}
	}
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Value == "<<" {
				return Diagnostics{{Location: locations[path], Message: "mapping keys must be strings; YAML merge keys are not supported"}}
			}
			if err := indexLocations(node.Content[i+1], join(path, key.Value), filename, locations); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			if err := indexLocations(child, fmt.Sprintf("%s[%d]", path, i), filename, locations); err != nil {
				return err
			}
		}
	}
	return nil
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func (d *Definition) location(path string) Location {
	want := path
	for {
		if loc, ok := d.locations[path]; ok {
			loc.Path = want
			return loc
		}
		index := strings.LastIndexAny(path, ".[")
		if index < 0 {
			return Location{Filename: d.filename, Path: want, Line: 1, Column: 1}
		}
		path = path[:index]
	}
}

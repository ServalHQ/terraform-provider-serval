package tfgen

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func renderExportRegistry(items []entry, packagePath string) ([]byte, error) {
	var output strings.Builder
	output.WriteString(generatedHeader + "\n" + `package generatedtf
import (
 "context"
 "encoding/json"
 "github.com/hashicorp/terraform-plugin-framework/resource/schema"
`)
	for _, item := range items {
		if exportable(item) {
			fmt.Fprintf(&output, "%s %q\n", item.name, packagePath+"/resources/"+item.name)
		}
	}
	output.WriteString(`)
type ResourceDescription struct {
 Type string
 IdentityAttribute string
 SchemaVersion int64
 Read ReadDescription
 References []ReferenceDescription
 ContentFields []ContentFieldDescription
}
type ReadDescription struct {
 OperationID string
 Method string
 Path string
 Inputs []ReadInput
 ResponsePath []string
 NullView string
 ResponseFields []ReadField
}
type ReadInput struct {
 In string
 Name string
 Path []string
 Attribute string
 Constant json.RawMessage
}
type ReadField struct {
 Attribute string
 Path []string
 FromRoot bool
}
type ReferenceDescription struct {
 Path []string
 ResourceTypes []string
 TargetAttribute string
 Parent bool
}
type ContentFieldDescription struct {
 Path []string
 PathPattern string
}
type ExportBinding struct {
 Schema func(context.Context) schema.Schema
 SchemaVersion int64
 IdentityAttribute string
 Decode func(json.RawMessage) (any, error)
 Description ResourceDescription
}
func ExportBindings() map[string]ExportBinding {
 return map[string]ExportBinding{
`)
	for _, item := range items {
		if exportable(item) {
			fmt.Fprintf(&output, "%q: { Schema: %s.Schema, SchemaVersion: %d, IdentityAttribute: %q, Decode: func(data json.RawMessage) (any,error) { return %s.DecodeRead(data, %s.Model{}) }, Description: ResourceDescription{Type:%q,IdentityAttribute:%q,SchemaVersion:%d,\n", "serval_"+item.name, item.name, item.version, item.identity, item.name, item.name, "serval_"+item.name, item.identity, item.version)
			for _, op := range item.operations {
				if op.Role == "read" {
					fmt.Fprintf(&output, "Read:ReadDescription{OperationID:%q, Method:%q, Path:%q, Inputs:[]ReadInput{", op.OperationID, op.Method, op.Path)
					for _, in := range op.Inputs {
						constant := "nil"
						if len(in.Constant) > 0 {
							constant = fmt.Sprintf("json.RawMessage(%q)", string(in.Constant))
						}
						fmt.Fprintf(&output, "{In:%q,Name:%q,Path:%s,Attribute:%q,Constant:%s},", in.In, in.Name, stringSlice(in.Path), in.Attribute, constant)
					}
					fmt.Fprint(&output, "},")
					if op.Response != nil {
						fmt.Fprintf(&output, "ResponsePath:%s,NullView:%q,ResponseFields:[]ReadField{", stringSlice(op.Response.Path), op.Response.NullView)
						for _, f := range op.Response.Fields {
							fmt.Fprintf(&output, "{Attribute:%q,Path:%s,FromRoot:%t},", f.Attribute, stringSlice(f.Path), f.FromRoot)
						}
						fmt.Fprint(&output, "},")
					}
					fmt.Fprint(&output, "},\n")
				}
			}
			var references, artifacts []string
			for _, a := range item.attributes {
				if err := exportFieldMetadata([]string{a.Name}, a.Type, a.Reference, a.Artifact, a.Fields, &references, &artifacts); err != nil {
					return nil, fmt.Errorf("%s.%s: %w", item.name, a.Name, err)
				}
			}
			fmt.Fprintf(&output, "References:[]ReferenceDescription{%s},ContentFields:[]ContentFieldDescription{%s},}},\n", strings.Join(references, ","), strings.Join(artifacts, ","))
		}
	}
	output.WriteString("}\n}\n")
	return format.Source([]byte(output.String()))
}

// Direct export decodes a read response without request inputs. A scoped resource
// whose required fields exist only in the request cannot be reconstructed safely.
func exportable(item entry) bool {
	if item.dataSource {
		return false
	}
	readFields := map[string]bool{}
	for _, op := range item.operations {
		if op.Role == "read" && op.Response != nil {
			for _, field := range op.Response.Fields {
				readFields[field.Attribute] = true
			}
		}
	}
	for _, attribute := range item.attributes {
		if attribute.Mode == "required" && !readFields[attribute.Name] {
			return false
		}
	}
	return true
}

func exportFieldMetadata(path []string, value *catalog.TerraformType, reference *catalog.Reference, artifact *catalog.Artifact, fields map[string]catalog.CompiledFieldOverride, references, artifacts *[]string) error {
	if value == nil {
		return nil
	}
	if reference != nil {
		refPath := append([]string{}, path...)
		if value.Kind == "array" {
			refPath = append(refPath, "*")
		}
		targets := make([]string, len(reference.ResourceTypes))
		for i, target := range reference.ResourceTypes {
			targets[i] = "serval_" + target
		}
		*references = append(*references, fmt.Sprintf("{Path:%s,ResourceTypes:%s,TargetAttribute:\"id\",Parent:%t}", stringSlice(refPath), stringSlice(targets), reference.Parent))
	}
	if artifact != nil {
		*artifacts = append(*artifacts, fmt.Sprintf("{Path:%s,PathPattern:%q}", stringSlice(path), artifact.PathPattern))
	}
	if len(fields) == 0 {
		return nil
	}
	if value.Kind == "array" {
		return exportFieldMetadata(append(append([]string{}, path...), "*"), value.Items, nil, nil, fields, references, artifacts)
	}
	projected, err := staticProjectionWithFields(value, fields)
	if err != nil {
		return err
	}
	if projected.AdditionalProperties != nil {
		return exportFieldMetadata(append(append([]string{}, path...), "*"), projected.AdditionalProperties, nil, nil, fields, references, artifacts)
	}
	for _, property := range projected.Properties {
		field := fields[property.Name]
		if field.Exclude {
			continue
		}
		child := append(append([]string{}, path...), field.TerraformName(property.Name))
		if err := exportFieldMetadata(child, property.Type, field.Reference, field.Artifact, field.Fields, references, artifacts); err != nil {
			return err
		}
	}
	return nil
}

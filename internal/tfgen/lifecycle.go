package tfgen

import (
	"fmt"
	"go/format"
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

func renderLifecycle(item entry) ([]byte, error) {
	var out strings.Builder
	kind := "Resource"
	frameworkKind := "resource"
	if item.dataSource {
		kind = "DataSource"
		frameworkKind = "datasource"
	}
	fmt.Fprintf(&out, "package %s\nimport (\n", item.name)
	fmt.Fprintln(&out, `"github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"`)
	fmt.Fprintf(&out, "%q\n", frameworkImport+frameworkKind)
	if !item.dataSource {
		fmt.Fprintf(&out, "%q\n", frameworkImport+"types")
	}
	fmt.Fprintln(&out, ")")
	fmt.Fprintf(&out, "func New%s(client *tfruntime.ClientHolder) %s.%s {\n", kind, frameworkKind, kind)
	fmt.Fprintf(&out, "return tfruntime.New%s(client, tfruntime.%sDefinition[Model]{\nName:%q, Schema:Schema, Validators:ConfigValidators,\n", kind, kind, item.name)
	if !item.dataSource {
		valid := false
		for _, attribute := range item.attributes {
			if attribute.Name == item.identity && attribute.Type.Kind == "string" {
				valid = true
			}
		}
		if !valid {
			return nil, fmt.Errorf("lifecycle identity must name a string attribute")
		}
		field := GoName(item.identity)
		fmt.Fprintf(&out, "Identity:%q, GetIdentity:func(model Model) types.String {return model.%s}, SetIdentity:func(model *Model,id types.String){model.%s=id},\nVersion:%d,\n", item.identity, field, field, item.version)
		if len(item.upgrades) > 0 {
			fmt.Fprintln(&out, "Upgrades:map[int64]map[string]string{")
			for _, upgrade := range item.upgrades {
				fmt.Fprintf(&out, "%d:{", upgrade.FromVersion)
				var names []string
				for name := range upgrade.Renames {
					names = append(names, name)
				}
				slices.Sort(names)
				for _, name := range names {
					fmt.Fprintf(&out, "%q:%q,", name, upgrade.Renames[name])
				}
				fmt.Fprintln(&out, "},")
			}
			fmt.Fprintln(&out, "},")
		}
	}
	for _, operation := range item.operations {
		name := GoName(operation.Role)
		fmt.Fprintf(&out, "%s:tfruntime.Operation[Model]{Call:%s,", name, name)
		if operation.Response != nil {
			fmt.Fprintf(&out, "Decode:Decode%s,", name)
			if !item.dataSource {
				for _, field := range operation.Response.Fields {
					if field.Attribute != item.identity {
						continue
					}
					path := slices.Clone(field.Path)
					if !field.FromRoot {
						path = append(slices.Clone(operation.Response.Path), path...)
					}
					fmt.Fprintf(&out, "IdentityPath:%s,", stringSlice(path))
				}
			}
		}
		fmt.Fprintln(&out, "Fields:[]tfruntime.Field{")
		seen := map[string]bool{}
		for _, input := range operation.Inputs {
			if input.Attribute == "" || seen[input.Attribute] {
				continue
			}
			seen[input.Attribute] = true
			mode := ""
			hasDefault := false
			for _, attribute := range item.attributes {
				if attribute.Name == input.Attribute {
					mode = attribute.Mode
					hasDefault = len(attribute.Default) != 0
				}
			}
			null := "reject"
			if input.Presence != nil {
				null = input.Presence.Null
			}
			fmt.Fprintf(&out, "{Name:%q,Mode:%q,Null:%q,HasDefault:%t},\n", input.Attribute, mode, null, hasDefault)
		}
		fmt.Fprintln(&out, "}},")
	}
	fmt.Fprintln(&out, "})\n}")
	return []byte(out.String()), nil
}

func renderRegistry(entries []entry, packagePath string) ([]byte, error) {
	if err := module.CheckImportPath(packagePath); err != nil {
		return nil, fmt.Errorf("invalid generated package import path")
	}
	var out strings.Builder
	fmt.Fprintln(&out, "package generatedtf\nimport (")
	fmt.Fprintln(&out, `"github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"`)
	fmt.Fprintf(&out, "%q\n%q\n", frameworkImport+"resource", frameworkImport+"datasource")
	for _, item := range entries {
		fmt.Fprintf(&out, "%s_%s %q\n", item.kind(), item.name, packagePath+"/"+item.kind()+"/"+item.name)
	}
	fmt.Fprintln(&out, ")")
	for _, source := range []bool{false, true} {
		kind, frameworkKind, constructor := "Resources", "resource", "NewResource"
		if source {
			kind, frameworkKind, constructor = "DataSources", "datasource", "NewDataSource"
		}
		typeName := "Resource"
		if source {
			typeName = "DataSource"
		}
		fmt.Fprintf(&out, "func %s(client *tfruntime.ClientHolder) map[string]func() %s.%s {\nreturn map[string]func() %s.%s{\n", kind, frameworkKind, typeName, frameworkKind, typeName)
		for _, item := range entries {
			if item.dataSource != source {
				continue
			}
			fmt.Fprintf(&out, "%q:func() %s.%s{return %s_%s.%s(client)},\n", item.name, frameworkKind, typeName, item.kind(), item.name, constructor)
		}
		fmt.Fprintln(&out, "}\n}")
	}
	return format.Source(append([]byte(generatedHeader+"\n"), []byte(out.String())...))
}

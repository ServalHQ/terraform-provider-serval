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
	if !item.dataSource || len(item.selection.Selectors) > 0 {
		fmt.Fprintf(&out, "%q\n", frameworkImport+"types")
	}
	if item.selection.Wait {
		fmt.Fprintln(&out, `"context"; "time"; "github.com/hashicorp/terraform-plugin-framework/diag"`)
	}
	fmt.Fprintln(&out, ")")
	fmt.Fprintf(&out, "func New%s(client *tfruntime.ClientHolder) %s.%s {\n", kind, frameworkKind, kind)
	fmt.Fprintf(&out, "return tfruntime.New%s(client, tfruntime.%sDefinition[Model]{\nName:%q, Schema:Schema, Validators:ConfigValidators,\n", kind, kind, item.name)
	if item.pagination != nil {
		var itemsPath []string
		call := "ReadPage"
		for _, field := range item.operations[0].Response.Fields {
			if field.Attribute == item.pagination.ItemsAttribute {
				itemsPath = field.Path
			}
		}
		if len(item.selection.Selectors) > 0 {
			call = "ResolvePage"
			for _, operation := range item.operations {
				if operation.Role == "resolve" {
					itemsPath = operation.Response.Path
				}
			}
		}
		if len(itemsPath) == 0 {
			return nil, fmt.Errorf("list items must have a response field mapping")
		}
		fmt.Fprintf(&out, "Pagination:&tfruntime.Pagination[Model]{Call:%s, ItemsPath:%s, NextTokenPath:%s, IdentityPath:%s,", call, stringSlice(itemsPath), stringSlice(item.pagination.ResponseToken), stringSlice(item.pagination.ItemIdentity))
		if item.pagination.Mode == "single_page" {
			fmt.Fprint(&out, "SinglePage:true,")
		}
		fmt.Fprintln(&out, "},")
	}
	if len(item.selection.Selectors) > 0 {
		field := GoName(item.lookup)
		fmt.Fprintf(&out, "Lookup:&tfruntime.Lookup[Model]{Identity:%q,GetIdentity:func(model Model) types.String{return model.%s},SetIdentity:func(model *Model,id types.String){model.%s=id},Required:%s,NotFoundMessage:%q,Selectors:[]tfruntime.Selector[Model]{", item.lookup, field, field, stringSlice(item.selection.Required), item.selection.NotFoundMessage)
		for _, name := range sortedModelNames(item.selection.Selectors) {
			fmt.Fprintf(&out, "{Attribute:%q,Path:%s,Value:func(model Model) types.String{return model.%s}},", name, stringSlice(item.selection.Selectors[name]), GoName(name))
		}
		fmt.Fprintln(&out, "},")
		if item.selection.Wait {
			fmt.Fprintln(&out, "GetTimeout:func(ctx context.Context, model Model)(time.Duration,diag.Diagnostics){return model.Timeouts.Read(ctx,0)},")
		}
		fmt.Fprintln(&out, "},")
	}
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
			fmt.Fprintln(&out, "Upgrades:map[int64]tfruntime.StateUpgrade{")
			for _, upgrade := range item.upgrades {
				fmt.Fprintf(&out, "%d:{", upgrade.FromVersion)
				for _, binding := range []struct {
					name   string
					values map[string]string
				}{{"Renames", upgrade.Renames}, {"Moves", upgrade.Moves}} {
					fmt.Fprintf(&out, "%s:map[string]string{", binding.name)
					for _, name := range sortedModelNames(binding.values) {
						fmt.Fprintf(&out, "%q:%q,", name, binding.values[name])
					}
					fmt.Fprint(&out, "},")
				}
				fmt.Fprint(&out, "JSONDecodes:[][]string{")
				for _, path := range upgrade.JSONDecodes {
					fmt.Fprintf(&out, "%s,", stringSlice(path))
				}
				fmt.Fprint(&out, "},")
				fmt.Fprintf(&out, "Removals:%s,", stringSlice(upgrade.Removals))
				fmt.Fprintln(&out, "},")
			}
			fmt.Fprintln(&out, "},")
		}
	}
	for _, operation := range item.operations {
		if operation.Role == "resolve" {
			continue
		}
		name := GoName(operation.Role)
		fmt.Fprintf(&out, "%s:tfruntime.Operation[Model]{Call:%s,", name, name)
		if operation.Response != nil {
			fmt.Fprintf(&out, "Decode:Decode%s,", name)
			if !item.dataSource || len(item.selection.Selectors) > 0 {
				identity := item.identity
				if item.dataSource {
					identity = item.lookup
				}
				for _, field := range operation.Response.Fields {
					if field.Attribute != identity {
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
		renderField := func(name, omitted, null string) {
			seen[name] = true
			mode := ""
			hasDefault := false
			for _, attribute := range item.attributes {
				if attribute.Name == name {
					mode = attribute.Mode
					hasDefault = len(attribute.Default) != 0
				}
			}
			if omitted == "omit" && null == "reject" {
				for _, candidate := range operation.Inputs {
					if candidate.When != nil && candidate.When.Attribute == name && candidate.When.State == "null" {
						omitted = "clear"
					}
				}
			}
			fmt.Fprintf(&out, "{Name:%q,Mode:%q,Omitted:%q,Null:%q,HasDefault:%t},\n", name, mode, omitted, null, hasDefault)
		}
		for _, input := range operation.Inputs {
			if input.Attribute == "" || seen[input.Attribute] {
				continue
			}
			omitted, null := "omit", "reject"
			if input.Presence != nil {
				omitted = input.Presence.Omitted
				null = input.Presence.Null
			}
			renderField(input.Attribute, omitted, null)
		}
		for _, input := range operation.Inputs {
			if input.When != nil && !seen[input.When.Attribute] {
				renderField(input.When.Attribute, "omit", "reject")
			}
		}
		if len(item.selection.Selectors) > 0 {
			for _, attribute := range item.attributes {
				if seen[attribute.Name] || attribute.Mode == "computed" {
					continue
				}
				fmt.Fprintf(&out, "{Name:%q,Mode:%q,Omitted:%q,Null:%q},\n", attribute.Name, attribute.Mode, "omit", "reject")
			}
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

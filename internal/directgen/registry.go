package directgen

import (
	"slices"

	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf"
)

const (
	ResourceTypeAccessRelationship = "serval_access_relationship"
	ResourceTypeGroup              = "serval_group"
	ResourceTypeWorkspace          = "serval_workspace"
	ResourceTypeWorkflow           = "serval_workflow"
	ResourceTypeForm               = "serval_form"
	ResourceTypeSkill              = "serval_skill"
	ResourceTypeAccessPolicy       = "serval_access_policy"
	ResourceTypeApprovalProcedure  = "serval_approval_procedure"
	ResourceTypeAccessProfile      = "serval_access_profile"
	ResourceTypeAccessProfileGrant = "serval_access_profile_grant"
	ResourceTypeAppInstance        = "serval_app_instance"
	ResourceTypeAppResource        = "serval_app_resource"
	ResourceTypeAppResourceRole    = "serval_app_resource_role"
	ResourceTypeCustomService      = "serval_custom_service"
)

var resourceRegistry = generatedtf.ExportBindings()

func GetRegistryEntry(resourceType string) (generatedtf.ExportBinding, bool) {
	entry, ok := resourceRegistry[resourceType]
	return entry, ok
}

func SupportedResourceTypes() []string {
	types := make([]string, 0, len(resourceRegistry))
	for kind := range resourceRegistry {
		types = append(types, kind)
	}
	slices.Sort(types)
	return types
}

type ResourceDescription = generatedtf.ResourceDescription
type ReadDescription = generatedtf.ReadDescription
type ReadInput = generatedtf.ReadInput
type ReadField = generatedtf.ReadField
type ReferenceDescription = generatedtf.ReferenceDescription
type ContentFieldDescription = generatedtf.ContentFieldDescription

func DescribeResourceType(resourceType string) (ResourceDescription, bool) {
	entry, ok := GetRegistryEntry(resourceType)
	if !ok {
		return ResourceDescription{}, false
	}
	result := entry.Description
	result.References = slices.Clone(result.References)
	for i := range result.References {
		result.References[i].Path = slices.Clone(result.References[i].Path)
		result.References[i].ResourceTypes = slices.Clone(result.References[i].ResourceTypes)
	}
	result.ContentFields = slices.Clone(result.ContentFields)
	for i := range result.ContentFields {
		result.ContentFields[i].Path = slices.Clone(result.ContentFields[i].Path)
	}
	result.Read.ResponsePath = slices.Clone(result.Read.ResponsePath)
	result.Read.Inputs = slices.Clone(result.Read.Inputs)
	for i := range result.Read.Inputs {
		result.Read.Inputs[i].Path = slices.Clone(result.Read.Inputs[i].Path)
		result.Read.Inputs[i].Constant = slices.Clone(result.Read.Inputs[i].Constant)
	}
	result.Read.ResponseFields = slices.Clone(result.Read.ResponseFields)
	for i := range result.Read.ResponseFields {
		result.Read.ResponseFields[i].Path = slices.Clone(result.Read.ResponseFields[i].Path)
	}
	return result, true
}

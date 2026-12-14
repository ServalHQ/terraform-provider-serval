// Package export provides a public API for generating Terraform state files and
// HCL configuration directly from raw Serval API JSON responses.
package export

import (
	"encoding/json"

	"github.com/ServalHQ/terraform-provider-serval/internal/directgen"
)

type Resource = directgen.Resource

type GenerateResult = directgen.GenerateResult

type GenerateOptions = directgen.GenerateOptions

var Generate = directgen.Generate

// GenerateForSingleResource is a convenience method that generates state attributes
// and HCL for a single resource using default options.
func GenerateForSingleResource(resourceType, resourceName string, rawJSON json.RawMessage) (stateAttrs json.RawMessage, hcl string, err error) {
	return directgen.GenerateForSingleResource(resourceType, resourceName, rawJSON, directgen.DefaultOptions())
}

var DefaultOptions = directgen.DefaultOptions

var SupportedResourceTypes = directgen.SupportedResourceTypes

const (
	ResourceTypeAccessRelationship = directgen.ResourceTypeAccessRelationship
	ResourceTypeGroup              = directgen.ResourceTypeGroup
	ResourceTypeWorkspace          = directgen.ResourceTypeWorkspace
	ResourceTypeWorkflow           = directgen.ResourceTypeWorkflow
	ResourceTypeForm               = directgen.ResourceTypeForm
	ResourceTypeSkill              = directgen.ResourceTypeSkill
	ResourceTypeAccessPolicy       = directgen.ResourceTypeAccessPolicy
	ResourceTypeApprovalProcedure  = directgen.ResourceTypeApprovalProcedure
	ResourceTypeAccessProfile      = directgen.ResourceTypeAccessProfile
	ResourceTypeAccessProfileGrant = directgen.ResourceTypeAccessProfileGrant
	ResourceTypeAppInstance        = directgen.ResourceTypeAppInstance
	ResourceTypeAppResource        = directgen.ResourceTypeAppResource
	ResourceTypeAppResourceRole    = directgen.ResourceTypeAppResourceRole
	ResourceTypeCustomService      = directgen.ResourceTypeCustomService
)

type ResourceDescription = directgen.ResourceDescription
type ReadDescription = directgen.ReadDescription
type ReadInput = directgen.ReadInput
type ReadField = directgen.ReadField
type ReferenceDescription = directgen.ReferenceDescription
type ContentFieldDescription = directgen.ContentFieldDescription

var DescribeResourceType = directgen.DescribeResourceType

package tfgen_test

import (
	"context"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/datasources/user"
	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/custom_service"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type schemaProvider struct{}

func (schemaProvider) Metadata(_ context.Context, _ provider.MetadataRequest, response *provider.MetadataResponse) {
	response.TypeName = "serval"
}
func (schemaProvider) Schema(_ context.Context, _ provider.SchemaRequest, response *provider.SchemaResponse) {
	response.Schema = providerschema.Schema{}
}
func (schemaProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}
func (schemaProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return schemaResource{} }}
}
func (schemaProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{func() datasource.DataSource { return schemaDataSource{} }}
}

type schemaResource struct{}

func (schemaResource) Metadata(_ context.Context, request resource.MetadataRequest, response *resource.MetadataResponse) {
	response.TypeName = request.ProviderTypeName + "_custom_service"
}
func (schemaResource) Schema(ctx context.Context, _ resource.SchemaRequest, response *resource.SchemaResponse) {
	response.Schema = custom_service.Schema(ctx)
}
func (schemaResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return custom_service.ConfigValidators(ctx)
}
func (schemaResource) Create(context.Context, resource.CreateRequest, *resource.CreateResponse) {
	panic("schema tests must not execute lifecycle callbacks")
}
func (schemaResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
	panic("schema tests must not execute lifecycle callbacks")
}
func (schemaResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
	panic("schema tests must not execute lifecycle callbacks")
}
func (schemaResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
	panic("schema tests must not execute lifecycle callbacks")
}

type schemaDataSource struct{}

func (schemaDataSource) Metadata(_ context.Context, request datasource.MetadataRequest, response *datasource.MetadataResponse) {
	response.TypeName = request.ProviderTypeName + "_user"
}
func (schemaDataSource) Schema(ctx context.Context, _ datasource.SchemaRequest, response *datasource.SchemaResponse) {
	response.Schema = user.Schema(ctx)
}
func (schemaDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return user.ConfigValidators(ctx)
}
func (schemaDataSource) Read(context.Context, datasource.ReadRequest, *datasource.ReadResponse) {
	panic("schema tests must not execute lifecycle callbacks")
}

func TestGeneratedSchemasThroughFrameworkProtocol(t *testing.T) {
	ctx := context.Background()
	server := providerserver.NewProtocol6(schemaProvider{})()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertNoDiagnostics(t, schemas.Diagnostics)
	resourceType := schemas.ResourceSchemas["serval_custom_service"].ValueType()
	dataSourceType := schemas.DataSourceSchemas["serval_user"].ValueType()
	config := dynamicObject(t, resourceType, map[string]any{"name": "service", "domain": "example.test", "workspace_id": "workspace-1"})
	validated, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "serval_custom_service", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	assertNoDiagnostics(t, validated.Diagnostics)
	invalid := dynamicObject(t, resourceType, map[string]any{"name": "service", "workspace_id": "workspace-1"})
	validated, err = server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "serval_custom_service", Config: invalid})
	if err != nil || !hasError(validated.Diagnostics) {
		t.Fatalf("missing required domain should be rejected: %#v, %v", validated, err)
	}
	unknown := dynamicObject(t, resourceType, map[string]any{"name": tftypes.UnknownValue, "domain": "example.test", "workspace_id": "workspace-1"})
	validated, err = server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "serval_custom_service", Config: unknown})
	if err != nil {
		t.Fatal(err)
	}
	assertNoDiagnostics(t, validated.Diagnostics)
	for _, test := range []struct {
		id      any
		wantErr bool
	}{{id: "user-1"}, {id: tftypes.UnknownValue}, {id: nil, wantErr: true}} {
		response, err := server.ValidateDataResourceConfig(ctx, &tfprotov6.ValidateDataResourceConfigRequest{TypeName: "serval_user", Config: dynamicObject(t, dataSourceType, map[string]any{"id": test.id})})
		if err != nil || hasError(response.Diagnostics) != test.wantErr {
			t.Fatalf("user ID validation: %#v, %v", response, err)
		}
	}
	prior := dynamicObject(t, resourceType, map[string]any{"id": "service-1", "name": "service", "domain": "example.test", "workspace_id": "workspace-1"})
	updatedConfig := dynamicObject(t, resourceType, map[string]any{"name": "service", "domain": "example.test", "workspace_id": "workspace-2"})
	proposed := dynamicObject(t, resourceType, map[string]any{"id": "service-1", "name": "service", "domain": "example.test", "workspace_id": "workspace-2"})
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "serval_custom_service", PriorState: prior, ProposedNewState: proposed, Config: updatedConfig})
	if err != nil {
		t.Fatal(err)
	}
	assertNoDiagnostics(t, plan.Diagnostics)
	if len(plan.RequiresReplace) != 1 || !plan.RequiresReplace[0].Equal(tftypes.NewAttributePath().WithAttributeName("workspace_id")) {
		t.Fatalf("workspace change lost replacement rule: %#v", plan.RequiresReplace)
	}
	planned, err := plan.PlannedState.Unmarshal(resourceType)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]tftypes.Value
	if err := planned.As(&values); err != nil {
		t.Fatal(err)
	}
	if values["id"].IsKnown() {
		t.Fatal("computed ID must remain unknown when replanning a changed resource")
	}
}

func dynamicObject(t *testing.T, objectType tftypes.Type, values map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	object := objectType.(tftypes.Object)
	attributes := map[string]tftypes.Value{}
	for name, attributeType := range object.AttributeTypes {
		attributes[name] = tftypes.NewValue(attributeType, values[name])
	}
	value, err := tfprotov6.NewDynamicValue(objectType, tftypes.NewValue(objectType, attributes))
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func hasError(diagnostics []*tfprotov6.Diagnostic) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func assertNoDiagnostics(t *testing.T, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	if hasError(diagnostics) {
		t.Fatalf("Framework diagnostics: %#v", diagnostics)
	}
}

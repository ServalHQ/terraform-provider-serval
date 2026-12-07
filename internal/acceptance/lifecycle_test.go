package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	providerimpl "github.com/ServalHQ/terraform-provider-serval/internal"
	"github.com/ServalHQ/terraform-provider-serval/internal/acceptance/testfixtures/legacy"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const serviceAddress = "serval_custom_service.test"

func TestTerraformLifecycle(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	initial := serviceConfig(fixture.server.URL, "workspace-1", "Initial", "initial.example.test")
	updated := serviceConfig(fixture.server.URL, "workspace-1", "Updated", "updated.example.test")
	replaced := serviceConfig(fixture.server.URL, "workspace-2", "Updated", "updated.example.test")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet(serviceAddress, "scoped_id"),
				resource.TestCheckResourceAttr(serviceAddress, "workspace_id", "workspace-1"),
				captureID(&originalID),
			), ConfigPlanChecks: emptyPlans()},
			{ResourceName: serviceAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: serviceAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: initial, PlanOnly: true},
			{Config: updated, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(serviceAddress, "name", "Updated"),
				resource.TestCheckResourceAttr(serviceAddress, "domain", "updated.example.test"),
				func(state *terraform.State) error { return sameID(state, originalID) },
			), ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() { fixture.change(originalID, "name", "Outside Terraform") }, Config: updated,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}},
			{Config: replaced, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionReplace)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}, Check: func(state *terraform.State) error {
				if id := state.RootModule().Resources[serviceAddress].Primary.ID; id == originalID {
					return fmt.Errorf("workspace replacement retained old identity %s", id)
				}
				return nil
			}},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 2 || fixture.deletes != 2 {
		t.Fatalf("unexpected mutation counts: creates=%d deletes=%d", fixture.creates, fixture.deletes)
	}
	for _, request := range fixture.createBodies {
		if _, exists := request["scopedId"]; exists {
			t.Fatal("unconfigured scoped ID was sent during creation")
		}
	}
}

func TestTerraformExternalDeletion(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	config := serviceConfig(fixture.server.URL, "workspace-1", "Deletion", "deletion.example.test")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, Check: captureID(&originalID)},
			{PreConfig: func() { fixture.remove(originalID) }, Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}, Check: func(state *terraform.State) error {
					if state.RootModule().Resources[serviceAddress].Primary.ID == originalID {
						return fmt.Errorf("external deletion was not reconciled")
					}
					return nil
				}},
		},
	})
}

func TestTerraformConfiguredScopedIdentity(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	config := serviceConfig(fixture.server.URL, "workspace-1", "Scoped identity", "scoped.example.test")
	withScope := func(value string) string {
		return strings.Replace(config, "  domain =", fmt.Sprintf("  scoped_id = %q\n  domain =", value), 1)
	}
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: withScope("csvc_abcdefghijklmnopqrstuv"), Check: resource.ComposeTestCheckFunc(captureID(&originalID), resource.TestCheckResourceAttr(serviceAddress, "scoped_id", "csvc_abcdefghijklmnopqrstuv")), ConfigPlanChecks: emptyPlans()},
			{Config: withScope("csvc_ABCDEFGHIJKLMNOPQRSTUV"), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(serviceAddress, "scoped_id", "csvc_ABCDEFGHIJKLMNOPQRSTUV"),
				func(state *terraform.State) error { return sameID(state, originalID) },
			), ConfigPlanChecks: emptyPlans()},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: resource.TestCheckResourceAttr(serviceAddress, "scoped_id", "csvc_ABCDEFGHIJKLMNOPQRSTUV")},
		},
	})
}

func TestTerraformStateUpgrade(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	fixture.services["legacy-service"] = map[string]string{
		"id": "legacy-service", "teamId": "team-abc-123", "name": "Internal API Gateway",
		"domain": "api.internal.example.com", "scopedId": "csvc_abcdefghijklmnopqrstuv",
	}
	const priorState = `{"id":"legacy-service","team_id":"team-abc-123","name":"Internal API Gateway","domain":"api.internal.example.com"}`
	oldConfig := strings.ReplaceAll(serviceConfig(fixture.server.URL, "team-abc-123", "Internal API Gateway", "api.internal.example.com"), "workspace_id", "team_id")
	newConfig := serviceConfig(fixture.server.URL, "team-abc-123", "Internal API Gateway", "api.internal.example.com")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: oldConfig, ProtoV6ProviderFactories: legacyFactories(func() frameworkresource.Resource {
				return legacy.NewStateResource("custom_service", legacy.CustomServiceSchema(context.Background()), priorState)
			}), Check: captureID(&originalID)},
			{Config: newConfig, ProtoV6ProviderFactories: factories(),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceAddress, "workspace_id", "team-abc-123"),
					resource.TestCheckResourceAttrSet(serviceAddress, "scoped_id"),
					func(state *terraform.State) error { return sameID(state, originalID) },
				)},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 0 || fixture.updates != 0 || fixture.deletes != 1 {
		t.Fatalf("state migration mutated the remote object: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
}

func TestTerraformUserRead(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{Config: userConfig(fixture.server.URL, "user-1", false), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("data.serval_user.test", "email", "owner@example.test"),
			resource.TestCheckResourceAttr("data.serval_user.test", "department", "Engineering"),
			resource.TestCheckResourceAttr("data.serval_user.test", "first_name", "Terraform"),
		)}},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 0 || fixture.updates != 0 || fixture.deletes != 0 {
		t.Fatal("a user data-source read caused a mutation")
	}
}

func TestTerraformClientCredentials(t *testing.T) {
	terraformExecutable(t)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	fixture := newFixture(t)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{Config: userConfig(fixture.server.URL, "user-1", true), Check: resource.TestCheckResourceAttr("data.serval_user.test", "email", "owner@example.test")}},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.tokens == 0 {
		t.Fatal("client-credentials configuration did not exchange a token")
	}
}

func TestTerraformUserErrors(t *testing.T) {
	terraformExecutable(t)
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			fixture := newFixture(t)
			fixture.userStatus = status
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: userConfig(fixture.server.URL, "user-1", false), ExpectError: regexp.MustCompile(fmt.Sprintf("(?i)(%d|not found)", status))}},
			})
		})
	}
}

func TestTerraformRefreshFailurePreservesObject(t *testing.T) {
	terraformExecutable(t)
	fixture := newFixture(t)
	config := serviceConfig(fixture.server.URL, "workspace-1", "Preserved", "preserved.example.test")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, Check: captureID(&originalID)},
			{PreConfig: func() { fixture.setReadStatus(http.StatusForbidden) }, Config: config, PlanOnly: true, ExpectError: regexp.MustCompile("403")},
			{PreConfig: func() { fixture.setReadStatus(0) }, Config: config, Check: func(state *terraform.State) error { return sameID(state, originalID) }, ConfigPlanChecks: emptyPlans()},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 1 {
		t.Fatalf("failed refresh caused recreation: %d creates", fixture.creates)
	}
}

func TestTerraformEmptyNameRejected(t *testing.T) {
	terraformExecutable(t)
	invalidName := regexp.MustCompile(`name:\s+apijson:\s+input\s+cannot\s+be\s+empty`)
	t.Run("create", func(t *testing.T) {
		fixture := newFixture(t)
		resource.Test(t, resource.TestCase{
			IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
			Steps: []resource.TestStep{{
				Config:      serviceConfig(fixture.server.URL, "workspace-1", "", "invalid.example.test"),
				ExpectError: invalidName,
			}},
		})
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		if fixture.creates != 0 || fixture.updates != 0 || fixture.deletes != 0 {
			t.Fatalf("invalid creation reached the API: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
		}
	})
	t.Run("update", func(t *testing.T) {
		fixture := newFixture(t)
		valid := serviceConfig(fixture.server.URL, "workspace-1", "Preserved", "preserved.example.test")
		var originalID string
		resource.Test(t, resource.TestCase{
			IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
			// A refresh must not conceal state changes from the rejected update.
			AdditionalCLIOptions: &resource.AdditionalCLIOptions{Plan: resource.PlanOptions{NoRefresh: true}},
			Steps: []resource.TestStep{
				{Config: valid, Check: captureID(&originalID)},
				{Config: serviceConfig(fixture.server.URL, "workspace-1", "", "preserved.example.test"), ExpectError: invalidName},
				{Config: valid, ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}, Check: resource.ComposeTestCheckFunc(
					func(state *terraform.State) error { return sameID(state, originalID) },
					resource.TestCheckResourceAttr(serviceAddress, "name", "Preserved"),
				)},
			},
		})
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		if fixture.creates != 1 || fixture.updates != 0 || fixture.deletes != 1 {
			t.Fatalf("invalid update caused a mutation or recreation: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
		}
	})
}

func terraformExecutable(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("Terraform CLI acceptance is excluded by -short")
	}
	t.Setenv(resource.EnvTfAccProviderNamespace, "servalhq")
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" && os.Getenv("TF_ACC_TERRAFORM_VERSION") == "" {
		t.Setenv("TF_ACC_TERRAFORM_VERSION", "1.13.5")
	}
}

func factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"serval": func() (tfprotov6.ProviderServer, error) {
			return providerserver.NewProtocol6WithError(providerimpl.NewProvider("test")())()
		},
	}
}

type legacyProvider struct {
	provider.Provider
	newResource func() frameworkresource.Resource
}

func (p legacyProvider) Resources(context.Context) []func() frameworkresource.Resource {
	return []func() frameworkresource.Resource{p.newResource}
}

func legacyFactories(newResource func() frameworkresource.Resource) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"serval": func() (tfprotov6.ProviderServer, error) {
			return providerserver.NewProtocol6WithError(legacyProvider{Provider: providerimpl.NewProvider("test")(), newResource: newResource})()
		},
	}
}

func emptyPlans() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PostApplyPreRefresh:  []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
}

func captureID(destination *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		*destination = state.RootModule().Resources[serviceAddress].Primary.ID
		if *destination == "" {
			return fmt.Errorf("resource identity is empty")
		}
		return nil
	}
}

func sameID(state *terraform.State, expected string) error {
	if got := state.RootModule().Resources[serviceAddress].Primary.ID; got != expected {
		return fmt.Errorf("resource identity changed from %q to %q", expected, got)
	}
	return nil
}

func providerConfig(baseURL string, credentials bool) string {
	auth := `bearer_token = "test-token"`
	if credentials {
		auth = "client_id = \"test-client\"\nclient_secret = \"test-secret\""
	}
	return fmt.Sprintf(`terraform {
  required_providers {
    serval = { source = "ServalHQ/serval" }
  }
}
provider "serval" {
  base_url = %q
  %s
}
`, baseURL, auth)
}

func serviceConfig(baseURL, workspace, name, domain string) string {
	return providerConfig(baseURL, false) + fmt.Sprintf(`resource "serval_custom_service" "test" {
  workspace_id = %q
  name = %q
  domain = %q
}
`, workspace, name, domain)
}

func userConfig(baseURL, id string, credentials bool) string {
	return providerConfig(baseURL, credentials) + fmt.Sprintf("data \"serval_user\" \"test\" { id = %q }\n", id)
}

type apiFixture struct {
	mu                                sync.Mutex
	server                            *httptest.Server
	services                          map[string]map[string]string
	createBodies                      []map[string]string
	creates, updates, deletes, tokens int
	userStatus, readStatus            int
}

func newFixture(t *testing.T) *apiFixture {
	t.Helper()
	fixture := &apiFixture{services: map[string]map[string]string{}}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.handle))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *apiFixture) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v2/auth/token" {
		client, secret, ok := r.BasicAuth()
		if !ok || client != "test-client" || secret != "test-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.tokens++
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "test-token", "token_type": "Bearer", "expires_in": 3600})
		return
	}
	if r.Header.Get("Authorization") != "Bearer test-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v2/users/") {
		if f.userStatus != 0 {
			w.WriteHeader(f.userStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{
			"id": strings.TrimPrefix(r.URL.Path, "/v2/users/"), "email": "owner@example.test", "name": "Terraform Owner", "firstName": "Terraform", "department": "Engineering", "createdAt": "2026-01-01T00:00:00Z",
		}})
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v2/custom-services" {
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.createBodies = append(f.createBodies, input)
		f.creates++
		id := fmt.Sprintf("cs-%d", f.creates)
		record := map[string]string{"id": id, "name": input["name"], "teamId": input["teamId"], "domain": input["domain"], "scopedId": input["scopedId"]}
		if record["scopedId"] == "" {
			record["scopedId"] = fmt.Sprintf("csvc_%022d", f.creates)
		}
		f.services[id] = record
		_ = json.NewEncoder(w).Encode(map[string]any{"data": record})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v2/custom-services/")
	record, exists := f.services[id]
	if !exists {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if f.readStatus != 0 {
			w.WriteHeader(f.readStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": record})
	case http.MethodPut:
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for key, value := range input {
			record[key] = value
		}
		f.updates++
		_ = json.NewEncoder(w).Encode(map[string]any{"data": record})
	case http.MethodDelete:
		delete(f.services, id)
		f.deletes++
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *apiFixture) change(id, key, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.services[id][key] = value
}

func (f *apiFixture) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.services, id)
}

func (f *apiFixture) setReadStatus(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readStatus = status
}

func (f *apiFixture) checkDestroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.services) > 0 {
		return fmt.Errorf("%d custom services remain after destroy", len(f.services))
	}
	return nil
}

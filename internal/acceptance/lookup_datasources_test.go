package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const (
	lookupResourceAddress = "data.serval_app_resource.group"
	lookupMemberAddress   = "data.serval_app_resource_role.member"
	lookupAppID           = "okta-app-fixture"
	lookupExternalID      = "external-group-42 /?+=雪"
	lookupResourceID      = "synced-group-42"
	lookupMemberID        = "synced-member-42"
)

// terraform_data supplies an initially unknown ID; the HTTP fixture simulates sync,
// making each synced object available only after its first empty successful read.
func TestTerraformExternalIDLookupDelayedSyncLifecycle(t *testing.T) {
	terraformExecutable(t)
	f := newLookupFixture(t)
	f.resourceAbsences, f.memberAbsences = 1, 1
	config := f.config(true, true, true, "AWS administrator")
	var managedID string
	firstPlan := emptyPlans()
	firstPlan.PreApply = []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(lookupResourceAddress, plancheck.ResourceActionRead),
		plancheck.ExpectUnknownValue(lookupResourceAddress, tfjsonpath.New("external_id")),
		plancheck.ExpectResourceAction(lookupMemberAddress, plancheck.ResourceActionRead),
		plancheck.ExpectUnknownValue(lookupMemberAddress, tfjsonpath.New("resource_id")),
		lookupReadPlanCheck{fixture: f, deferred: true},
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, ConfigPlanChecks: firstPlan, Check: resource.ComposeTestCheckFunc(
				captureRoleID(&managedID), lookupStateChecks(),
				func(*terraform.State) error { return f.checkDelayedOrder() },
			)},
			{Config: config, PlanOnly: true},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), lookupStateChecks())},
		},
	})
	f.assertMutations(t, 1, 0, 1)
}

func TestTerraformExternalIDLookupKnownInputsAndExactIsolation(t *testing.T) {
	terraformExecutable(t)
	f := newLookupFixture(t)
	otherApp := lookupResource()
	otherApp["id"], otherApp["appInstanceId"] = "other-app-group", "another-app"
	otherType := lookupResource()
	otherType["id"], otherType["resourceType"] = "other-type-resource", "user"
	otherExternalID := lookupResource()
	otherExternalID["id"], otherExternalID["externalId"] = "other-external-resource", strings.ToUpper(lookupExternalID)
	f.resourcePages = [][]map[string]any{{otherApp, otherType, otherExternalID}, {lookupResource()}}
	otherParent := lookupMember()
	otherParent["id"], otherParent["resourceId"] = "other-parent-member", "another-resource"
	otherName := lookupMember()
	otherName["id"], otherName["name"] = "lowercase-member", "member"
	f.memberPages = [][]map[string]any{{otherParent, otherName}, {lookupMember()}}
	config := f.config(false, false, true, "AWS administrator")
	checks := emptyPlans()
	checks.PreApply = []plancheck.PlanCheck{lookupReadPlanCheck{fixture: f}}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, ConfigPlanChecks: checks, Check: lookupStateChecks()},
			{Config: config, PlanOnly: true},
		},
	})
	f.assertMutations(t, 1, 0, 1)
}

func TestTerraformExternalIDLookupFailuresBlockCreate(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct {
		name      string
		configure func(*lookupFixture)
		errorText string
	}{
		{"resource_absent", func(f *lookupFixture) { f.resourceAbsences = -1 }, `(?i)(no.*match|not found|no.*found)`},
		{"member_absent", func(f *lookupFixture) { f.memberAbsences = -1 }, `(?i)(no.*match|not found|no.*found)`},
		{"resource_ambiguous_across_pages", func(f *lookupFixture) {
			another := lookupResource()
			another["id"], another["resourceType"] = "same-external-id-other-type", "user"
			f.resourcePages = [][]map[string]any{{lookupResource()}, {another}}
		}, `(?i)(ambiguous|multiple|more than one)`},
		{"member_ambiguous_across_pages", func(f *lookupFixture) {
			another := lookupMember()
			another["id"] = "second-member"
			f.memberPages = [][]map[string]any{{lookupMember()}, {another}}
		}, `(?i)(ambiguous|multiple|more than one)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLookupFixture(t)
			tc.configure(f)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
				Steps: []resource.TestStep{{Config: f.config(false, false, false, "AWS administrator"), ExpectError: regexp.MustCompile(tc.errorText)}},
			})
			f.assertMutations(t, 0, 0, 0)
			f.mu.Lock()
			defer f.mu.Unlock()
			if strings.HasSuffix(tc.name, "absent") {
				if f.resourceReads != 1 || tc.name == "member_absent" && f.memberReads != 1 || tc.name == "resource_absent" && f.memberReads != 0 {
					t.Fatalf("absence without a timeout polled or advanced the dependency: resource=%d member=%d", f.resourceReads, f.memberReads)
				}
			}
		})
	}
}

func TestTerraformExternalIDLookupRefreshFailureBlocksUpdate(t *testing.T) {
	terraformExecutable(t)
	f := newLookupFixture(t)
	initial := f.config(false, false, false, "AWS administrator")
	changed := f.config(false, false, false, "Changed role")
	var managedID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, Check: captureRoleID(&managedID), ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() { f.setMemberAbsent(true) }, Config: changed, ExpectError: regexp.MustCompile(`(?i)(no.*match|not found|no.*found)`)},
			{PreConfig: func() { f.setMemberAbsent(false) }, Config: initial,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            checkRoleID(&managedID)},
		},
	})
	f.assertMutations(t, 1, 0, 1)
}

func TestTerraformExternalIDLookupFullReadParity(t *testing.T) {
	terraformExecutable(t)
	f := newLookupFixture(t)
	config := f.config(false, false, false, "AWS administrator") + fmt.Sprintf(`
data "serval_app_resource" "group_by_id" { id = %q }
data "serval_app_resource_role" "member_by_id" { id = %q }
`, lookupResourceID, lookupMemberID)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{{Config: config, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			lookupStateChecks(),
			checkDataSourceParity(lookupResourceAddress, "data.serval_app_resource.group_by_id"),
			checkDataSourceParity(lookupMemberAddress, "data.serval_app_resource_role.member_by_id"),
		)}},
	})
	f.assertMutations(t, 1, 0, 1)
}

func TestTerraformExternalIDLookupChangedFinalReadBlocksCreate(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct {
		name      string
		configure func(*lookupFixture)
	}{
		{"resource_external_id_changed", func(f *lookupFixture) {
			f.resourceDetails = map[string]any{"externalId": "changed-after-search"}
		}},
		{"role_name_changed", func(f *lookupFixture) {
			f.memberDetails = map[string]any{"name": "Changed after list"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLookupFixture(t)
			tc.configure(f)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
				Steps: []resource.TestStep{{Config: f.config(false, false, false, "AWS administrator"),
					ExpectError: regexp.MustCompile(`(?i)(input changed|did not preserve|selector|lookup)`)}},
			})
			f.assertMutations(t, 0, 0, 0)
		})
	}
}

// A prior state's computed id and selectors must never choose the next read route.
func TestTerraformExternalIDLookupRouteChanges(t *testing.T) {
	terraformExecutable(t)
	f := newLookupFixture(t)
	selectorConfig := f.config(false, false, false, "AWS administrator")
	idConfig := f.managedRoleConfig("AWS administrator") + fmt.Sprintf(`
data "serval_app_resource" "group" { id = %q }
data "serval_app_resource_role" "member" { id = %q }
`, lookupResourceID, lookupMemberID)
	var managedID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: selectorConfig, ConfigPlanChecks: emptyPlans(), Check: captureRoleID(&managedID)},
			{PreConfig: f.resetReadCounts, Config: idConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					lookupReadPlanCheck{fixture: f, direct: true}, plancheck.ExpectEmptyPlan(),
				}}, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), lookupStateChecks())},
			{PreConfig: f.resetReadCounts, Config: selectorConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					lookupReadPlanCheck{fixture: f}, plancheck.ExpectEmptyPlan(),
				}}, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), lookupStateChecks())},
		},
	})
	f.assertMutations(t, 1, 0, 1)
}

func TestTerraformExternalIDLookupInvalidInputCombinations(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct{ name, source, inputs string }{
		{"resource_empty", "app_resource", ""},
		{"resource_app_only", "app_resource", `app_instance_id = "app"`},
		{"resource_external_only", "app_resource", `external_id = "external"`},
		{"resource_type_only", "app_resource", `resource_type = "group"`},
		{"resource_id_and_app", "app_resource", "id = \"resource\"\napp_instance_id = \"app\""},
		{"resource_id_and_external", "app_resource", "id = \"resource\"\nexternal_id = \"external\""},
		{"resource_id_and_type", "app_resource", "id = \"resource\"\nresource_type = \"group\""},
		{"resource_both_routes", "app_resource", "id = \"resource\"\napp_instance_id = \"app\"\nexternal_id = \"external\""},
		{"role_empty", "app_resource_role", ""},
		{"role_resource_only", "app_resource_role", `resource_id = "resource"`},
		{"role_name_only", "app_resource_role", `name = "Member"`},
		{"role_id_and_resource", "app_resource_role", "id = \"role\"\nresource_id = \"resource\""},
		{"role_id_and_name", "app_resource_role", "id = \"role\"\nname = \"Member\""},
		{"role_both_routes", "app_resource_role", "id = \"role\"\nresource_id = \"resource\"\nname = \"Member\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLookupFixture(t)
			config := providerConfig(f.server.URL, false) + fmt.Sprintf("data %q \"invalid\" {\n%s\n}\n", "serval_"+tc.source, tc.inputs)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(lookup|exactly|conflict|required|together|combination)`)}},
			})
			f.assertMutations(t, 0, 0, 0)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.requests != 0 {
				t.Fatal("invalid lookup inputs reached the API")
			}
		})
	}
}

func checkDataSourceParity(selectorAddress, idAddress string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		selector, direct := state.RootModule().Resources[selectorAddress], state.RootModule().Resources[idAddress]
		if selector == nil || direct == nil || selector.Primary == nil || direct.Primary == nil {
			return fmt.Errorf("missing state for %s or %s", selectorAddress, idAddress)
		}
		if selector.Primary.ID != direct.Primary.ID || !reflect.DeepEqual(selector.Primary.Attributes, direct.Primary.Attributes) {
			return fmt.Errorf("selector and ID reads returned different attributes for %s", selectorAddress)
		}
		return nil
	}
}

func lookupStateChecks() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(lookupResourceAddress, "id", lookupResourceID),
		resource.TestCheckResourceAttr(lookupResourceAddress, "external_id", lookupExternalID),
		resource.TestCheckResourceAttr(lookupResourceAddress, "app_instance_id", lookupAppID),
		resource.TestCheckResourceAttr(lookupResourceAddress, "resource_type", "group"),
		resource.TestCheckResourceAttr(lookupResourceAddress, "is_ingested", "true"),
		resource.TestCheckResourceAttr(lookupResourceAddress, "description", "Full resource description"),
		resource.TestCheckResourceAttr(lookupResourceAddress, "owners.#", "1"),
		resource.TestCheckResourceAttr(lookupResourceAddress, "owners.0.target_id", "resource-owner"),
		resource.TestCheckResourceAttr(lookupMemberAddress, "id", lookupMemberID),
		resource.TestCheckResourceAttr(lookupMemberAddress, "resource_id", lookupResourceID),
		resource.TestCheckResourceAttr(lookupMemberAddress, "name", "Member"),
		resource.TestCheckResourceAttr(lookupMemberAddress, "is_ingested", "true"),
		resource.TestCheckResourceAttr(lookupMemberAddress, "description", "Full Member description"),
		resource.TestCheckResourceAttr(lookupMemberAddress, "owners.#", "1"),
		resource.TestCheckTypeSetElemNestedAttrs(lookupMemberAddress, "owners.*", map[string]string{"target_id": "member-owner"}),
		resource.TestCheckResourceAttr(roleAddress, "resource_id", "aws-resource"),
		resource.TestCheckResourceAttr(roleAddress, "requests_enabled", "true"),
		resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", lookupMemberID),
	)
}

type lookupReadPlanCheck struct {
	fixture  *lookupFixture
	deferred bool
	direct   bool
}

func (c lookupReadPlanCheck) CheckPlan(_ context.Context, _ plancheck.CheckPlanRequest, response *plancheck.CheckPlanResponse) {
	c.fixture.mu.Lock()
	defer c.fixture.mu.Unlock()
	resources, members := c.fixture.resourceReads, c.fixture.memberReads
	resourceGets, memberGets := c.fixture.resourceGets, c.fixture.memberGets
	if c.deferred && (resources+members+resourceGets+memberGets != 0) {
		response.Error = fmt.Errorf("unknown upstream ID caused HTTP reads before apply: resources=%d members=%d resource GETs=%d member GETs=%d", resources, members, resourceGets, memberGets)
	}
	if !c.deferred && (resourceGets == 0 || memberGets == 0 || !c.direct && (resources == 0 || members == 0)) {
		response.Error = fmt.Errorf("known lookup inputs were not fully read during plan: resources=%d members=%d resource GETs=%d member GETs=%d", resources, members, resourceGets, memberGets)
	}
	if c.direct && (resources != 0 || members != 0) {
		response.Error = fmt.Errorf("ID-only configuration searched using prior computed selectors: resources=%d members=%d", resources, members)
	}
}

type lookupFixture struct {
	mu                               sync.Mutex
	server                           *httptest.Server
	roles                            *roleFixture
	resourcePages, memberPages       [][]map[string]any
	resourceDetails, memberDetails   map[string]any
	resourceAbsences, memberAbsences int
	resourceReads, memberReads       int
	resourceGets, memberGets         int
	requests                         int
	resourceFound, memberFound       bool
	events, unexpected               []string
}

func newLookupFixture(t *testing.T) *lookupFixture {
	t.Helper()
	f := &lookupFixture{
		roles: newRoleFixture(t), resourcePages: [][]map[string]any{{lookupResource()}},
		memberPages: [][]map[string]any{{lookupMember()}},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func lookupResource() map[string]any {
	return map[string]any{"id": lookupResourceID, "appInstanceId": lookupAppID, "externalId": lookupExternalID,
		"name": "AWS admin group", "resourceType": "group", "isIngested": true}
}

func lookupMember() map[string]any {
	return map[string]any{"id": lookupMemberID, "resourceId": lookupResourceID, "name": "Member", "isIngested": true,
		"provisioningMethod": map[string]any{"builtinWorkflow": map[string]any{}}}
}

func (f *lookupFixture) config(upstream, wait, resourceType bool, roleName string) string {
	externalID := strconv.Quote(lookupExternalID)
	upstreamConfig := ""
	if upstream {
		upstreamConfig = fmt.Sprintf("resource \"terraform_data\" \"upstream\" { input = %q }\n", lookupExternalID)
		externalID = "terraform_data.upstream.output"
	}
	timeout := ""
	if wait {
		timeout = `timeouts { read = "1m" }`
	}
	typeConfig := ""
	if resourceType {
		typeConfig = `resource_type = "group"`
	}
	return f.managedRoleConfig(roleName) + upstreamConfig + fmt.Sprintf(`
data "serval_app_resource" "group" {
  app_instance_id = %q
  external_id = %s
  %s
  %s
}
data "serval_app_resource_role" "member" {
  resource_id = data.serval_app_resource.group.id
  name = "Member"
  %s
}
`, lookupAppID, externalID, typeConfig, timeout, timeout)
}

func (f *lookupFixture) managedRoleConfig(name string) string {
	return roleConfig(f.server.URL, "aws-resource", name,
		`linked_roles = { linked_role_ids = [data.serval_app_resource_role.member.id] }`,
		"  access_policy_id = \"role-policy\"\n  requests_enabled = true\n")
}

func (f *lookupFixture) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests++
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer test-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/v2/app-resources/search" {
		f.handleResourceSearch(w, r)
		return
	}
	if r.URL.Path == "/v2/app-resource-roles" && r.Method == http.MethodGet {
		f.handleMemberList(w, r)
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/v2/app-resources/"+lookupResourceID || r.URL.Path == "/v2/app-resource-roles/"+lookupMemberID) {
		f.handleFullRead(w, r)
		return
	}
	f.mu.Lock()
	if r.Method != http.MethodGet {
		allowed := r.Method == http.MethodPost && r.URL.Path == "/v2/app-resource-roles" ||
			(r.Method == http.MethodPut || r.Method == http.MethodDelete) && strings.HasPrefix(r.URL.Path, "/v2/app-resource-roles/role-")
		if !allowed || r.Method != http.MethodDelete && !f.memberFound {
			f.unexpected = append(f.unexpected, fmt.Sprintf("unexpected mutation %s %s", r.Method, r.URL.Path))
			f.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.events = append(f.events, "managed:"+r.Method)
	}
	f.mu.Unlock()
	f.roles.handle(w, r)
}

func (f *lookupFixture) handleFullRead(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var record map[string]any
	var owner, subjectType string
	if r.URL.Path == "/v2/app-resources/"+lookupResourceID {
		f.resourceGets++
		f.resourceFound = true
		f.events = append(f.events, "resource:GET")
		record = lookupResource()
		record["description"], record["scopedId"] = "Full resource description", "ar_fixturegroup"
		for name, value := range f.resourceDetails {
			record[name] = value
		}
		owner, subjectType = "resource-owner", "ACCESS_RELATIONSHIP_SUBJECT_TYPE_RESOURCE"
	} else {
		f.memberGets++
		if r.URL.Query().Get("includeDeleted") != "false" {
			f.unexpected = append(f.unexpected, "full role read must exclude deleted roles")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.memberFound = true
		f.events = append(f.events, "member:GET")
		record = lookupMember()
		record["description"], record["scopedId"] = "Full Member description", "role_fixturemember"
		record["accessPolicyId"], record["requestsEnabled"] = "source-policy", false
		record["externalId"], record["externalData"] = "member-external", `{"source":"sync"}`
		for name, value := range f.memberDetails {
			record[name] = value
		}
		owner, subjectType = "member-owner", "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT"
	}
	owners := []map[string]any{{"id": owner + "-relationship", "subjectId": record["id"], "subjectType": subjectType,
		"targetId": owner, "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER", "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER",
		"createdAt": "2026-01-01T00:00:00Z"}}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": record, "owners": owners})
}

func (f *lookupFixture) handleResourceSearch(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resourceReads++
	var body struct {
		AppInstanceIDs []string `json:"appInstanceIds"`
		ExternalIDs    []string `json:"externalIds"`
		PageSize       int      `json:"pageSize"`
		PageToken      string   `json:"pageToken"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if r.Method != http.MethodPost || decoder.Decode(&body) != nil || len(r.URL.Query()) != 0 ||
		!reflect.DeepEqual(body.AppInstanceIDs, []string{lookupAppID}) || !reflect.DeepEqual(body.ExternalIDs, []string{lookupExternalID}) || body.PageSize <= 0 {
		f.unexpected = append(f.unexpected, "resource search lost its scoped singleton body or body pagination")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.resourceAbsences != 0 {
		if f.resourceAbsences > 0 {
			f.resourceAbsences--
		}
		f.events = append(f.events, "resource:empty")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		return
	}
	f.resourceFound = true
	f.events = append(f.events, "resource:found")
	f.writePage(w, f.resourcePages, "resource", body.PageToken)
}

func (f *lookupFixture) handleMemberList(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memberReads++
	pageSize, err := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if !f.resourceFound || r.URL.Query().Get("resourceId") != lookupResourceID || err != nil || pageSize <= 0 {
		f.unexpected = append(f.unexpected, "role list lost its resolved resource scope or query pagination")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.memberAbsences != 0 {
		if f.memberAbsences > 0 {
			f.memberAbsences--
		}
		f.events = append(f.events, "member:empty")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		return
	}
	f.memberFound = true
	f.events = append(f.events, "member:found")
	f.writePage(w, f.memberPages, "member", r.URL.Query().Get("pageToken"))
}

func (f *lookupFixture) writePage(w http.ResponseWriter, pages [][]map[string]any, kind, token string) {
	page := 0
	if token != "" {
		page = -1
		for i := 1; i < len(pages); i++ {
			if token == lookupPageToken(kind, i) {
				page = i
				break
			}
		}
	}
	if page < 0 || page >= len(pages) {
		f.unexpected = append(f.unexpected, "incorrectly encoded "+kind+" cursor")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	response := map[string]any{"data": pages[page]}
	if page+1 < len(pages) {
		response["nextPageToken"] = lookupPageToken(kind, page+1)
	}
	_ = json.NewEncoder(w).Encode(response)
}

func lookupPageToken(kind string, page int) string {
	return fmt.Sprintf("%s-page-%d /?+=雪", kind, page)
}

func (f *lookupFixture) checkDelayedOrder() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	expected := []string{"resource:empty", "resource:found", "resource:GET", "member:empty", "member:found", "member:GET", "managed:POST"}
	if len(f.events) < len(expected) || !slices.Equal(f.events[:len(expected)], expected) {
		return fmt.Errorf("delayed sync dependency order: got %v, expected prefix %v", f.events, expected)
	}
	return nil
}

func (f *lookupFixture) checkDestroyed(state *terraform.State) error {
	if err := f.roles.checkDestroyed(state); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.unexpected) != 0 {
		return fmt.Errorf("lookup API contract failed: %v", f.unexpected)
	}
	return nil
}

func (f *lookupFixture) assertMutations(t *testing.T, creates, updates, deletes int) {
	t.Helper()
	f.roles.mu.Lock()
	defer f.roles.mu.Unlock()
	if f.roles.creates != creates || f.roles.updates != updates || f.roles.deletes != deletes {
		t.Fatalf("unexpected managed mutations: creates=%d updates=%d deletes=%d", f.roles.creates, f.roles.updates, f.roles.deletes)
	}
	for _, body := range f.roles.createBodies {
		if body["resourceId"] != "aws-resource" {
			t.Fatalf("Terraform adopted a synced resource: %v", body)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.unexpected) != 0 {
		t.Fatalf("lookup API contract failed: %v", f.unexpected)
	}
}

func (f *lookupFixture) setMemberAbsent(absent bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memberAbsences = 0
	if absent {
		f.memberAbsences = -1
	}
}

func (f *lookupFixture) resetReadCounts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resourceReads, f.memberReads, f.resourceGets, f.memberGets = 0, 0, 0, 0
}

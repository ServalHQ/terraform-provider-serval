package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const relationshipAddress = "serval_access_relationship.test"

func TestTerraformAccessRelationshipLifecycle(t *testing.T) {
	terraformExecutable(t)
	f := newRelationshipFixture(t)
	initial := relationshipConfig(f.server.URL, "APP_INSTANCE", "app-1", "USER", "user-1")
	updated := relationshipConfig(f.server.URL, "APP_INSTANCE", "app-1", "GROUP", "group-1")
	replaced := relationshipConfig(f.server.URL, "RESOURCE", "resource-1", "GROUP", "group-1")
	var id string
	capture := func(s *terraform.State) error {
		id = s.RootModule().Resources[relationshipAddress].Primary.ID
		return nil
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.ComposeTestCheckFunc(capture,
				resource.TestCheckResourceAttr("data.serval_access_relationship.test", "target_id", "user-1"),
				resource.TestCheckResourceAttr("data.serval_access_relationships.test", "items.#", "1"),
			), ConfigPlanChecks: emptyPlans()},
			{ResourceName: relationshipAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: relationshipAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: initial, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
			{Config: updated, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(relationshipAddress, "target_type", "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP"),
				func(s *terraform.State) error {
					if s.RootModule().Resources[relationshipAddress].Primary.ID != id {
						return fmt.Errorf("target update replaced relationship")
					}
					return nil
				}), ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() { f.mu.Lock(); defer f.mu.Unlock(); f.rows[id]["targetId"] = "external-edit" }, Config: updated,
				ConfigPlanChecks: relationshipAction(plancheck.ResourceActionUpdate)},
			{Config: replaced, Check: capture, ConfigPlanChecks: relationshipAction(plancheck.ResourceActionReplace)},
			{PreConfig: func() { f.mu.Lock(); defer f.mu.Unlock(); delete(f.rows, id) }, Config: replaced,
				Check: capture, ConfigPlanChecks: relationshipAction(plancheck.ResourceActionCreate)},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updates != 2 || f.creates != 3 {
		t.Fatalf("unexpected mutations: creates=%d updates=%d", f.creates, f.updates)
	}
}

func TestTerraformAccessRelationshipValidation(t *testing.T) {
	terraformExecutable(t)
	for _, invalid := range []struct{ field, value string }{
		{"relationship_type", "ACCESS_RELATIONSHIP_TYPE_UNSPECIFIED"},
		{"target_type", "ACCESS_RELATIONSHIP_TARGET_TYPE_UNSPECIFIED"},
		{"subject_type", "ACCESS_RELATIONSHIP_SUBJECT_TYPE_UNSPECIFIED"},
	} {
		t.Run(invalid.field, func(t *testing.T) {
			f := newRelationshipFixture(t)
			config := relationshipConfig(f.server.URL, "APP_INSTANCE", "app-1", "USER", "user-1")
			config = regexp.MustCompile(invalid.field+` = "[^"]+"`).ReplaceAllString(config, fmt.Sprintf("%s = %q", invalid.field, invalid.value))
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), Steps: []resource.TestStep{
				{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Value.*must be one of`)},
			}})
			if f.creates != 0 || f.updates != 0 {
				t.Fatal("invalid enum caused a mutation")
			}
		})
	}
}

func relationshipAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(relationshipAddress, action)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

func relationshipConfig(base, subjectType, subjectID, targetType, targetID string) string {
	return providerConfig(base, false) + fmt.Sprintf(`
resource "serval_access_relationship" "test" {
  subject_type = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_%s"
  subject_id = %q
  relationship_type = "ACCESS_RELATIONSHIP_TYPE_OWNER"
  target_type = "ACCESS_RELATIONSHIP_TARGET_TYPE_%s"
  target_id = %q
}
data "serval_access_relationship" "test" { id = serval_access_relationship.test.id }
data "serval_access_relationships" "test" {
  subject_type = serval_access_relationship.test.subject_type
  subject_id = serval_access_relationship.test.subject_id
  target_type = serval_access_relationship.test.target_type
  target_id = serval_access_relationship.test.target_id
  relationship_type = serval_access_relationship.test.relationship_type
  depends_on = [serval_access_relationship.test]
}
`, subjectType, subjectID, targetType, targetID)
}

type relationshipFixture struct {
	mu               sync.Mutex
	server           *httptest.Server
	rows             map[string]map[string]string
	creates, updates int
}

func newRelationshipFixture(t *testing.T) *relationshipFixture {
	f := &relationshipFixture{rows: map[string]map[string]string{
		"unmanaged": {"id": "unmanaged", "subjectType": "ACCESS_RELATIONSHIP_SUBJECT_TYPE_APP_INSTANCE", "subjectId": "app-1", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER", "targetId": "other-user", "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER", "createdAt": "2026-01-01T00:00:00Z"},
	}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		const path = "/v2/access-relationships"
		if r.URL.Path != path && !strings.HasPrefix(r.URL.Path, path+"/") {
			http.NotFound(w, r)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, path+"/")
		if r.URL.Path == path && r.Method == http.MethodGet {
			items := []map[string]string{}
			for _, row := range f.rows {
				match := true
				for _, field := range []string{"subjectType", "subjectId", "relationshipType", "targetType", "targetId"} {
					if filter := r.URL.Query().Get(field); filter != "" && row[field] != filter {
						match = false
					}
				}
				if match {
					items = append(items, row)
				}
			}
			sort.Slice(items, func(i, j int) bool { return items[i]["id"] > items[j]["id"] })
			if r.URL.Query().Get("pageSize") != "1000" {
				t.Errorf("missing page size")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			body := map[string]string{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			for _, field := range []string{"relationshipType", "targetType", "targetId"} {
				if body[field] == "" {
					t.Errorf("missing complete update field %s", field)
				}
			}
			if r.Method == http.MethodPost {
				f.creates++
				id = fmt.Sprintf("relationship-%d", f.creates)
				body["id"] = id
				body["createdAt"] = "2026-01-01T00:00:00Z"
				f.rows[id] = body
			} else {
				if f.rows[id] == nil {
					http.NotFound(w, r)
					return
				}
				if _, ok := body["subjectId"]; ok {
					t.Error("immutable subject sent in update")
				}
				for key, value := range body {
					f.rows[id][key] = value
				}
				f.updates++
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": f.rows[id]})
			return
		}
		row := f.rows[id]
		if row == nil {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"data": row})
		case http.MethodDelete:
			delete(f.rows, id)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *relationshipFixture) checkDestroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rows) != 1 || f.rows["unmanaged"]["targetId"] != "other-user" {
		return fmt.Errorf("destroy did not preserve only the unrelated owner: %#v", f.rows)
	}
	return nil
}

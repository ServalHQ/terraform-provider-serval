package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLiveDraftLifecycle(t *testing.T) {
	client, workspace := liveFileResourceClient(t)
	prefix := fmt.Sprintf("Terraform draft acceptance %d", time.Now().UnixNano())
	initialRevision, updatedRevision, finalRevision := prefix+" initial", prefix+" updated", prefix+" unpublished update"
	unpublished, published := false, true
	configuration := func(revision string, publish *bool) string {
		config := "terraform {\n required_providers {\n  serval = { source = \"ServalHQ/serval\" }\n }\n}\nprovider \"serval\" {}\n"
		for _, kind := range draftKinds {
			config += draftResourceConfig(kind, workspace, revision, publish)
		}
		return config
	}
	initial := configuration(initialRevision, &unpublished)
	updated := configuration(updatedRevision, &unpublished)
	publish := configuration(updatedRevision, &published)
	laterDraft := configuration(finalRevision, &unpublished)
	ids := map[string]string{}
	check := func(revision string, publish bool, ordinary, deployed string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(draftStateCheck(ids, revision, publish), func(*terraform.State) error {
			for _, kind := range draftKinds {
				object, err := readLiveDraftObject(client, kind, ids[kind.name])
				if err != nil {
					return fmt.Errorf("read %s: %w", kind.name, err)
				}
				if object.Data["id"] != ids[kind.name] || object.Data["teamId"] != workspace {
					return fmt.Errorf("%s identity or workspace changed", kind.name)
				}
				if ordinary != "" && object.Data["content"] != draftContent(kind, ordinary) {
					return fmt.Errorf("%s ordinary read does not return the saved draft", kind.name)
				}
				if deployed == "" {
					if object.PublishedConfiguration.Data != nil || object.Data["isPublished"] != false {
						return fmt.Errorf("%s draft-only write created a publication", kind.name)
					}
				} else if object.PublishedConfiguration.Data == nil || object.PublishedConfiguration.Data["content"] != draftContent(kind, deployed) || object.Data["isPublished"] != true {
					return fmt.Errorf("%s published snapshot does not match the expected publication", kind.name)
				}
			}
			return nil
		})
	}
	editDrafts := func() {
		for _, kind := range draftKinds {
			body, err := json.Marshal(map[string]any{"name": draftName(kind, prefix+" UI edit"), "description": prefix + " UI draft description", "content": draftContent(kind, prefix+" UI edit"), "isPublished": false})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			var response *http.Response
			switch kind.resource {
			case "workflow":
				response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateWorkflowWithBody(ctx, ids[kind.name], "application/json", bytes.NewReader(body))
			case "form":
				response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateFormWithBody(ctx, ids[kind.name], "application/json", bytes.NewReader(body))
			case "skill":
				response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateSkillWithBody(ctx, ids[kind.name], "application/json", bytes.NewReader(body))
			}
			checkLiveMutation(t, response, err)
			cancel()
		}
	}
	steps := []resource.TestStep{
		{Config: initial, Check: check(initialRevision, false, initialRevision, ""), ConfigPlanChecks: emptyPlans()},
		{Config: updated, Check: check(updatedRevision, false, updatedRevision, ""), ConfigPlanChecks: draftUpdatePlans()},
	}
	steps = append(steps, liveDraftImportSteps(t, client, ids, false)...)
	steps = append(steps,
		resource.TestStep{PreConfig: editDrafts, Config: updated, Check: check(updatedRevision, false, updatedRevision, ""), ConfigPlanChecks: draftUpdatePlans()},
		resource.TestStep{Config: publish, Check: check(updatedRevision, true, updatedRevision, updatedRevision), ConfigPlanChecks: draftUpdatePlans()},
		resource.TestStep{PreConfig: editDrafts, Config: publish, Check: check(updatedRevision, true, "", updatedRevision), ConfigPlanChecks: draftEmptyPrePlan()},
	)
	steps = append(steps, liveDraftImportSteps(t, client, ids, true)...)
	steps = append(steps, resource.TestStep{Config: laterDraft, Check: check(finalRevision, false, finalRevision, updatedRevision), ConfigPlanChecks: draftUpdatePlans()})
	steps = append(steps, liveDraftImportSteps(t, client, ids, false)...)
	steps = append(steps, resource.TestStep{Config: laterDraft, PlanOnly: true})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(), Steps: steps,
		CheckDestroy: func(*terraform.State) error {
			for _, kind := range draftKinds {
				if ids[kind.name] == "" {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				response, err := getLiveDraftObject(ctx, client, kind, ids[kind.name])
				cancel()
				if err != nil {
					return err
				}
				response.Body.Close()
				if response.StatusCode != http.StatusNotFound {
					return fmt.Errorf("owned %s still exists after destroy (HTTP %d)", kind.name, response.StatusCode)
				}
			}
			return nil
		},
	})
}

func liveFileResourceClient(t *testing.T) (*apiclient.Client, string) {
	t.Helper()
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live draft lifecycle tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	baseURL := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("SERVAL_TEST_BASE_URL must explicitly target an HTTPS dev-cloud deployment")
	}
	workspace := requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID")
	clientConfig := apiclient.Config{BaseURL: baseURL, BearerToken: os.Getenv("SERVAL_TEST_BEARER_TOKEN"), ClientID: os.Getenv("SERVAL_TEST_CLIENT_ID"), ClientSecret: os.Getenv("SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(clientConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", baseURL)
	t.Setenv("SERVAL_BEARER_TOKEN", clientConfig.BearerToken)
	t.Setenv("SERVAL_CLIENT_ID", clientConfig.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", clientConfig.ClientSecret)
	return client, workspace
}

type liveDraftObject struct {
	Data                   map[string]any `json:"data"`
	PublishedConfiguration *struct {
		Data map[string]any `json:"data"`
	} `json:"publishedConfiguration"`
}

func readLiveDraftObject(client *apiclient.Client, kind draftKind, id string) (*liveDraftObject, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	response, err := getLiveDraftObject(ctx, client, kind, id)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := apiclient.CheckResponse(response); err != nil {
		return nil, err
	}
	var object liveDraftObject
	if err := json.NewDecoder(response.Body).Decode(&object); err != nil {
		return nil, err
	}
	if object.Data == nil || object.PublishedConfiguration == nil {
		return nil, fmt.Errorf("live response is missing ordinary data or published view envelope")
	}
	return &object, nil
}

func getLiveDraftObject(ctx context.Context, client *apiclient.Client, kind draftKind, id string) (*http.Response, error) {
	includePublished := true
	switch kind.resource {
	case "workflow":
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetWorkflow(ctx, id, &papi.SvrelayPublicv2PublicAPIServiceV2GetWorkflowParams{IncludePublished: &includePublished})
	case "form":
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetForm(ctx, id, &papi.SvrelayPublicv2PublicAPIServiceV2GetFormParams{IncludePublished: &includePublished})
	case "skill":
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSkill(ctx, id, &papi.SvrelayPublicv2PublicAPIServiceV2GetSkillParams{IncludePublished: &includePublished})
	default:
		return nil, fmt.Errorf("unsupported test kind %q", kind.resource)
	}
}

func liveDraftImportSteps(t *testing.T, client *apiclient.Client, ids map[string]string, publish bool) []resource.TestStep {
	t.Helper()
	steps := make([]resource.TestStep, 0, len(draftKinds))
	for _, kind := range draftKinds {
		var before *liveDraftObject
		steps = append(steps, resource.TestStep{
			PreConfig: func() {
				var err error
				before, err = readLiveDraftObject(client, kind, ids[kind.name])
				if err != nil {
					t.Fatal(err)
				}
			},
			ResourceName: kind.address(), ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: func(*terraform.State) (string, error) {
				id := ids[kind.name]
				if !publish {
					id += "/false"
				}
				return id, nil
			},
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				after, err := readLiveDraftObject(client, kind, ids[kind.name])
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after) {
					return fmt.Errorf("%s import changed its API snapshots", kind.name)
				}
				if len(states) != 1 || states[0].Attributes["publish"] != fmt.Sprint(publish) {
					return fmt.Errorf("%s import lost publication intent", kind.name)
				}
				return nil
			},
		})
	}
	return steps
}

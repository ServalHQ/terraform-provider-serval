package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLiveActivationLifecycle(t *testing.T) {
	client, workspace := liveActivationClient(t)
	prefix := fmt.Sprintf("Terraform activation acceptance %d", time.Now().UnixNano())
	disabled, enabled := true, false
	configuration := func(revision string, disabled *bool) string {
		return activationConfig("terraform {\n required_providers {\n  serval = { source = \"ServalHQ/serval\" }\n }\n}\nprovider \"serval\" {}\n", workspace, prefix+revision, disabled)
	}
	ids := map[string]string{}
	check := func(revision string, active bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(activationStateCheck(ids, prefix+revision, active), func(*terraform.State) error {
			for _, kind := range activationKinds {
				object, err := readLiveActivationObject(client, kind, ids[kind.name])
				if err != nil {
					return err
				}
				if object.Data[kind.apiField()] != kind.value(active) || object.Data["content"] != activationContent(kind, prefix+revision) || object.Data["teamId"] != workspace {
					return fmt.Errorf("%s live activation, workspace or saved content changed unexpectedly", kind.name)
				}
				if object.PublishedConfiguration.Data == nil || object.PublishedConfiguration.Data["content"] != activationContent(kind, prefix+revision) {
					return fmt.Errorf("%s content was not published", kind.name)
				}
			}
			return checkLiveSkillActivationLists(client, workspace, ids, !active)
		})
	}
	steps := []resource.TestStep{
		{Config: configuration(" initial", &disabled), Check: check(" initial", false), ConfigPlanChecks: emptyPlans()},
		{Config: configuration(" edited", &disabled), Check: resource.ComposeTestCheckFunc(check(" edited", false), func(*terraform.State) error {
			return checkDisabledWorkflowRun(client, ids["workflow"])
		}), ConfigPlanChecks: activationUpdatePlans()},
		{Config: configuration(" edited", &enabled), Check: check(" edited", true), ConfigPlanChecks: activationUpdatePlans()},
		{Config: configuration(" edited", &disabled), Check: check(" edited", false), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { setLiveActivation(t, client, ids, false) }, Config: configuration(" edited", &disabled), Check: check(" edited", false), ConfigPlanChecks: activationUpdatePlans()},
		{Config: configuration(" edited", nil), Check: check(" edited", false), ConfigPlanChecks: activationEmptyPrePlan()},
		{Config: configuration(" unmanaged disabled edit", nil), Check: check(" unmanaged disabled edit", false), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { setLiveActivation(t, client, ids, false) }, Config: configuration(" unmanaged disabled edit", nil), Check: check(" unmanaged disabled edit", true), ConfigPlanChecks: activationEmptyPrePlan()},
		{Config: configuration(" unmanaged edit", nil), Check: check(" unmanaged edit", true), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { setLiveActivation(t, client, ids, true) }, Config: configuration(" unmanaged edit", nil), Check: check(" unmanaged edit", false), ConfigPlanChecks: activationEmptyPrePlan()},
	}
	steps = slices.Insert(steps, 1, liveActivationImportSteps(t, client, ids)...)
	steps = append(steps, liveActivationImportSteps(t, client, ids)...)
	steps = append(steps, resource.TestStep{Config: configuration(" unmanaged edit", nil), PlanOnly: true})
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), Steps: steps, CheckDestroy: func(*terraform.State) error {
		for _, kind := range activationKinds {
			if ids[kind.name] == "" {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			response, err := getLiveActivationObject(ctx, client, kind, ids[kind.name])
			cancel()
			if err != nil {
				return err
			}
			response.Body.Close()
			if response.StatusCode != http.StatusNotFound {
				return fmt.Errorf("%s remains after Terraform destroy", kind.name)
			}
		}
		return nil
	}})
}

func checkDisabledWorkflowRun(client *apiclient.Client, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2StartWorkflowRunWithBody(ctx, id, "application/json", strings.NewReader(`{"arguments":"{}"}`))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 400 || response.StatusCode >= 500 || !strings.Contains(strings.ToLower(string(body)), "workflow is disabled") {
		return fmt.Errorf("disabled workflow run was not rejected for its activation state (HTTP %d)", response.StatusCode)
	}
	return nil
}

func checkLiveSkillActivationLists(client *apiclient.Client, workspace string, ids map[string]string, disabled bool) error {
	for _, kind := range activationKinds {
		if kind.resource != "skill" {
			continue
		}
		skillType := papi.SvflowPubapimodelsSkillSkillType(kind.skillType)
		params := papi.SvrelayPublicv2PublicAPIServiceV2ListSkillsParams{TeamId: workspace, SkillType: &skillType}
		for {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2ListSkills(ctx, &params)
			if err != nil {
				cancel()
				return err
			}
			if err = apiclient.CheckResponse(response); err != nil {
				response.Body.Close()
				cancel()
				return err
			}
			var envelope struct {
				Data []struct {
					ID        string `json:"id"`
					Disabled  *bool  `json:"disabled"`
					SkillType string `json:"skillType"`
				} `json:"data"`
				NextPageToken string `json:"nextPageToken"`
			}
			err = json.NewDecoder(response.Body).Decode(&envelope)
			response.Body.Close()
			cancel()
			if err != nil {
				return err
			}
			found := false
			for _, skill := range envelope.Data {
				if skill.ID != ids[kind.name] {
					continue
				}
				found = true
				if skill.Disabled == nil || *skill.Disabled != disabled || skill.SkillType != kind.skillType {
					return fmt.Errorf("%s ListSkills did not reflect the live activation flag", kind.name)
				}
			}
			if found {
				break
			}
			if envelope.NextPageToken == "" || params.PageToken != nil && *params.PageToken == envelope.NextPageToken {
				return fmt.Errorf("%s ListSkills omitted the test-owned skill", kind.name)
			}
			params.PageToken = &envelope.NextPageToken
		}
	}
	return nil
}

func liveActivationImportSteps(t *testing.T, client *apiclient.Client, ids map[string]string) []resource.TestStep {
	t.Helper()
	var steps []resource.TestStep
	for _, kind := range activationKinds {
		var before *liveActivationObject
		steps = append(steps, resource.TestStep{PreConfig: func() {
			var err error
			before, err = readLiveActivationObject(client, kind, ids[kind.name])
			if err != nil {
				t.Fatal(err)
			}
		}, ResourceName: kind.address(), ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(*terraform.State) (string, error) { return ids[kind.name], nil }, ImportStateCheck: func(states []*terraform.InstanceState) error {
			after, err := readLiveActivationObject(client, kind, ids[kind.name])
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(before, after) || len(states) != 1 || states[0].Attributes[kind.field()] != fmt.Sprint(kind.value(false)) {
				return fmt.Errorf("%s import changed snapshots or lost activation", kind.name)
			}
			return nil
		}})
	}
	return steps
}

func setLiveActivation(t *testing.T, client *apiclient.Client, ids map[string]string, disabled bool) {
	t.Helper()
	for _, kind := range activationKinds {
		body, err := json.Marshal(map[string]any{kind.apiField(): kind.value(!disabled)})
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

func liveActivationClient(t *testing.T) (*apiclient.Client, string) {
	t.Helper()
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live activation lifecycle tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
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

type liveActivationObject struct {
	Data                   map[string]any `json:"data"`
	PublishedConfiguration *struct {
		Data map[string]any `json:"data"`
	} `json:"publishedConfiguration"`
}

func readLiveActivationObject(client *apiclient.Client, kind activationKind, id string) (*liveActivationObject, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	response, err := getLiveActivationObject(ctx, client, kind, id)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := apiclient.CheckResponse(response); err != nil {
		return nil, err
	}
	var object liveActivationObject
	if err := json.NewDecoder(response.Body).Decode(&object); err != nil {
		return nil, err
	}
	if object.Data == nil || object.PublishedConfiguration == nil {
		return nil, fmt.Errorf("live response is missing ordinary data or published view envelope")
	}
	return &object, nil
}

func getLiveActivationObject(ctx context.Context, client *apiclient.Client, kind activationKind, id string) (*http.Response, error) {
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

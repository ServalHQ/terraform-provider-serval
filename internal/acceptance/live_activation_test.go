package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

// The public skill-version endpoint currently supports Help Desk skills only.
var publicVersionKinds = []draftKind{draftKinds[0], draftKinds[2]}

func TestAccLiveActivationLifecycle(t *testing.T) {
	client, workspace := liveFileResourceClient(t)
	for _, initiallyPublished := range []bool{false, true} {
		t.Run(fmt.Sprintf("published=%t", initiallyPublished), func(t *testing.T) {
			prefix := fmt.Sprintf("Terraform activation acceptance %d", time.Now().UnixNano())
			disabled, enabled := true, false
			configuration := func(revision string, publish bool, disabled *bool) string {
				return activationConfig("terraform {\n required_providers {\n  serval = { source = \"ServalHQ/serval\" }\n }\n}\nprovider \"serval\" {}\n", workspace, prefix+revision, publish, disabled)
			}
			ids := map[string]string{}
			check := func(revision string, publish, active bool, deployed string) resource.TestCheckFunc {
				return resource.ComposeTestCheckFunc(activationStateCheck(ids, prefix+revision, publish, active), func(*terraform.State) error {
					for _, kind := range activationKinds {
						object, err := readLiveDraftObject(client, kind, ids[kind.name])
						if err != nil {
							return err
						}
						if object.Data["disabled"] != !active || object.Data["content"] != draftContent(kind, prefix+revision) || object.Data["teamId"] != workspace {
							return fmt.Errorf("%s live activation, workspace or draft content changed unexpectedly", kind.name)
						}
						if deployed == "" && object.PublishedConfiguration.Data != nil || deployed != "" && (object.PublishedConfiguration.Data == nil || object.PublishedConfiguration.Data["content"] != draftContent(kind, prefix+deployed)) {
							return fmt.Errorf("%s published content changed unexpectedly", kind.name)
						}
					}
					return checkLiveSkillActivationLists(client, workspace, ids, !active)
				})
			}
			publication := func(revision string) string {
				if initiallyPublished {
					return revision
				}
				return ""
			}
			var beforeDraft map[string][]liveFileVersion
			var beforeDraftEdit map[string][]liveFileVersion
			steps := []resource.TestStep{
				{Config: configuration(" initial", initiallyPublished, &disabled), Check: check(" initial", initiallyPublished, false, publication(" initial")), ConfigPlanChecks: emptyPlans()},
				{Config: configuration(" edited", initiallyPublished, &disabled), Check: check(" edited", initiallyPublished, false, publication(" edited")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: configuration(" edited", initiallyPublished, &enabled), Check: check(" edited", initiallyPublished, true, publication(" edited")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: configuration(" edited", initiallyPublished, &disabled), Check: check(" edited", initiallyPublished, false, publication(" edited")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: configuration(" published", true, &disabled), Check: resource.ComposeTestCheckFunc(check(" published", true, false, " published"), func(*terraform.State) error {
					return checkDisabledWorkflowRun(client, ids["workflow"])
				}), ConfigPlanChecks: activationUpdatePlans()},
				{Config: configuration(" published", true, nil), Check: check(" published", true, false, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { setLiveActivation(t, client, ids, false) }, Config: configuration(" published", true, nil), Check: check(" published", true, true, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { setLiveActivation(t, client, ids, true) }, Config: configuration(" published", true, nil), Check: check(" published", true, false, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() {
					var err error
					beforeDraft, err = readLiveFileVersions(client, ids)
					if err != nil {
						t.Fatal(err)
					}
				}, Config: configuration(" later draft", false, &disabled), Check: resource.ComposeTestCheckFunc(check(" later draft", false, false, " published"), func(*terraform.State) error {
					after, err := readLiveFileVersions(client, ids)
					if err != nil {
						return err
					}
					for _, kind := range publicVersionKinds {
						previous, current := beforeDraft[kind.name], after[kind.name]
						if len(current) <= len(previous) || len(current) == 0 || current[0].IsPublished || !strings.Contains(current[0].Content, prefix+" later draft") {
							return fmt.Errorf("%s draft save did not add a newer unpublished version", kind.name)
						}
						if !reflect.DeepEqual(publishedFileVersions(previous), publishedFileVersions(current)) {
							return fmt.Errorf("%s draft save changed published version identities", kind.name)
						}
						t.Logf("%s publish-to-draft versions: %d -> %d, newest ID changed: %t, published IDs retained", kind.name, len(previous), len(current), len(previous) > 0 && previous[0].ID != current[0].ID)
					}
					return nil
				}), ConfigPlanChecks: activationUpdatePlans()},
				{PreConfig: func() { setLiveActivation(t, client, ids, false) }, Config: configuration(" later draft", false, &disabled), Check: check(" later draft", false, false, " published"), ConfigPlanChecks: activationUpdatePlans()},
				{Config: configuration(" later draft", false, nil), Check: check(" later draft", false, false, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { setLiveActivation(t, client, ids, false) }, Config: configuration(" later draft", false, nil), Check: check(" later draft", false, true, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() {
					var err error
					beforeDraftEdit, err = readLiveFileVersions(client, ids)
					if err != nil {
						t.Fatal(err)
					}
				}, Config: configuration(" unmanaged edit", false, nil), Check: resource.ComposeTestCheckFunc(check(" unmanaged edit", false, true, " published"), func(*terraform.State) error {
					after, err := readLiveFileVersions(client, ids)
					if err != nil {
						return err
					}
					for _, kind := range publicVersionKinds {
						previous, current := beforeDraftEdit[kind.name], after[kind.name]
						if len(previous) == 0 || len(current) == 0 || current[0].IsPublished || !strings.Contains(current[0].Content, prefix+" unmanaged edit") || !reflect.DeepEqual(publishedFileVersions(previous), publishedFileVersions(current)) {
							return fmt.Errorf("%s later draft edit changed the publication or lost the saved draft", kind.name)
						}
						t.Logf("%s subsequent draft edit versions: %d -> %d, latest ID retained: %t", kind.name, len(previous), len(current), previous[0].ID == current[0].ID)
					}
					return nil
				}), ConfigPlanChecks: activationUpdatePlans()},
				{PreConfig: func() { setLiveActivation(t, client, ids, true) }, Config: configuration(" unmanaged edit", false, nil), Check: check(" unmanaged edit", false, false, " published"), ConfigPlanChecks: draftEmptyPrePlan()},
			}
			steps = slices.Insert(steps, 1, liveActivationImportSteps(t, client, ids, initiallyPublished)...)
			steps = append(steps, liveActivationImportSteps(t, client, ids, false)...)
			steps = append(steps, resource.TestStep{Config: configuration(" unmanaged edit", false, nil), PlanOnly: true})
			resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), Steps: steps, CheckDestroy: func(*terraform.State) error {
				for _, kind := range activationKinds {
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
						return fmt.Errorf("%s remains after Terraform destroy", kind.name)
					}
				}
				return nil
			}})
		})
	}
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

func liveActivationImportSteps(t *testing.T, client *apiclient.Client, ids map[string]string, publish bool) []resource.TestStep {
	t.Helper()
	var steps []resource.TestStep
	for _, kind := range activationKinds {
		var before *liveDraftObject
		steps = append(steps, resource.TestStep{PreConfig: func() {
			var err error
			before, err = readLiveDraftObject(client, kind, ids[kind.name])
			if err != nil {
				t.Fatal(err)
			}
		}, ResourceName: kind.address(), ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(*terraform.State) (string, error) { return activationImportID(ids[kind.name], publish), nil }, ImportStateCheck: func(states []*terraform.InstanceState) error {
			after, err := readLiveDraftObject(client, kind, ids[kind.name])
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(before, after) || len(states) != 1 || states[0].Attributes["disabled"] != "true" {
				return fmt.Errorf("%s import changed snapshots or lost activation", kind.name)
			}
			return nil
		}})
	}
	return steps
}

func activationImportID(id string, publish bool) string {
	if !publish {
		return id + "/false"
	}
	return id
}

func setLiveActivation(t *testing.T, client *apiclient.Client, ids map[string]string, disabled bool) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"disabled": disabled})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range activationKinds {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		var response *http.Response
		if kind.resource == "workflow" {
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateWorkflowWithBody(ctx, ids[kind.name], "application/json", bytes.NewReader(body))
		} else {
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateSkillWithBody(ctx, ids[kind.name], "application/json", bytes.NewReader(body))
		}
		checkLiveMutation(t, response, err)
		cancel()
	}
}

type liveFileVersion struct {
	ID          string `json:"id"`
	Content     string `json:"content"`
	IsPublished bool   `json:"isPublished"`
}

func readLiveFileVersions(client *apiclient.Client, ids map[string]string) (map[string][]liveFileVersion, error) {
	versions := make(map[string][]liveFileVersion)
	includeDrafts := true
	for _, kind := range publicVersionKinds {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		var response *http.Response
		var err error
		if kind.resource == "workflow" {
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2ListWorkflowVersions(ctx, ids[kind.name], &papi.SvrelayPublicv2PublicAPIServiceV2ListWorkflowVersionsParams{IncludeUnpublishedDrafts: &includeDrafts})
		} else {
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2ListSkillVersions(ctx, ids[kind.name], &papi.SvrelayPublicv2PublicAPIServiceV2ListSkillVersionsParams{IncludeUnpublishedDrafts: &includeDrafts})
		}
		if err != nil {
			cancel()
			return nil, err
		}
		if err = apiclient.CheckResponse(response); err != nil {
			body, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
			response.Body.Close()
			cancel()
			return nil, fmt.Errorf("list %s versions (%s): %w; response=%s", kind.name, response.Request.URL.Path, err, strings.TrimSpace(string(body)))
		}
		var envelope struct {
			Data          []liveFileVersion `json:"data"`
			NextPageToken string            `json:"nextPageToken"`
		}
		err = json.NewDecoder(response.Body).Decode(&envelope)
		response.Body.Close()
		cancel()
		if err != nil {
			return nil, err
		}
		if envelope.NextPageToken != "" {
			return nil, fmt.Errorf("unexpectedly paginated test-owned version history")
		}
		versions[kind.name] = envelope.Data
	}
	return versions, nil
}

func publishedFileVersions(versions []liveFileVersion) []liveFileVersion {
	var published []liveFileVersion
	for _, version := range versions {
		if version.IsPublished {
			published = append(published, version)
		}
	}
	return published
}

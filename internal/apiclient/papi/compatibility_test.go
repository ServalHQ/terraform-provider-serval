package papi

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"testing"

	"github.com/oapi-codegen/nullable"
)

func TestIntegerStringWireValues(t *testing.T) {
	cases := []struct {
		name string
		wire string
	}{
		{"zero", `0`},
		{"negative_zero", `-0`},
		{"above_float_precision", `9007199254740993`},
		{"negative_above_float_precision", `-9007199254740993`},
		{"maximum_int64", `9223372036854775807`},
		{"minimum_int64", `-9223372036854775808`},
		{"quoted_integer", `"9007199254740993"`},
		{"quoted_maximum", `"9223372036854775807"`},
		{"quoted_minimum", `"-9223372036854775808"`},
		{"decimal", `1.0`},
		{"exponent", `1e3`},
		{"large_exponent", `9.007199254740993e15`},
		{"quoted_decimal", `"1.0"`},
		{"quoted_exponent", `"1e3"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(`{"alertCount":` + tc.wire + `,"matchingAlertCount":` + tc.wire + `}`)
			var group SveventPublicapiAlertGroup
			if err := json.Unmarshal(input, &group); err != nil {
				t.Fatal(err)
			}
			if group.AlertCount == nil {
				t.Fatal("missing optional numeric value")
			}
			nullableValue, err := group.MatchingAlertCount.Get()
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []json.RawMessage{*group.AlertCount, nullableValue} {
				if string(value) != tc.wire {
					t.Errorf("decoded wire value = %s; want %s", value, tc.wire)
				}
			}
			encoded, err := json.Marshal(group)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"alertCount", "matchingAlertCount"} {
				if string(fields[field]) != tc.wire {
					t.Errorf("%s encoded as %s; want %s", field, fields[field], tc.wire)
				}
			}
		})
	}
}

func TestNullableNumericPresence(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		specified bool
		null      bool
	}{
		{"absent", `{}`, false, false},
		{"null", `{"matchingAlertCount":null}`, true, true},
		{"zero", `{"matchingAlertCount":0}`, true, false},
		{"quoted_zero", `{"matchingAlertCount":"0"}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var group SveventPublicapiAlertGroup
			if err := json.Unmarshal([]byte(tc.input), &group); err != nil {
				t.Fatal(err)
			}
			if group.MatchingAlertCount.IsSpecified() != tc.specified || group.MatchingAlertCount.IsNull() != tc.null {
				t.Fatalf("presence = specified:%t null:%t; want specified:%t null:%t",
					group.MatchingAlertCount.IsSpecified(), group.MatchingAlertCount.IsNull(), tc.specified, tc.null)
			}
			encoded, err := json.Marshal(group)
			if err != nil {
				t.Fatal(err)
			}
			assertCompatibilityJSON(t, encoded, tc.input)
		})
	}
}

func TestConstructNumericValuesWithStandardJSON(t *testing.T) {
	encoded, err := json.Marshal(int64(9007199254740993))
	if err != nil {
		t.Fatal(err)
	}
	value := json.RawMessage(encoded)
	group := SveventPublicapiAlertGroup{
		AlertCount:         &value,
		MatchingAlertCount: nullable.NewNullableWithValue(value),
	}
	encoded, err = json.Marshal(group)
	if err != nil {
		t.Fatal(err)
	}
	assertCompatibilityJSON(t, encoded, `{"alertCount":9007199254740993,"matchingAlertCount":9007199254740993}`)
}

func TestNullableStringAndBooleanRequestValues(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"absent", `{}`},
		{"null", `{"name":null,"requestsEnabled":null}`},
		{"empty_and_false", `{"name":"","requestsEnabled":false}`},
		{"values", `{"name":"Example","requestsEnabled":true}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body SvrelayPublicv2PublicAPIServiceV2UpdateAppResourceRoleJSONRequestBody
			if err := json.Unmarshal([]byte(tc.body), &body); err != nil {
				t.Fatal(err)
			}
			request, err := NewSvrelayPublicv2PublicAPIServiceV2UpdateAppResourceRoleRequest("https://example.invalid", "role-id", body)
			if err != nil {
				t.Fatal(err)
			}
			defer request.Body.Close()
			encoded, err := io.ReadAll(request.Body)
			if err != nil {
				t.Fatal(err)
			}
			assertCompatibilityJSON(t, encoded, tc.body)
		})
	}
}

func TestEmptyCollectionsAndObjectsInRequest(t *testing.T) {
	cases := []string{
		`{}`,
		`{"members":{}}`,
		`{"members":{"userIds":[]}}`,
		`{"members":{"userIds":["user-a","user-b"]}}`,
		`{"access":{},"userIds":[]}`,
		`{"access":{"managerTeamIds":[],"managerUserIds":[],"viewerTeamIds":[],"viewerUserIds":[]}}`,
	}
	for _, input := range cases {
		t.Run(input, func(t *testing.T) {
			var body SvrelayPublicv2PublicAPIServiceV2UpdateGroupJSONRequestBody
			if err := json.Unmarshal([]byte(input), &body); err != nil {
				t.Fatal(err)
			}
			request, err := NewSvrelayPublicv2PublicAPIServiceV2UpdateGroupRequest("https://example.invalid", "group-id", body)
			if err != nil {
				t.Fatal(err)
			}
			defer request.Body.Close()
			encoded, err := io.ReadAll(request.Body)
			if err != nil {
				t.Fatal(err)
			}
			assertCompatibilityJSON(t, encoded, input)
		})
	}
}

func TestProtobufDurationWireStrings(t *testing.T) {
	for _, wire := range []string{`"0s"`, `"60s"`, `"3.000000001s"`, `"-1.5s"`, `"315576000000s"`} {
		t.Run(wire, func(t *testing.T) {
			var event SvlogEventsWorkflowWebhookSecretRotatedEvent
			input := `{"gracePeriod":` + wire + `}`
			if err := json.Unmarshal([]byte(input), &event); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			assertCompatibilityJSON(t, encoded, input)
		})
	}
}

func TestUnknownResponseEnumSurvivesDecode(t *testing.T) {
	const input = `{"status":"AUDIT_FUTURE_STATUS"}`
	var group SveventPublicapiAlertGroup
	if err := json.Unmarshal([]byte(input), &group); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(group)
	if err != nil {
		t.Fatal(err)
	}
	assertCompatibilityJSON(t, encoded, input)
}

func TestOneOfFromReplacesPreviousVariant(t *testing.T) {
	const linkedJSON = `{"linkedRoles":{"linkedRoleIds":["role-a","role-b"]}}`
	var method SvflowPubapimodelsRoleProvisioningMethod
	if err := json.Unmarshal([]byte(linkedJSON), &method); err != nil {
		t.Fatal(err)
	}
	linked, err := method.AsSvflowPubapimodelsRoleProvisioningMethodLinkedRoles()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(linked)
	if err != nil {
		t.Fatal(err)
	}
	assertCompatibilityJSON(t, encoded, linkedJSON)

	const customJSON = `{"customWorkflow":{"provisionWorkflowId":"wf-provision","deprovisionWorkflowId":"wf-deprovision"}}`
	var custom SvflowPubapimodelsRoleProvisioningMethodCustomWorkflow
	if err := json.Unmarshal([]byte(customJSON), &custom); err != nil {
		t.Fatal(err)
	}
	if err := method.FromSvflowPubapimodelsRoleProvisioningMethodCustomWorkflow(custom); err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(method)
	if err != nil {
		t.Fatal(err)
	}
	assertCompatibilityJSON(t, encoded, customJSON)

	const emptyLinkedJSON = `{"linkedRoles":{"linkedRoleIds":[]}}`
	if err := json.Unmarshal([]byte(emptyLinkedJSON), &linked); err != nil {
		t.Fatal(err)
	}
	if err := method.FromSvflowPubapimodelsRoleProvisioningMethodLinkedRoles(linked); err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(method)
	if err != nil {
		t.Fatal(err)
	}
	assertCompatibilityJSON(t, encoded, emptyLinkedJSON)
}

func assertCompatibilityJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var decoded [2]any
	for i, input := range [][]byte{got, []byte(want)} {
		decoder := json.NewDecoder(bytes.NewReader(input))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded[i]); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(decoded[0], decoded[1]) {
		t.Errorf("JSON = %s; want %s", got, want)
	}
}

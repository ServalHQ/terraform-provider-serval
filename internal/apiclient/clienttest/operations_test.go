package clienttest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/auth"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
)

type operation struct {
	id, method, path, goName, contentType, authorization string
	parameters                                           []map[string]any
	values                                               map[string]any
	body                                                 any
	responses                                            map[string]any
}

type response struct {
	status      int
	contentType string
	body        []byte
}

type capturedRequest struct {
	request *http.Request
	body    []byte
	err     error
}

func TestGeneratedOperations(t *testing.T) {
	for _, api := range []struct {
		name, spec string
		count      int
		newClient  func(string, *http.Client, string) (any, error)
	}{
		{"papi", "openapi.yaml", 696, func(server string, client *http.Client, authorization string) (any, error) {
			return papi.NewClientWithResponses(server, papi.WithHTTPClient(client), papi.WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
				if authorization != "" {
					request.Header.Set("Authorization", authorization)
				}
				return nil
			}))
		}},
		{"auth", "auth-openapi.yaml", 2, func(server string, client *http.Client, authorization string) (any, error) {
			return auth.NewClientWithResponses(server, auth.WithHTTPClient(client), auth.WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
				if authorization != "" {
					request.Header.Set("Authorization", authorization)
				}
				return nil
			}))
		}},
	} {
		t.Run(api.name, func(t *testing.T) {
			spec := readSpec(t, filepath.Join("../../../spec", api.spec))
			signatures := clientSignatures(t, filepath.Join("..", api.name))
			operations := spec.operations(t)
			if len(operations) != api.count {
				t.Fatalf("operation inventory changed: got %d, expected %d; review and update coverage", len(operations), api.count)
			}
			var reply atomic.Value
			captured := make(chan capturedRequest, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				body, err := io.ReadAll(request.Body)
				captured <- capturedRequest{request, body, err}
				r := reply.Load().(response)
				w.Header().Set("Content-Type", r.contentType)
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(r.status)
				_, _ = w.Write(r.body)
			}))
			defer server.Close()
			jsonResponses, emptyResponses := 0, 0
			for _, op := range operations {
				t.Run(op.id, func(t *testing.T) {
					client, err := api.newClient(server.URL+"/base/", server.Client(), op.authorization)
					if err != nil {
						t.Fatal(err)
					}
					methodName := op.goName + "WithResponse"
					method := reflect.ValueOf(client).MethodByName(methodName)
					if !method.IsValid() {
						t.Fatalf("missing generated method %s", methodName)
					}
					arguments := op.arguments(t, method, signatures[methodName])
					invoke := func(r response, args []reflect.Value, rawBody []byte, expectError bool) reflect.Value {
						t.Helper()
						reply.Store(r)
						result := method.Call(args)
						select {
						case request := <-captured:
							op.checkRequest(t, request, rawBody)
						default:
							t.Fatal("generated method made no HTTP request")
						}
						if expectError {
							if result[1].IsNil() {
								t.Error("malformed JSON response accepted")
							}
							return reflect.Value{}
						}
						if !result[1].IsNil() {
							t.Fatal(result[1].Interface())
						}
						value := result[0].Elem()
						if !bytes.Equal(value.FieldByName("Body").Bytes(), r.body) {
							t.Error("response body changed")
						}
						httpResponse := value.FieldByName("HTTPResponse").Interface().(*http.Response)
						if httpResponse.StatusCode != r.status || httpResponse.Header.Get("Retry-After") != "2" {
							t.Error("response status or headers changed")
						}
						return value
					}
					for _, status := range keys(op.responses) {
						entry := spec.resolve(t, object(op.responses[status]))
						code, err := strconv.Atoi(status)
						if status == "default" {
							code = 599
						} else if err != nil {
							t.Fatalf("unhandled response status %q", status)
						}
						content := object(entry["content"])
						if len(content) == 0 {
							invoke(response{status: code}, arguments, nil, false)
							emptyResponses++
						}
						for _, contentType := range keys(content) {
							if !strings.Contains(contentType, "json") {
								t.Fatalf("unhandled documented response content type %q", contentType)
							}
							body := marshal(t, spec.sample(t, object(object(content[contentType])["schema"]), 0, nil))
							r := response{code, contentType, body}
							value := invoke(r, arguments, nil, false)
							field := "JSON" + strings.ToUpper(status)
							if status == "default" {
								field = "JSONDefault"
							}
							decoded := value.FieldByName(field)
							if !decoded.IsValid() || decoded.IsNil() {
								t.Fatalf("missing decoded response field %s", field)
							}
							assertJSONContains(t, body, marshal(t, decoded.Interface()))
							r.body = []byte(`{"broken":`)
							invoke(r, arguments, nil, true)
							jsonResponses++
						}
					}
					for _, status := range []int{401, 403, 404, 409, 429, 500} {
						invoke(response{status, "application/json", []byte(`{"message":"synthetic-error"}`)}, arguments, nil, false)
					}
					invoke(response{200, "text/plain", []byte("synthetic opaque response")}, arguments, nil, false)
					originalValues := op.values
					op.values = make(map[string]any, len(originalValues))
					for key, value := range originalValues {
						op.values[key] = value
					}
					escapedArguments := append([]reflect.Value{}, arguments...)
					escaped := false
					for i, name := range signatures[methodName] {
						for _, parameter := range op.parameters {
							key := parameter["name"].(string)
							if parameter["in"] == "path" && normalized(key) == normalized(name) && arguments[i+1].Kind() == reflect.String {
								value := "synthetic /?&=+#%é"
								op.values[key] = value
								escapedArguments[i+1] = reflect.ValueOf(value).Convert(arguments[i+1].Type())
								escaped = true
							}
						}
					}
					if escaped {
						invoke(response{200, "text/plain", []byte("synthetic escaped path")}, escapedArguments, nil, false)
					}
					op.values = originalValues
					if op.contentType == "application/json" {
						method = reflect.ValueOf(client).MethodByName(strings.TrimSuffix(op.goName, "WithFormdataBody") + "WithBodyWithResponse")
						if !method.IsValid() {
							t.Fatal("missing generated raw-body method")
						}
						body := []byte(`{"number":9007199254740993,"null":null,"zero":0,"empty":[],"false":false}`)
						rawArgs := append([]reflect.Value{}, arguments[:len(arguments)-1]...)
						rawArgs = append(rawArgs, reflect.ValueOf("application/json"), reflect.ValueOf(bytes.NewReader(body)))
						invoke(response{200, "application/json", []byte(`{}`)}, rawArgs, body, false)
					}
				})
			}
			t.Logf("checked %d operations, %d documented JSON responses, and %d empty responses", len(operations), jsonResponses, emptyResponses)
		})
	}
}

func clientSignatures(t *testing.T, directory string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(directory, "*.gen.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("read generated files in %s: %v", directory, err)
	}
	result := map[string][]string{}
	for _, filename := range files {
		file, err := parser.ParseFile(token.NewFileSet(), filename, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !strings.HasSuffix(fn.Name.Name, "WithResponse") {
				continue
			}
			for _, field := range fn.Type.Params.List {
				for _, name := range field.Names {
					if name.Name != "ctx" && name.Name != "reqEditors" {
						result[fn.Name.Name] = append(result[fn.Name.Name], name.Name)
					}
				}
			}
		}
	}
	return result
}

func (spec document) operations(t *testing.T) []operation {
	t.Helper()
	var result []operation
	for _, path := range keys(object(spec["paths"])) {
		item := object(object(spec["paths"])[path])
		for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"} {
			entry := object(item[method])
			if entry == nil {
				continue
			}
			id, ok := entry["operationId"].(string)
			if !ok {
				t.Fatalf("missing operation ID for %s %s", method, path)
			}
			op := operation{id: id, method: strings.ToUpper(method), path: path, values: map[string]any{}, responses: object(entry["responses"])}
			for _, word := range strings.FieldsFunc(id, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
				op.goName += strings.ToUpper(word[:1]) + word[1:]
			}
			for _, parent := range []map[string]any{item, entry} {
				parameters, _ := parent["parameters"].([]any)
				for _, raw := range parameters {
					parameter := spec.resolve(t, object(raw))
					op.parameters = append(op.parameters, parameter)
					schema := object(parameter["schema"])
					value := spec.sample(t, schema, 0, nil)
					if parameter["in"] == "query" && reflect.DeepEqual(value, "synthetic-value") && spec.resolve(t, schema)["enum"] == nil {
						value = "synthetic +&=/é"
					}
					op.values[parameter["name"].(string)] = value
				}
			}
			content := object(spec.resolve(t, object(entry["requestBody"]))["content"])
			for _, contentType := range keys(content) {
				if contentType != "application/json" && contentType != "application/x-www-form-urlencoded" {
					t.Fatalf("unhandled request content type %q", contentType)
				}
				if op.contentType != "" {
					t.Fatalf("multiple request content types need explicit coverage for %s", id)
				}
				op.contentType = contentType
				op.body = spec.sample(t, object(object(content[contentType])["schema"]), 0, nil)
				if contentType == "application/x-www-form-urlencoded" {
					op.goName += "WithFormdataBody"
				}
			}
			security, exists := entry["security"]
			if !exists {
				security = spec["security"]
			}
			if requirements, ok := security.([]any); ok && len(requirements) > 0 {
				for name := range object(requirements[0]) {
					scheme := object(object(object(spec["components"])["securitySchemes"])[name])
					switch scheme["scheme"] {
					case "basic":
						op.authorization = "Basic c3ludGhldGljOnN5bnRoZXRpYw=="
					case "bearer":
						op.authorization = "Bearer synthetic-token"
					default:
						t.Fatalf("unhandled security requirement %s for %s", name, id)
					}
				}
			}
			result = append(result, op)
		}
	}
	return result
}

func normalized(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, value)
}

func (op operation) arguments(t *testing.T, method reflect.Value, names []string) []reflect.Value {
	t.Helper()
	if len(names) != method.Type().NumIn()-2 {
		t.Fatalf("argument metadata missing for %s: %v", op.id, names)
	}
	result := []reflect.Value{reflect.ValueOf(context.Background())}
	for i, name := range names {
		var value any
		switch name {
		case "body":
			value = op.body
		case "params":
			parameters := map[string]any{}
			for _, parameter := range op.parameters {
				if parameter["in"] != "path" {
					key := parameter["name"].(string)
					parameters[key] = op.values[key]
				}
			}
			value = parameters
		default:
			found := false
			for _, parameter := range op.parameters {
				key := parameter["name"].(string)
				if parameter["in"] == "path" && normalized(key) == normalized(name) {
					value, found = op.values[key], true
				}
			}
			if !found {
				t.Fatalf("unmapped generated argument %q", name)
			}
		}
		argument := reflect.New(method.Type().In(i + 1))
		if number, ok := value.(json.Number); ok && argument.Elem().Kind() == reflect.String {
			value = number.String()
		}
		if err := json.Unmarshal(marshal(t, value), argument.Interface()); err != nil {
			t.Fatalf("decode argument %s: %v", name, err)
		}
		result = append(result, argument.Elem())
	}
	return result
}

func (op operation) checkRequest(t *testing.T, captured capturedRequest, rawBody []byte) {
	t.Helper()
	if captured.err != nil {
		t.Fatal(captured.err)
	}
	request := captured.request
	path := op.path
	for _, parameter := range op.parameters {
		name := parameter["name"].(string)
		value := op.values[name]
		switch parameter["in"] {
		case "path":
			path = strings.ReplaceAll(path, "{"+name+"}", fmt.Sprint(value))
			if strings.Contains(fmt.Sprint(value), "/") && !strings.Contains(request.URL.EscapedPath(), "%2F") {
				t.Error("path parameter slash was not escaped")
			}
		case "query", "header":
			var expected []string
			if values, ok := value.([]any); ok {
				for _, value := range values {
					expected = append(expected, fmt.Sprint(value))
				}
			} else {
				expected = []string{fmt.Sprint(value)}
			}
			actual := request.URL.Query()[name]
			if parameter["in"] == "header" {
				actual = request.Header.Values(name)
			}
			if !reflect.DeepEqual(expected, actual) {
				t.Errorf("%s parameter %s: got %v, want %v", parameter["in"], name, actual, expected)
			}
		}
	}
	if request.Method != op.method || request.URL.Path != "/base"+path {
		t.Errorf("got %s %s, want %s /base%s", request.Method, request.URL.Path, op.method, path)
	}
	if request.URL.Fragment != "" {
		t.Error("path parameter escaped into URL fragment")
	}
	if request.Header.Get("Authorization") != op.authorization {
		t.Error("request editor authentication header changed")
	}
	if rawBody != nil {
		if !bytes.Equal(rawBody, captured.body) {
			t.Error("raw request body changed")
		}
		return
	}
	if op.contentType != "" && request.Header.Get("Content-Type") != op.contentType {
		t.Errorf("request content type %q, want %q", request.Header.Get("Content-Type"), op.contentType)
	}
	switch op.contentType {
	case "application/json":
		assertJSONContains(t, marshal(t, op.body), captured.body)
	case "application/x-www-form-urlencoded":
		actual, err := url.ParseQuery(string(captured.body))
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range object(op.body) {
			if actual.Get(key) != fmt.Sprint(value) {
				t.Errorf("form field %s: got %q, want %v", key, actual.Get(key), value)
			}
		}
	}
}

func assertJSONContains(t *testing.T, expected, actual []byte) {
	t.Helper()
	decode := func(data []byte) any {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	var compare func(any, any, string)
	compare = func(expected, actual any, path string) {
		switch expected := expected.(type) {
		case map[string]any:
			actual, ok := actual.(map[string]any)
			if !ok {
				t.Errorf("%s: expected object, got %T", path, actual)
				return
			}
			for _, key := range keys(expected) {
				value, ok := actual[key]
				if !ok {
					t.Errorf("%s.%s: field disappeared", path, key)
					continue
				}
				compare(expected[key], value, path+"."+key)
			}
		case []any:
			actual, ok := actual.([]any)
			if !ok || len(actual) != len(expected) {
				t.Errorf("%s: array shape changed", path)
				return
			}
			for i := range expected {
				compare(expected[i], actual[i], fmt.Sprintf("%s[%d]", path, i))
			}
		default:
			if !reflect.DeepEqual(expected, actual) {
				t.Errorf("%s: got %v (%T), want %v (%T)", path, actual, actual, expected, expected)
			}
		}
	}
	compare(decode(expected), decode(actual), "body")
}

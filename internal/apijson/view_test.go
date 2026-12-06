package apijson

import (
	"testing"
)

func TestObjectViewDistinguishesAbsentEnvelopeAndEmptyConfiguration(t *testing.T) {
	path := []string{"publication", "data"}
	for _, input := range []string{`{"publication":{}}`, `{"publication":{"data":null}}`} {
		view, err := ObjectView([]byte(input), path, true)
		if err != nil || string(view) != "{}" {
			t.Fatalf("existing empty configuration: %s, %v", view, err)
		}
		if _, err := ObjectView([]byte(input), path, false); err == nil {
			t.Fatal("ordinary read silently accepted an empty configuration")
		}
	}
	for _, input := range []string{`{}`, `{"publication":null}`, `{"publication":[]}`, `{"publication":{"data":[]}}`, `{"publication":{"data":"secret"}}`, `{broken`} {
		if _, err := ObjectView([]byte(input), path, true); err == nil {
			t.Fatalf("invalid view accepted: %s", input)
		}
	}
	view, err := ObjectView([]byte(`{"publication":{"data":{"id":"one"}}}`), path, true)
	if err != nil || string(view) != `{"id":"one"}` {
		t.Fatalf("populated view: %s, %v", view, err)
	}
}

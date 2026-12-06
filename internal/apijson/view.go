package apijson

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func ObjectView(document json.RawMessage, path []string, emptyOnNull bool) (json.RawMessage, error) {
	if emptyOnNull {
		if len(path) == 0 {
			return nil, fmt.Errorf("API response needs a containing object for an empty view")
		}
		parent, found, err := GetPath(document, path[:len(path)-1])
		if err != nil || !found || !isJSONObject(parent) {
			return nil, fmt.Errorf("API response is missing its configured view envelope")
		}
	}
	view, found, err := GetPath(document, path)
	if err != nil {
		return nil, err
	}
	if emptyOnNull && (!found || bytes.Equal(bytes.TrimSpace(view), []byte("null"))) {
		return json.RawMessage("{}"), nil
	}
	if !found {
		return nil, fmt.Errorf("API response is missing its configured object view")
	}
	if !isJSONObject(view) {
		return nil, fmt.Errorf("API response view must be an object")
	}
	return view, nil
}

func isJSONObject(data json.RawMessage) bool {
	var value map[string]json.RawMessage
	return json.Unmarshal(data, &value) == nil && value != nil
}

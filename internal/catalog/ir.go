package catalog

import "encoding/json"

type Catalog struct {
	Version     int                  `json:"version"`
	Spec        string               `json:"spec"`
	Resources   []CompiledResource   `json:"resources"`
	DataSources []CompiledDataSource `json:"data_sources"`
}

type CompiledResource struct {
	Name       string              `json:"name"`
	Identity   Identity            `json:"identity"`
	Scope      Scope               `json:"scope"`
	Export     Export              `json:"export"`
	Attributes []CompiledAttribute `json:"attributes"`
	Operations []CompiledOperation `json:"operations"`
}

type CompiledDataSource struct {
	Name       string              `json:"name"`
	Lookup     Lookup              `json:"lookup"`
	Scope      Scope               `json:"scope"`
	Attributes []CompiledAttribute `json:"attributes"`
	Read       CompiledOperation   `json:"read"`
}

type CompiledAttribute struct {
	Name            string          `json:"name"`
	Mode            string          `json:"mode"`
	RequiresReplace bool            `json:"requires_replace,omitempty"`
	Sensitive       bool            `json:"sensitive,omitempty"`
	Collection      string          `json:"collection,omitempty"`
	Default         json.RawMessage `json:"default,omitempty"`
	Type            *APIType        `json:"type"`
}

type CompiledOperation struct {
	Role                string            `json:"role"`
	OperationID         string            `json:"operation_id"`
	Method              string            `json:"method"`
	Path                string            `json:"path"`
	Inputs              []CompiledInput   `json:"inputs"`
	Response            *CompiledResponse `json:"response,omitempty"`
	RequestBodyRequired bool              `json:"request_body_required,omitempty"`
}

type CompiledInput struct {
	In        string            `json:"in"`
	Name      string            `json:"name,omitempty"`
	Path      []string          `json:"path,omitempty"`
	Attribute string            `json:"attribute,omitempty"`
	Constant  json.RawMessage   `json:"constant,omitempty"`
	Presence  *CompiledPresence `json:"presence,omitempty"`
	Required  bool              `json:"required"`
	Type      *APIType          `json:"type"`
	Ancestors []PathStep        `json:"ancestors,omitempty"`
	Style     string            `json:"style,omitempty"`
	Explode   bool              `json:"explode,omitempty"`
}

type CompiledPresence struct {
	Omitted    string          `json:"omitted"`
	Null       string          `json:"null"`
	Empty      string          `json:"empty"`
	ClearValue json.RawMessage `json:"clear_value,omitempty"`
}

type CompiledResponse struct {
	Status string          `json:"status"`
	Path   []string        `json:"path"`
	Type   *APIType        `json:"type"`
	Fields []CompiledField `json:"fields"`
}

type CompiledField struct {
	Attribute string     `json:"attribute"`
	Path      []string   `json:"path"`
	Type      *APIType   `json:"type"`
	Ancestors []PathStep `json:"ancestors,omitempty"`
}

type PathStep struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Nullable bool   `json:"nullable"`
}

type APIType struct {
	Kind                       string                     `json:"kind"`
	Nullable                   bool                       `json:"nullable,omitempty"`
	Format                     string                     `json:"format,omitempty"`
	ReadOnly                   bool                       `json:"read_only,omitempty"`
	WriteOnly                  bool                       `json:"write_only,omitempty"`
	Enum                       json.RawMessage            `json:"enum,omitempty"`
	Items                      *APIType                   `json:"items,omitempty"`
	Properties                 []Property                 `json:"properties,omitempty"`
	AdditionalProperties       *APIType                   `json:"additional_properties,omitempty"`
	AllowsAdditionalProperties bool                       `json:"allows_additional_properties,omitempty"`
	Constraints                map[string]json.RawMessage `json:"constraints,omitempty"`
}

type Property struct {
	Name     string   `json:"name"`
	Required bool     `json:"required"`
	Type     *APIType `json:"type"`
}

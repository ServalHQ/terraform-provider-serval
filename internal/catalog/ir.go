package catalog

import (
	"encoding/json"

	"github.com/getkin/kin-openapi/openapi3"
)

type Catalog struct {
	Version     int                  `json:"version"`
	Spec        string               `json:"spec"`
	Resources   []CompiledResource   `json:"resources"`
	DataSources []CompiledDataSource `json:"data_sources"`
}

type CompiledResource struct {
	Example       CompiledExample     `json:"example,omitempty"`
	Name          string              `json:"name"`
	SchemaVersion int64               `json:"schema_version,omitempty"`
	StateUpgrades []StateUpgrade      `json:"state_upgrades,omitempty"`
	Identity      Identity            `json:"identity"`
	Attributes    []CompiledAttribute `json:"attributes"`
	Operations    []CompiledOperation `json:"operations"`
	Constraints   []Constraint        `json:"constraints,omitempty"`
}

type CompiledDataSource struct {
	Example     CompiledExample     `json:"example,omitempty"`
	Name        string              `json:"name"`
	Lookup      Lookup              `json:"lookup"`
	Pagination  *Pagination         `json:"pagination,omitempty"`
	Constraints []Constraint        `json:"constraints,omitempty"`
	Attributes  []CompiledAttribute `json:"attributes"`
	Read        CompiledOperation   `json:"read"`
	Resolve     *CompiledOperation  `json:"resolve,omitempty"`
}

type CompiledAttribute struct {
	Reference          *Reference                       `json:"reference,omitempty"`
	Artifact           *Artifact                        `json:"artifact,omitempty"`
	Name               string                           `json:"name"`
	Description        string                           `json:"description,omitempty"`
	PreserveInput      bool                             `json:"preserve_input,omitempty"`
	Mode               string                           `json:"mode"`
	RequiresReplace    bool                             `json:"requires_replace,omitempty"`
	UseStateForUnknown bool                             `json:"use_state_for_unknown,omitempty"`
	Sensitive          bool                             `json:"sensitive,omitempty"`
	Collection         string                           `json:"collection,omitempty"`
	Default            json.RawMessage                  `json:"default,omitempty"`
	AllowedValues      []string                         `json:"allowed_values,omitempty"`
	Minimum            *int64                           `json:"minimum,omitempty"`
	Type               *TerraformType                   `json:"type"`
	Fields             map[string]CompiledFieldOverride `json:"fields,omitempty"`
}

type CompiledFieldOverride struct {
	Reference            *Reference                       `json:"reference,omitempty"`
	Artifact             *Artifact                        `json:"artifact,omitempty"`
	Name                 string                           `json:"name,omitempty"`
	Exclude              bool                             `json:"exclude,omitempty"`
	RequireConfiguration bool                             `json:"require_configuration,omitempty"`
	Mode                 string                           `json:"mode,omitempty"`
	Collection           string                           `json:"collection,omitempty"`
	Default              json.RawMessage                  `json:"default,omitempty"`
	ResponseDefault      bool                             `json:"response_default,omitempty"`
	AllowedValues        []string                         `json:"allowed_values,omitempty"`
	Minimum              *int64                           `json:"minimum,omitempty"`
	Fields               map[string]CompiledFieldOverride `json:"fields,omitempty"`
}

func (f CompiledFieldOverride) TerraformName(apiName string) string {
	if f.Name != "" {
		return f.Name
	}
	return TerraformName(apiName)
}

type CompiledOperation struct {
	ReadOnly            bool              `json:"read_only,omitempty"`
	Role                string            `json:"role"`
	OperationID         string            `json:"operation_id"`
	Method              string            `json:"method"`
	Path                string            `json:"path"`
	Inputs              []CompiledInput   `json:"inputs"`
	Response            *CompiledResponse `json:"response,omitempty"`
	RequestBodyRequired bool              `json:"request_body_required,omitempty"`
	RequestSchema       *openapi3.Schema  `json:"request_schema,omitempty"`
}

type CompiledInput struct {
	Singleton bool              `json:"singleton,omitempty"`
	In        string            `json:"in"`
	Name      string            `json:"name,omitempty"`
	Path      []string          `json:"path,omitempty"`
	Attribute string            `json:"attribute,omitempty"`
	Constant  json.RawMessage   `json:"constant,omitempty"`
	Presence  *CompiledPresence `json:"presence,omitempty"`
	Required  bool              `json:"required"`
	Type      *TerraformType    `json:"type"`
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
	Items    bool              `json:"items,omitempty"`
	Status   string            `json:"status"`
	Path     []string          `json:"path"`
	NullView string            `json:"null_view,omitempty"`
	PathWhen *ResponsePathWhen `json:"path_when,omitempty"`
	Type     *TerraformType    `json:"type"`
	Fields   []CompiledField   `json:"fields"`
}

type ResponsePathWhen struct {
	Attribute string   `json:"attribute"`
	Value     bool     `json:"value"`
	Path      []string `json:"path"`
	NullView  string   `json:"null_view,omitempty"`
}

type CompiledField struct {
	Attribute string         `json:"attribute"`
	FromRoot  bool           `json:"from_root,omitempty"`
	Path      []string       `json:"path"`
	Type      *TerraformType `json:"type"`
	Ancestors []PathStep     `json:"ancestors,omitempty"`
}

type PathStep struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Nullable bool   `json:"nullable"`
}

type TerraformType struct {
	Kind                 string           `json:"kind"`
	Schema               *openapi3.Schema `json:"schema"`
	Items                *TerraformType   `json:"items,omitempty"`
	Properties           []Property       `json:"properties,omitempty"`
	AdditionalProperties *TerraformType   `json:"additional_properties,omitempty"`
}

type Property struct {
	Name     string         `json:"name"`
	Required bool           `json:"required"`
	Type     *TerraformType `json:"type"`
}

package catalog

import "gopkg.in/yaml.v3"

type Definition struct {
	Version     int                   `yaml:"version"`
	Spec        string                `yaml:"spec"`
	Resources   map[string]Resource   `yaml:"resources"`
	DataSources map[string]DataSource `yaml:"data_sources"`
	filename    string
	locations   map[string]Location
}

type Resource struct {
	Example       Example              `yaml:"example,omitempty"`
	SchemaVersion int64                `yaml:"schema_version,omitempty"`
	StateUpgrades []StateUpgrade       `yaml:"state_upgrades,omitempty"`
	Identity      Identity             `yaml:"identity"`
	Attributes    map[string]Attribute `yaml:"fields,omitempty"`
	Operations    Operations           `yaml:"operations"`
	Constraints   []Constraint         `yaml:"constraints,omitempty"`
}

type StateUpgrade struct {
	FromVersion int64             `yaml:"from_version" json:"from_version"`
	Renames     map[string]string `yaml:"renames,omitempty" json:"renames,omitempty"`
	Moves       map[string]string `yaml:"moves,omitempty" json:"moves,omitempty"`
	JSONDecodes [][]string        `yaml:"json_decodes,omitempty" json:"json_decodes,omitempty"`
	Removals    []string          `yaml:"removals,omitempty" json:"removals,omitempty"`
}

type Constraint struct {
	ExactlyOneOf []string `yaml:"exactly_one_of,omitempty" json:"exactly_one_of,omitempty"`
	AtLeastOneOf []string `yaml:"at_least_one_of,omitempty" json:"at_least_one_of,omitempty"`
}

type DataSource struct {
	Example     Example              `yaml:"example,omitempty"`
	Lookup      Lookup               `yaml:"lookup"`
	Pagination  *Pagination          `yaml:"pagination,omitempty"`
	Constraints []Constraint         `yaml:"constraints,omitempty"`
	Attributes  map[string]Attribute `yaml:"fields,omitempty"`
	Read        Operation            `yaml:"read"`
	Resolve     *Operation           `yaml:"resolve,omitempty"`
}

type Pagination struct {
	Mode            string   `yaml:"mode,omitempty" json:"mode,omitempty"`
	RequestIn       string   `yaml:"request_in,omitempty" json:"request_in,omitempty"`
	RequestToken    string   `yaml:"request_token" json:"request_token"`
	RequestPageSize string   `yaml:"request_page_size" json:"request_page_size"`
	PageSize        int      `yaml:"page_size" json:"page_size"`
	ResponseToken   []string `yaml:"response_token" json:"response_token"`
	ItemsAttribute  string   `yaml:"items_attribute" json:"items_attribute"`
	ItemIdentity    []string `yaml:"item_identity" json:"item_identity"`
}

type Identity struct {
	Attribute      string   `yaml:"attribute" json:"attribute"`
	Import         []string `yaml:"import" json:"import"`
	ImportOptional []string `yaml:"import_optional,omitempty" json:"import_optional,omitempty"`
}

type Lookup struct {
	Mode            string              `yaml:"mode" json:"mode"`
	Attribute       string              `yaml:"attribute" json:"attribute"`
	Selectors       map[string][]string `yaml:"selectors,omitempty" json:"selectors,omitempty"`
	Required        []string            `yaml:"required,omitempty" json:"required,omitempty"`
	Scope           []string            `yaml:"scope,omitempty" json:"scope,omitempty"`
	Wait            bool                `yaml:"wait,omitempty" json:"wait,omitempty"`
	NotFoundMessage string              `yaml:"not_found_message,omitempty" json:"not_found_message,omitempty"`
}

type Reference struct {
	ResourceTypes []string `yaml:"resource_types" json:"resource_types"`
	Parent        bool     `yaml:"parent,omitempty" json:"parent,omitempty"`
}

type Artifact struct {
	PathPattern string `yaml:"path_pattern" json:"path_pattern"`
}

type Attribute struct {
	Reference            *Reference           `yaml:"reference,omitempty"`
	Artifact             *Artifact            `yaml:"artifact,omitempty"`
	Name                 string               `yaml:"name,omitempty"`
	Description          string               `yaml:"description,omitempty"`
	PreserveInput        bool                 `yaml:"preserve_input,omitempty"`
	Exclude              bool                 `yaml:"exclude,omitempty"`
	Mode                 string               `yaml:"mode"`
	RequiresReplace      bool                 `yaml:"requires_replace,omitempty"`
	RequireConfiguration bool                 `yaml:"require_configuration,omitempty"`
	UseStateForUnknown   bool                 `yaml:"use_state_for_unknown,omitempty"`
	Sensitive            bool                 `yaml:"sensitive,omitempty"`
	Collection           string               `yaml:"collection,omitempty"`
	Default              yaml.Node            `yaml:"default,omitempty"`
	ResponseDefault      bool                 `yaml:"response_default,omitempty"`
	AllowedValues        []string             `yaml:"allowed_values,omitempty"`
	Minimum              *int64               `yaml:"minimum,omitempty"`
	Fields               map[string]Attribute `yaml:"fields,omitempty"`
}

type Operations struct {
	Create *Operation `yaml:"create"`
	Read   *Operation `yaml:"read"`
	Update *Operation `yaml:"update,omitempty"`
	Delete *Operation `yaml:"delete"`
}

type Operation struct {
	ReadOnly    bool      `yaml:"read_only,omitempty"`
	OperationID string    `yaml:"operation_id"`
	Inputs      []Input   `yaml:"inputs,omitempty"`
	Response    *Response `yaml:"response,omitempty"`
}

type Input struct {
	Singleton bool      `yaml:"singleton,omitempty"`
	In        string    `yaml:"in"`
	Name      string    `yaml:"name,omitempty"`
	Path      []string  `yaml:"path,omitempty"`
	Attribute string    `yaml:"attribute,omitempty"`
	Constant  yaml.Node `yaml:"constant,omitempty"`
	Presence  *Presence `yaml:"presence,omitempty"`
}

type Presence struct {
	Omitted    string    `yaml:"omitted" json:"omitted"`
	Null       string    `yaml:"null" json:"null"`
	Empty      string    `yaml:"empty" json:"empty"`
	ClearValue yaml.Node `yaml:"clear_value,omitempty" json:"-"`
}

type Response struct {
	Items      bool                        `yaml:"items,omitempty"`
	Status     string                      `yaml:"status"`
	Path       []string                    `yaml:"path,omitempty"`
	NullView   string                      `yaml:"null_view,omitempty"`
	PathWhen   *ResponsePathWhenDefinition `yaml:"path_when,omitempty"`
	Fields     map[string][]string         `yaml:"fields"`
	RootFields map[string][]string         `yaml:"root_fields,omitempty"`
}

type ResponsePathWhenDefinition struct {
	Attribute string   `yaml:"attribute"`
	Value     *bool    `yaml:"value"`
	Path      []string `yaml:"path"`
	NullView  string   `yaml:"null_view,omitempty"`
}

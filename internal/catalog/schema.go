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
	ExactlyOneOf []string `yaml:"exactly_one_of" json:"exactly_one_of"`
}

type DataSource struct {
	Lookup     Lookup               `yaml:"lookup"`
	Attributes map[string]Attribute `yaml:"fields,omitempty"`
	Read       Operation            `yaml:"read"`
}

type Identity struct {
	Attribute string   `yaml:"attribute" json:"attribute"`
	Import    []string `yaml:"import" json:"import"`
}

type Lookup struct {
	Mode      string `yaml:"mode" json:"mode"`
	Attribute string `yaml:"attribute" json:"attribute"`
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
	Exclude              bool                 `yaml:"exclude,omitempty"`
	Mode                 string               `yaml:"mode"`
	RequiresReplace      bool                 `yaml:"requires_replace,omitempty"`
	RequireConfiguration bool                 `yaml:"require_configuration,omitempty"`
	UseStateForUnknown   bool                 `yaml:"use_state_for_unknown,omitempty"`
	Sensitive            bool                 `yaml:"sensitive,omitempty"`
	Collection           string               `yaml:"collection,omitempty"`
	Default              yaml.Node            `yaml:"default,omitempty"`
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
	OperationID string    `yaml:"operation_id"`
	Inputs      []Input   `yaml:"inputs,omitempty"`
	Response    *Response `yaml:"response,omitempty"`
}

type Input struct {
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
	Status     string              `yaml:"status"`
	Path       []string            `yaml:"path,omitempty"`
	NullView   string              `yaml:"null_view,omitempty"`
	Fields     map[string][]string `yaml:"fields"`
	RootFields map[string][]string `yaml:"root_fields,omitempty"`
}

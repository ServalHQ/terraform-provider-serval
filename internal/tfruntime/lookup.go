package tfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type Selector[M any] struct {
	Attribute string
	Path      []string
	Value     func(M) types.String
}

type Lookup[M any] struct {
	Identity        string
	GetIdentity     func(M) types.String
	SetIdentity     func(*M, types.String)
	Required        []string
	Selectors       []Selector[M]
	GetTimeout      func(context.Context, M) (time.Duration, diag.Diagnostics)
	NotFoundMessage string
}

func (d *dataSource[M]) resolveLookupIdentity(ctx context.Context, model M, wait bool) (M, string, error) {
	lookup := d.definition.Lookup
	if lookup == nil || lookup.Identity == "" || lookup.GetIdentity == nil || lookup.SetIdentity == nil || len(lookup.Required) == 0 {
		return model, "", errors.New("alternate lookup identity is not configured")
	}
	id := lookup.GetIdentity(model)
	if id.IsUnknown() {
		return model, "", fmt.Errorf("lookup input %s must be known before reading", lookup.Identity)
	}
	if !id.IsNull() && id.ValueString() == "" {
		return model, "", fmt.Errorf("lookup input %s must not be empty", lookup.Identity)
	}
	configured := make(map[string]bool, len(lookup.Selectors))
	for _, selector := range lookup.Selectors {
		if selector.Value == nil || selector.Attribute == "" || len(selector.Path) == 0 {
			return model, "", errors.New("lookup selector is not configured")
		}
		value := selector.Value(model)
		if value.IsNull() {
			continue
		}
		if !id.IsNull() {
			return model, "", fmt.Errorf("configure either %s or lookup selectors, not both", lookup.Identity)
		}
		configured[selector.Attribute] = true
	}
	if !id.IsNull() {
		return model, id.ValueString(), nil
	}
	for _, name := range lookup.Required {
		if !configured[name] {
			return model, "", fmt.Errorf("configure %s or the complete lookup selector group; %s is required for selector lookup", lookup.Identity, name)
		}
	}
	selected, err := d.readLookup(ctx, model, wait)
	if err != nil {
		return model, "", err
	}
	resolved, err := identity(selected, d.definition.Pagination.IdentityPath)
	if err != nil {
		return model, "", err
	}
	lookup.SetIdentity(&model, types.StringValue(resolved))
	return model, resolved, nil
}

func (d *dataSource[M]) readLookup(ctx context.Context, model M, wait bool) (json.RawMessage, error) {
	lookup := d.definition.Lookup
	if d.definition.Pagination == nil || lookup == nil || len(lookup.Selectors) == 0 {
		return nil, errors.New("single-object lookup is not configured")
	}
	values := make(map[string]string, len(lookup.Selectors))
	for _, selector := range lookup.Selectors {
		if selector.Value == nil || len(selector.Path) == 0 || selector.Attribute == "" {
			return nil, errors.New("lookup selector is not configured")
		}
		value := selector.Value(model)
		if value.IsUnknown() {
			return nil, fmt.Errorf("lookup input %s must be known before reading", selector.Attribute)
		}
		if value.IsNull() {
			continue
		}
		if value.ValueString() == "" {
			return nil, fmt.Errorf("lookup input %s must not be empty", selector.Attribute)
		}
		values[selector.Attribute] = value.ValueString()
	}
	if len(values) == 0 {
		return nil, errors.New("lookup requires at least one configured selector")
	}
	for attempt := 0; ; attempt++ {
		var selected json.RawMessage
		_, err := d.readPages(ctx, model, func(item json.RawMessage) error {
			matches := true
			for _, selector := range lookup.Selectors {
				expected, configured := values[selector.Attribute]
				if !configured {
					continue
				}
				raw, exists, err := apijson.GetPath(item, selector.Path)
				var actual string
				if err != nil || !exists || json.Unmarshal(raw, &actual) != nil || actual == "" {
					return fmt.Errorf("lookup response has a missing or invalid %s selector", selector.Attribute)
				}
				if actual != expected {
					matches = false
				}
			}
			if matches {
				if selected != nil {
					return errors.New("lookup is ambiguous: more than one object exactly matches the configured selectors; narrow the lookup scope")
				}
				selected = item
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if selected != nil {
			return selected, nil
		}
		message := "No object exactly matches the configured lookup selectors."
		if lookup.NotFoundMessage != "" {
			message += " " + lookup.NotFoundMessage
		}
		if !wait {
			return nil, errors.New(message)
		}
		delay := retryablehttp.DefaultBackoff(500*time.Millisecond, 5*time.Second, attempt, nil)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("%s Lookup wait ended: %w", message, ctx.Err())
		case <-timer.C:
		}
	}
}

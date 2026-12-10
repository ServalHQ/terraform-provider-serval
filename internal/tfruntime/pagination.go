package tfruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
)

type Pagination[M any] struct {
	SinglePage    bool
	Call          func(context.Context, papi.ClientInterface, M, map[string]bool, string) (*http.Response, error)
	ItemsPath     []string
	NextTokenPath []string
	IdentityPath  []string
}

func (d *dataSource[M]) read(ctx context.Context, model M) (json.RawMessage, error) {
	return d.readPages(ctx, model, nil)
}

func (d *dataSource[M]) readPages(ctx context.Context, model M, visit func(json.RawMessage) error) (json.RawMessage, error) {
	p := d.definition.Pagination
	if p == nil {
		data, _, err := execute(ctx, d.client, d.definition.Read, model, nil)
		return data, err
	}
	if p.Call == nil || len(p.ItemsPath) == 0 || !p.SinglePage && len(p.NextTokenPath) == 0 || len(p.IdentityPath) == 0 {
		return nil, fmt.Errorf("list pagination is not configured")
	}
	var token string
	seenTokens := map[string]bool{}
	items := map[string]json.RawMessage{}
	for {
		operation := d.definition.Read
		operation.Call = func(ctx context.Context, client papi.ClientInterface, model M, presence map[string]bool) (*http.Response, error) {
			return p.Call(ctx, client, model, presence, token)
		}
		data, _, err := execute(ctx, d.client, operation, model, nil)
		if err != nil {
			return nil, err
		}
		if _, err := apijson.ObjectView(data, nil, false); err != nil {
			return nil, fmt.Errorf("invalid list response: %w", err)
		}
		raw, exists, err := apijson.GetPath(data, p.ItemsPath)
		if err != nil {
			return nil, fmt.Errorf("invalid list items: %w", err)
		}
		var page []json.RawMessage
		if exists {
			if err := json.Unmarshal(raw, &page); err != nil {
				return nil, fmt.Errorf("list items must be an array")
			}
		}
		for _, item := range page {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			id, err := identity(item, p.IdentityPath)
			if err != nil {
				return nil, fmt.Errorf("invalid list item: %w", err)
			}
			if _, exists := items[id]; exists {
				return nil, fmt.Errorf("list returned a duplicate object identity; retry the read")
			}
			if visit != nil {
				items[id] = nil
				if err := visit(item); err != nil {
					return nil, err
				}
			} else {
				items[id] = item
			}
		}
		token = ""
		if !p.SinglePage {
			raw, exists, err = apijson.GetPath(data, p.NextTokenPath)
			if err != nil {
				return nil, fmt.Errorf("invalid pagination cursor: %w", err)
			}
			if exists {
				if err := json.Unmarshal(raw, &token); err != nil {
					return nil, fmt.Errorf("pagination cursor must be a string")
				}
			}
		}
		if token == "" {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if visit != nil {
				return nil, nil
			}
			keys := make([]string, 0, len(items))
			for id := range items {
				keys = append(keys, id)
			}
			sort.Strings(keys)
			ordered := make([]json.RawMessage, 0, len(keys))
			for _, id := range keys {
				ordered = append(ordered, items[id])
			}
			encoded, err := json.Marshal(ordered)
			if err != nil {
				return nil, fmt.Errorf("could not encode list items: %w", err)
			}
			return apijson.SetPath(json.RawMessage("{}"), p.ItemsPath, encoded)
		}
		if seenTokens[token] {
			return nil, fmt.Errorf("API returned a repeated pagination cursor; retry the read")
		}
		seenTokens[token] = true
	}
}

package feed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Aliases affect published quote names only; they never rewrite model requests.
type modelAliases map[string]string

// Reject duplicate JSON keys instead of silently choosing the last source.
func (a *modelAliases) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*a = nil
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return fmt.Errorf("model_aliases must be an object")
	}
	aliases := modelAliases{}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return err
		}
		name, ok := token.(string)
		if !ok {
			return fmt.Errorf("invalid model alias name")
		}
		if _, exists := aliases[name]; exists {
			return fmt.Errorf("duplicate model alias")
		}
		var source string
		if err := d.Decode(&source); err != nil {
			return fmt.Errorf("model alias source must be a string")
		}
		aliases[name] = source
	}
	if _, err := d.Token(); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid model aliases")
	}
	*a = aliases
	return nil
}

func (q Quote) validateAliases() error {
	if len(q.ModelAliases) > 200 {
		return fmt.Errorf("at most 200 model aliases are allowed per group")
	}
	selected := make(map[string]bool, len(q.Models))
	for _, name := range q.Models {
		selected[name] = true
	}
	for alias, source := range q.ModelAliases {
		if alias == "" || strings.TrimSpace(alias) != alias || len(alias) > 256 || strings.ContainsAny(alias, "*\r\n\x00") || !supportedTextModel(alias) {
			return fmt.Errorf("model aliases must be concrete supported text model IDs")
		}
		if selected[alias] || !selected[source] {
			return fmt.Errorf("model aliases must target a selected source and cannot replace selected model IDs")
		}
	}
	return nil
}

// Keep every original row in place, then append aliases in stable group/name
// order. Copying the calculated row preserves all optional prices and notes.
func appendModelAliases(c Config, models []Model) ([]Model, error) {
	count := 0
	for _, q := range c.Quotes {
		count += len(q.ModelAliases)
	}
	if count == 0 {
		return models, nil
	}
	byName := make(map[string]Model, len(models))
	for _, model := range models {
		byName[model.Group+"\x00"+model.Name] = model
	}
	for _, q := range c.Quotes {
		if err := q.validateAliases(); err != nil {
			return nil, err
		}
		names := make([]string, 0, len(q.ModelAliases))
		for alias := range q.ModelAliases {
			names = append(names, alias)
		}
		sort.Strings(names)
		for _, name := range names {
			model, ok := byName[q.GroupName+"\x00"+q.ModelAliases[name]]
			if !ok {
				continue // A withdrawn original takes all of its aliases with it.
			}
			model.Name = name
			models = append(models, model)
		}
	}
	return models, nil
}

// Package playercontrols validates and resolves hardware command mappings.
package playercontrols

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalid = errors.New("请检查控制配置的字段、长度和触发方式")
var field = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,32}$")
var slot = regexp.MustCompile("^k[1-7]$")

type Config struct {
	Collapsed bool      `json:"default_collapsed"`
	DPad      DPad      `json:"dpad"`
	Center    Button    `json:"center"`
	Keys      [7]Button `json:"keys"`
}
type DPad struct {
	Visible bool              `json:"visible"`
	Field   string            `json:"field"`
	Mode    string            `json:"mode"`
	Values  map[string]string `json:"values"`
}
type Button struct {
	Slot    string `json:"slot,omitempty"`
	Visible bool   `json:"visible"`
	Label   string `json:"label"`
	Field   string `json:"field"`
	Value   string `json:"value"`
	Stop    string `json:"stop_value"`
	Mode    string `json:"mode"`
	Confirm string `json:"confirm_text"`
}

func SystemDefault() Config {
	c := Config{Collapsed: true, DPad: DPad{true, "dpad", "hold", map[string]string{"up": "up", "down": "down", "left": "left", "right": "right", "stop": "stop"}}, Center: Button{Visible: true, Label: "重置", Field: "center", Value: "reset", Mode: "click"}}
	for i, k := range []string{"k1", "k2", "k3", "k4", "k5", "k6", "k7"} {
		c.Keys[i] = Button{Slot: k, Visible: true, Label: strings.ToUpper(k), Field: k, Value: "1", Mode: "click"}
	}
	return c
}

func validText(s string, min, max int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= min && n <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Rules use exact JSON names. encoding/json alone folds case and accepts
// null scalars as if they were missing.
type rule func(any) bool
type object map[string]rule

func (schema object) valid(value any) bool {
	fields, ok := value.(map[string]any)
	if !ok || fields == nil {
		return false
	}
	for name, v := range fields {
		check := schema[name]
		if check == nil || !check(v) {
			return false
		}
	}
	return true
}

func text(min, max int) rule {
	return func(value any) bool {
		s, ok := value.(string)
		return ok && validText(s, min, max)
	}
}
func boolean(v any) bool       { _, ok := v.(bool); return ok }
func commandField(v any) bool  { s, _ := v.(string); return field.MatchString(s) }
func directionMode(v any) bool { return v == "hold" || v == "click" }

func buttonRules(limit int) object {
	return object{
		"visible": boolean, "field": commandField, "label": text(1, limit),
		"mode":  func(v any) bool { return directionMode(v) || v == "confirm" },
		"value": text(1, 64), "stop_value": text(0, 64), "confirm_text": text(0, 80),
	}
}

var keyRules = buttonRules(6)

func validKeys(value any) bool {
	keys, ok := value.([]any)
	if !ok || len(keys) > 7 {
		return false
	}
	seen := map[string]bool{}
	for _, key := range keys {
		b, _ := key.(map[string]any)
		id, _ := b["slot"].(string)
		if !slot.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
		delete(b, "slot")
		if !keyRules.valid(b) {
			return false
		}
	}
	return true
}

var configRules = object{
	"default_collapsed": boolean,
	"center":            buttonRules(4).valid,
	"keys":              validKeys,
	"dpad": object{
		"visible": boolean, "mode": directionMode, "field": commandField,
		"values": object{
			"left": text(1, 64), "right": text(1, 64), "up": text(1, 64), "down": text(1, 64), "stop": text(1, 64),
		}.valid,
	}.valid,
}

// Reject duplicate members before decoding partial objects onto defaults.
func uniqueFields(dec *json.Decoder) bool {
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			name, err := dec.Token()
			key, ok := name.(string)
			if err != nil || !ok || seen[key] || !uniqueFields(dec) {
				return false
			}
			seen[key] = true
		}
	case json.Delim('['):
		for dec.More() {
			if !uniqueFields(dec) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func ValidatePatch(raw json.RawMessage) error {
	if len(raw) > 4096 || !utf8.Valid(raw) {
		return ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var obj map[string]any
	if dec.Decode(&obj) != nil || obj == nil || dec.Decode(new(any)) != io.EOF || !configRules.valid(obj) || !uniqueFields(json.NewDecoder(bytes.NewReader(raw))) {
		return ErrInvalid
	}
	return nil
}

func Merge(device, override json.RawMessage) Config {
	c := SystemDefault()
	for _, raw := range []json.RawMessage{device, override} {
		if len(raw) == 0 || ValidatePatch(raw) != nil {
			continue
		}
		patch := struct {
			*Config
			Keys []json.RawMessage `json:"keys"`
		}{Config: &c}
		if json.Unmarshal(raw, &patch) != nil {
			continue
		}
		for _, key := range patch.Keys {
			var id struct{ Slot string }
			if json.Unmarshal(key, &id) == nil && slot.MatchString(id.Slot) {
				_ = json.Unmarshal(key, &c.Keys[id.Slot[1]-'1'])
			}
		}
	}
	return c
}

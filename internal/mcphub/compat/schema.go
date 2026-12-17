package compat

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// SchemaProfile controls how MCP tool schemas are normalized for clients.
type SchemaProfile string

const (
	// ProfileUniversal flattens JSON Schema Draft 2020-12 constructs ($schema,
	// $defs/$ref, nullable type arrays, nullable anyOf/oneOf, boolean
	// additionalProperties, missing object properties / array items) into a
	// portable subset accepted by Gemini, Muse, Claude, ChatGPT, Cursor, Codex,
	// and other MCP clients.
	ProfileUniversal SchemaProfile = "universal"
	// ProfileRaw preserves the upstream JSON Schema verbatim (defaulting only
	// nil schemas to {"type":"object"}).
	ProfileRaw SchemaProfile = "raw"
)

const maxSchemaDepth = 24

// ParseSchemaProfile parses a schema profile flag or configuration string.
// Empty strings default to ProfileUniversal.
func ParseSchemaProfile(raw string) (SchemaProfile, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(ProfileUniversal):
		return ProfileUniversal, nil
	case string(ProfileRaw):
		return ProfileRaw, nil
	default:
		return "", fmt.Errorf("invalid schema profile %q (expected %q or %q)", raw, ProfileUniversal, ProfileRaw)
	}
}

// NormalizeToolSchema returns a normalized JSON Schema object map according to
// profile. Input values are never mutated in place.
func NormalizeToolSchema(raw any, profile SchemaProfile) map[string]any {
	if profile == "" {
		profile = ProfileUniversal
	}
	root := toJSONObjectMap(raw)
	if profile == ProfileRaw {
		if len(root) == 0 {
			return map[string]any{"type": "object"}
		}
		return root
	}
	if len(root) == 0 {
		return map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		}
	}

	defs := collectDefs(root)
	normalized := normalizeNode(root, defs, map[string]bool{}, 0)
	if normalized == nil {
		normalized = map[string]any{}
	}
	// Root MCP tool input schemas must always be object schemas with an explicit
	// properties map so strict validators (Gemini, Muse, OpenAI) accept them.
	if t, _ := normalized["type"].(string); t == "" {
		normalized["type"] = "object"
	}
	if normalized["type"] == "object" {
		if _, ok := normalized["properties"].(map[string]any); !ok {
			normalized["properties"] = map[string]any{}
		}
	}
	return normalized
}

func toJSONObjectMap(raw any) map[string]any {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}
	return out
}

func collectDefs(root map[string]any) map[string]map[string]any {
	defs := make(map[string]map[string]any)
	for _, key := range []string{"$defs", "definitions"} {
		m, ok := root[key].(map[string]any)
		if !ok {
			continue
		}
		for name, val := range m {
			if obj, ok := val.(map[string]any); ok {
				defs["#/"+key+"/"+name] = obj
			}
		}
	}
	return defs
}

func normalizeNode(node map[string]any, defs map[string]map[string]any, visiting map[string]bool, depth int) map[string]any {
	if node == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if depth > maxSchemaDepth {
		out := map[string]any{"type": "object", "properties": map[string]any{}}
		if desc, ok := node["description"]; ok {
			out["description"] = desc
		}
		return out
	}

	// Resolve local $ref before other transformations so downstream rules
	// (nullable flattening, additionalProperties stripping, explicit properties)
	// apply uniformly to the inlined target.
	if ref, ok := node["$ref"].(string); ok && strings.TrimSpace(ref) != "" {
		target, exists := defs[ref]
		var resolved map[string]any
		if !exists || visiting[ref] {
			// Cycle or unresolvable ref: fall back to a generic object without $ref.
			resolved = map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			}
		} else {
			nextVisiting := maps.Clone(visiting)
			nextVisiting[ref] = true
			resolved = normalizeNode(target, defs, nextVisiting, depth+1)
		}
		// Preserve sibling annotations (e.g. description, default) from the referrer.
		for k, v := range node {
			if k == "$ref" || k == "$schema" || k == "$id" || k == "$defs" || k == "definitions" || k == "$comment" {
				continue
			}
			if _, exists := resolved[k]; !exists {
				resolved[k] = v
			}
		}
		return resolved
	}

	out := make(map[string]any, len(node))
	for k, v := range node {
		switch k {
		case "$schema", "$id", "$defs", "definitions", "$comment", "propertyNames", "patternProperties":
			continue
		default:
			out[k] = v
		}
	}

	// Flatten nullable anyOf / oneOf wrappers (e.g. anyOf: [{type:string}, {type:null}]).
	for _, unionKey := range []string{"anyOf", "oneOf"} {
		rawBranches, ok := out[unionKey].([]any)
		if !ok {
			continue
		}
		nonNull := make([]map[string]any, 0, len(rawBranches))
		for _, item := range rawBranches {
			branch, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if isNullSchema(branch) {
				continue
			}
			nonNull = append(nonNull, normalizeNode(branch, defs, visiting, depth+1))
		}
		switch len(nonNull) {
		case 0:
			delete(out, unionKey)
			if _, hasType := out["type"]; !hasType {
				out["type"] = "string"
			}
		case 1:
			delete(out, unionKey)
			// Merge the single non-null branch while keeping outer description/default.
			merged := nonNull[0]
			for k, v := range out {
				if _, exists := merged[k]; !exists {
					merged[k] = v
				}
			}
			out = merged
		default:
			cleaned := make([]any, 0, len(nonNull))
			for _, b := range nonNull {
				cleaned = append(cleaned, b)
			}
			out[unionKey] = cleaned
		}
	}

	// Flatten JSON Schema type arrays like ["string", "null"] -> "string".
	if rawTypes, ok := out["type"].([]any); ok {
		var chosen string
		for _, item := range rawTypes {
			s, _ := item.(string)
			if s != "" && s != "null" {
				chosen = s
				break
			}
		}
		if chosen == "" {
			chosen = "string"
		}
		out["type"] = chosen
	}

	// Strip boolean additionalProperties (rejected by Gemini and strict function
	// schema validators); normalize schema-valued additionalProperties if present.
	if ap, exists := out["additionalProperties"]; exists {
		switch v := ap.(type) {
		case bool:
			delete(out, "additionalProperties")
		case map[string]any:
			out["additionalProperties"] = normalizeNode(v, defs, visiting, depth+1)
		default:
			delete(out, "additionalProperties")
		}
	}

	// Recursively normalize object properties and ensure explicit properties map.
	if props, ok := out["properties"].(map[string]any); ok {
		normProps := make(map[string]any, len(props))
		for name, val := range props {
			if obj, ok := val.(map[string]any); ok {
				normProps[name] = normalizeNode(obj, defs, visiting, depth+1)
			} else {
				normProps[name] = val
			}
		}
		out["properties"] = normProps
		if _, hasType := out["type"]; !hasType {
			out["type"] = "object"
		}
	} else if t, _ := out["type"].(string); t == "object" {
		out["properties"] = map[string]any{}
	}

	// Drop empty required slices (some strict validators reject required: []).
	if req, ok := out["required"].([]any); ok && len(req) == 0 {
		delete(out, "required")
	}

	// Normalize array items (and add fallback items schema when omitted).
	if rawItems, exists := out["items"]; exists {
		switch v := rawItems.(type) {
		case map[string]any:
			out["items"] = normalizeNode(v, defs, visiting, depth+1)
		case []any:
			if len(v) > 0 {
				if first, ok := v[0].(map[string]any); ok {
					out["items"] = normalizeNode(first, defs, visiting, depth+1)
				} else {
					out["items"] = map[string]any{"type": "string"}
				}
			} else {
				out["items"] = map[string]any{"type": "string"}
			}
		default:
			out["items"] = map[string]any{"type": "string"}
		}
	} else if t, _ := out["type"].(string); t == "array" {
		out["items"] = map[string]any{"type": "string"}
	}

	return out
}

func isNullSchema(m map[string]any) bool {
	t, _ := m["type"].(string)
	return t == "null"
}

package compat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNormalizeToolSchemaUniversalForGeminiAndMuse(t *testing.T) {
	raw := map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"$defs": map[string]any{
			"EditItem": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"path":   map[string]any{"type": "string", "description": "file path"},
					"target": map[string]any{"type": []any{"string", "null"}},
				},
				"required": []any{"path"},
			},
			"SelfCycle": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"next": map[string]any{"$ref": "#/$defs/SelfCycle"},
				},
			},
		},
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"items": map[string]any{
				"type":  "array",
				"items": map[string]any{"$ref": "#/$defs/EditItem"},
			},
			"note": map[string]any{
				"description": "optional note",
				"anyOf": []any{
					map[string]any{"type": "string"},
					map[string]any{"type": "null"},
				},
			},
			"empty_obj": map[string]any{
				"type": "object",
			},
			"cycle": map[string]any{
				"$ref": "#/$defs/SelfCycle",
			},
		},
		"required": []any{"items"},
	}

	got := NormalizeToolSchema(raw, ProfileUniversal)

	if _, has := got["$schema"]; has {
		t.Fatalf("$schema must be stripped in universal profile: %+v", got)
	}
	if _, has := got["$defs"]; has {
		t.Fatalf("$defs must be stripped after inlining: %+v", got)
	}
	if _, has := got["additionalProperties"]; has {
		t.Fatalf("boolean additionalProperties must be removed in universal profile: %+v", got)
	}

	props, _ := got["properties"].(map[string]any)
	// $ref inlined inside array items + nullable array type flattened
	itemsProp, _ := props["items"].(map[string]any)
	itemSchema, _ := itemsProp["items"].(map[string]any)
	if itemSchema["type"] != "object" {
		t.Fatalf("expected inlined EditItem object, got %+v", itemSchema)
	}
	if _, has := itemSchema["additionalProperties"]; has {
		t.Fatalf("nested additionalProperties:false must be stripped: %+v", itemSchema)
	}
	itemProps, _ := itemSchema["properties"].(map[string]any)
	targetProp, _ := itemProps["target"].(map[string]any)
	if targetProp["type"] != "string" {
		t.Fatalf("nullable [string, null] must flatten to string, got %+v", targetProp)
	}

	// anyOf nullable flattened preserving outer description
	noteProp, _ := props["note"].(map[string]any)
	if noteProp["type"] != "string" || noteProp["description"] != "optional note" {
		t.Fatalf("anyOf nullable must flatten preserving description, got %+v", noteProp)
	}
	if _, has := noteProp["anyOf"]; has {
		t.Fatalf("anyOf should be removed after flattening: %+v", noteProp)
	}

	// Empty object gets explicit properties: {}
	emptyObj, _ := props["empty_obj"].(map[string]any)
	if _, has := emptyObj["properties"].(map[string]any); !has {
		t.Fatalf("object node must carry explicit properties map: %+v", emptyObj)
	}

	// Cycle ref terminates cleanly without infinite recursion or leftover $ref
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("Marshal normalized schema: %v", err)
	}
	if strings.Contains(string(encoded), "$ref") {
		t.Fatalf("normalized schema must not retain $ref: %s", string(encoded))
	}

	// Nil schema becomes valid empty object schema with properties: {}
	nilNorm := NormalizeToolSchema(nil, ProfileUniversal)
	if nilNorm["type"] != "object" {
		t.Fatalf("nil schema type=%v, want object", nilNorm["type"])
	}
	if _, has := nilNorm["properties"].(map[string]any); !has {
		t.Fatalf("nil schema must include properties:{}, got %+v", nilNorm)
	}
}

func TestNormalizeToolSchemaRawPreservesOriginal(t *testing.T) {
	raw := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"x": map[string]any{"type": []any{"string", "null"}},
		},
	}
	got := NormalizeToolSchema(raw, ProfileRaw)
	if got["$schema"] == nil || got["additionalProperties"] != false {
		t.Fatalf("raw profile should preserve schema keywords: %+v", got)
	}
}

func TestSanitizeToolAndFiltering(t *testing.T) {
	blocked := []*mcp.Tool{
		{Name: "approval_decide"},
		{Name: "approvals_pending"},
		{Name: "events_wait"},
		{Name: "preview_view"},
		{Name: "phase0_approval"},
		{Name: "codebridge_app_widget"},
		{Name: "hidden_app_tool", Meta: mcp.Meta{"ui": map[string]any{"visibility": []any{"app"}}}},
	}
	for _, tool := range blocked {
		if IsUniversalAllowedTool(tool, true) {
			t.Fatalf("tool %q must be hidden on universal surface", tool.Name)
		}
	}
	if IsUniversalAllowedTool(&mcp.Tool{Name: "computer_observe"}, false) {
		t.Fatalf("computer_observe must be hidden when allowComputer=false")
	}
	if !IsUniversalAllowedTool(&mcp.Tool{Name: "computer_observe"}, true) {
		t.Fatalf("computer_observe must be allowed when allowComputer=true")
	}

	in := &mcp.Tool{
		Name: "browser_navigate",
		Meta: mcp.Meta{
			"ui":                      map[string]any{"resourceUri": "ui://codebridge/approval-v5.html"},
			"openai/widgetAccessible": true,
			"openai/outputTemplate":   "ui://codebridge/approval-v5.html",
			"openai/ui":               map[string]any{"foo": "bar"},
			"custom/keep":             "ok",
		},
	}
	clean := SanitizeTool(in, ProfileUniversal)
	if clean.Meta["custom/keep"] != "ok" {
		t.Fatalf("non-OpenAI meta should be preserved: %+v", clean.Meta)
	}
	for _, stripped := range []string{"ui", "openai/widgetAccessible", "openai/outputTemplate", "openai/ui"} {
		if _, exists := clean.Meta[stripped]; exists {
			t.Fatalf("meta key %q must be stripped: %+v", stripped, clean.Meta)
		}
	}
}

func TestSanitizeResultTextFallbackAndImagePreservation(t *testing.T) {
	// StructuredContent only -> injects JSON TextContent fallback & strips sensitive _meta.
	res1 := &mcp.CallToolResult{
		StructuredContent: map[string]any{"status": "ok", "count": 2},
		Meta: mcp.Meta{
			"codebridge/approval":      map[string]any{"token": "secret-tok"},
			"codebridge/preview":       map[string]any{"id": "p1"},
			"codebridge/runtime_watch": map[string]any{"token": "watch-tok"},
			"approval_token":           "secret-tok-2",
			"openai/outputTemplate":    "ui://x",
		},
	}
	out1 := SanitizeResult(res1)
	if len(out1.Meta) != 0 {
		t.Fatalf("sensitive widget meta must be stripped: %+v", out1.Meta)
	}
	if len(out1.Content) != 1 {
		t.Fatalf("expected 1 TextContent fallback, got %d", len(out1.Content))
	}
	tc, ok := out1.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(tc.Text, `"count":2`) {
		t.Fatalf("unexpected TextContent fallback: %+v", out1.Content[0])
	}

	// ImageContent + StructuredContent -> preserves ImageContent AND appends TextContent.
	res2 := &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.ImageContent{Data: []byte{0x89, 0x50, 0x4e, 0x47}, MIMEType: "image/png"},
		},
		StructuredContent: map[string]any{"frame_id": "frm_1"},
	}
	out2 := SanitizeResult(res2)
	if len(out2.Content) != 2 {
		t.Fatalf("expected ImageContent + TextContent, got %d items", len(out2.Content))
	}
	if _, ok := out2.Content[0].(*mcp.ImageContent); !ok {
		t.Fatalf("expected ImageContent preserved at index 0, got %T", out2.Content[0])
	}
	if tc2, ok := out2.Content[1].(*mcp.TextContent); !ok || !strings.Contains(tc2.Text, "frm_1") {
		t.Fatalf("expected JSON TextContent alongside image, got %+v", out2.Content[1])
	}
}

func TestSanitizeResultStripsLargeRedundantStructuredContent(t *testing.T) {
	largeBody := strings.Repeat("func exampleLine() { return 42 }\n", 40) // > 1200 bytes
	res := &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: largeBody},
		},
		StructuredContent: map[string]any{
			"items": []map[string]any{
				{"path": "/tmp/a.go", "content": largeBody},
			},
		},
	}
	out := SanitizeResult(res)
	if out.StructuredContent != nil {
		t.Fatalf("expected large redundant StructuredContent to be stripped when TextContent is already substantial")
	}
	if len(out.Content) != 1 {
		t.Fatalf("expected TextContent preserved, got %d items", len(out.Content))
	}

	// Small structured payloads with short text must remain intact.
	small := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: "ok"}},
		StructuredContent: map[string]any{"status": "ok", "count": 1},
	}
	outSmall := SanitizeResult(small)
	if outSmall.StructuredContent == nil {
		t.Fatalf("expected small StructuredContent to be preserved")
	}

	// Pure-JSON structured tools (like health) must preserve StructuredContent even when large.
	jsonStruct := map[string]any{"status": "ok", "details": strings.Repeat("a", 1500)}
	jsonBytes, _ := json.Marshal(jsonStruct)
	jsonToolRes := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
		StructuredContent: jsonStruct,
	}
	outJSON := SanitizeResult(jsonToolRes)
	if outJSON.StructuredContent == nil {
		t.Fatalf("expected pure-JSON structured tool response to preserve StructuredContent")
	}
}

func TestUniversalInstructionsNeutral(t *testing.T) {
	single := UniversalInstructions(false)
	multi := UniversalInstructions(true)
	for _, s := range []string{single, multi} {
		lower := strings.ToLower(s)
		if strings.Contains(lower, "chatgpt") || strings.Contains(lower, "real macos host") {
			t.Fatalf("universal instructions must be OS/client neutral: %q", s)
		}
		if !strings.Contains(s, "project_list") || !strings.Contains(s, "project_id") {
			t.Fatalf("universal instructions should guide project_id workflow: %q", s)
		}
		if strings.Contains(s, "include_paths=false") {
			t.Fatalf("universal instructions must not push include_paths=false: %q", s)
		}
		if strings.Contains(s, "host_list") || strings.Contains(lower, "host argument") {
			t.Fatalf("universal instructions must not expose host_list or host argument: %q", s)
		}
	}
	if !strings.Contains(multi, "multiple connected machines") || !strings.Contains(multi, "routing is automatic") {
		t.Fatalf("multi-host instructions should explain automatic project_id routing: %q", multi)
	}
}

func TestParseSchemaProfileAndArrayItemsFallback(t *testing.T) {
	p, err := ParseSchemaProfile("")
	if err != nil || p != ProfileUniversal {
		t.Fatalf("empty profile = (%q, %v), want universal", p, err)
	}
	p, err = ParseSchemaProfile("RAW")
	if err != nil || p != ProfileRaw {
		t.Fatalf("RAW profile = (%q, %v), want raw", p, err)
	}
	if _, err := ParseSchemaProfile("invalid"); err == nil {
		t.Fatal("expected error for invalid schema profile")
	}

	raw := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"tags": map[string]any{"type": "array"},
		},
		"required": []any{},
	}
	got := NormalizeToolSchema(raw, ProfileUniversal)
	if _, has := got["required"]; has {
		t.Fatalf("empty required slice should be omitted: %+v", got)
	}
	props := got["properties"].(map[string]any)
	tags := props["tags"].(map[string]any)
	items, ok := tags["items"].(map[string]any)
	if !ok || items["type"] != "string" {
		t.Fatalf("array without items must get string fallback: %+v", tags)
	}
}

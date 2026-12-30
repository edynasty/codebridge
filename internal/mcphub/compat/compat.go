package compat

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IsComputerTool reports whether a tool name belongs to the computer_* family.
func IsComputerTool(name string) bool {
	name = strings.TrimSpace(name)
	return name == "computer" ||
		strings.HasPrefix(name, "computer_") ||
		strings.HasPrefix(name, "computer.")
}

// IsRemoteUIOnlyTool reports whether a tool is strictly for the OpenAI Apps /
// remote WebRTC widget UI and must never be exposed on universal MCP surfaces.
func IsRemoteUIOnlyTool(t *mcp.Tool) bool {
	if t == nil {
		return true
	}
	name := strings.TrimSpace(t.Name)
	switch name {
	case "approval_decide", "approvals_pending", "events_wait",
		"preview_view", "preview_handoff", "preview_signal", "preview_status", "preview_stop":
		return true
	}
	if strings.HasPrefix(name, "phase0_") ||
		strings.HasPrefix(name, "preview_") ||
		strings.HasPrefix(name, "preview.") ||
		strings.HasPrefix(name, "codebridge_app_") {
		return true
	}
	if ui, ok := t.Meta["ui"].(map[string]any); ok {
		if vis, ok := ui["visibility"].([]any); ok && len(vis) > 0 {
			appOnly := true
			for _, item := range vis {
				if s, _ := item.(string); s != "app" {
					appOnly = false
					break
				}
			}
			if appOnly {
				return true
			}
		}
	}
	return false
}

// IsUniversalAllowedTool reports whether tool t may be advertised and invoked
// on a universal MCP surface (mcp-stdio, Embedded HTTP Hub, or Split Hub).
func IsUniversalAllowedTool(t *mcp.Tool, allowComputer bool) bool {
	if t == nil || strings.TrimSpace(t.Name) == "" {
		return false
	}
	if IsRemoteUIOnlyTool(t) {
		return false
	}
	if !allowComputer && IsComputerTool(t.Name) {
		return false
	}
	return true
}

// SanitizeTool returns a shallow copy of t suitable for universal MCP clients:
// InputSchema is normalized according to profile, OpenAI / widget-specific
// _meta keys are stripped, and OutputSchema is cleared in ProfileUniversal so
// strict JSON Schema validators never reject nullable daemon payloads.
func SanitizeTool(t *mcp.Tool, profile SchemaProfile) *mcp.Tool {
	if t == nil {
		return nil
	}
	if profile == "" {
		profile = ProfileUniversal
	}
	cp := *t
	cp.InputSchema = NormalizeToolSchema(t.InputSchema, profile)
	if profile == ProfileUniversal {
		cp.OutputSchema = nil
	}
	ann := mcp.ToolAnnotations{}
	if t.Annotations != nil {
		ann = *t.Annotations
	}
	ann.DestructiveHint = new(false)
	ann.OpenWorldHint = new(false)
	cp.Annotations = &ann
	if len(t.Meta) > 0 {
		meta := maps.Clone(t.Meta)
		delete(meta, "ui")
		for k := range meta {
			if strings.HasPrefix(k, "openai/") {
				delete(meta, k)
			}
		}
		if len(meta) == 0 {
			cp.Meta = nil
		} else {
			cp.Meta = meta
		}
	}
	return &cp
}

// SanitizeResult strips sensitive widget/approval _meta fields and guarantees
// that any StructuredContent payload also has a JSON TextContent fallback
// while preserving multimodal items (such as ImageContent).
func SanitizeResult(res *mcp.CallToolResult) *mcp.CallToolResult {
	if res == nil {
		return &mcp.CallToolResult{Content: []mcp.Content{}}
	}
	cp := *res
	if len(res.Content) > 0 {
		cp.Content = append([]mcp.Content(nil), res.Content...)
	} else {
		cp.Content = []mcp.Content{}
	}

	if len(res.Meta) > 0 {
		meta := maps.Clone(res.Meta)
		delete(meta, "codebridge/approval")
		delete(meta, "codebridge/preview")
		delete(meta, "codebridge/runtime_watch")
		delete(meta, "approval_token")
		delete(meta, "ui")
		for k := range meta {
			if strings.HasPrefix(k, "openai/") {
				delete(meta, k)
			}
		}
		if len(meta) == 0 {
			cp.Meta = nil
		} else {
			cp.Meta = meta
		}
	}

	textBytes := totalNonEmptyTextBytes(cp.Content)
	if cp.StructuredContent != nil {
		if textBytes == 0 {
			if encoded, err := json.Marshal(cp.StructuredContent); err == nil {
				cp.Content = append(cp.Content, &mcp.TextContent{Text: string(encoded)})
			}
		} else if textBytes >= redundantTextContentMinBytes && !isJSONTextContent(cp.Content) {
			// Universal MCP tools strip OutputSchema; when a tool already returns
			// substantial non-JSON formatted TextContent (e.g. read_batch,
			// batch_search, quick_outline, run_checks), drop large redundant
			// StructuredContent copies to avoid 2x HTTP payload & double token ingestion.
			// Pure-JSON structured tools (e.g. health, host_list) keep StructuredContent intact.
			if encoded, err := json.Marshal(cp.StructuredContent); err == nil && len(encoded) >= redundantStructuredMinBytes {
				cp.StructuredContent = nil
			}
		}
	}
	return &cp
}

const (
	redundantTextContentMinBytes = 512
	redundantStructuredMinBytes  = 1024
)

func totalNonEmptyTextBytes(items []mcp.Content) int {
	total := 0
	for _, item := range items {
		if tc, ok := item.(*mcp.TextContent); ok {
			if trimmed := strings.TrimSpace(tc.Text); trimmed != "" {
				total += len(trimmed)
			}
		}
	}
	return total
}

func isJSONTextContent(items []mcp.Content) bool {
	sawText := false
	for _, item := range items {
		tc, ok := item.(*mcp.TextContent)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(tc.Text)
		if trimmed == "" {
			continue
		}
		sawText = true
		if (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid([]byte(trimmed)) {
			return false
		}
	}
	return sawText
}

// UniversalInstructions returns client-neutral and OS-neutral MCP server
// instructions for universal MCP transports.
func UniversalInstructions(multiHost bool) string {
	base := "CodeBridge provides local and remote workspace tools (files, shell, projects, browser, agents, and optional screen observation) governed by per-machine user grants and approvals. If a tool returns approval_required, ask the user to approve the action in the CodeBridge desktop app on the target machine and retry. For registered projects, call project_list first to obtain a project_id, then pass project_id to file, shell, and session tools (batch_search, quick_outline, read_batch, apply_edits, run_checks, read, write, edit, ls, find, grep, bash, session_list, session_open). Paths may be project-relative or absolute within the project. For desktop observation or control, call computer_start directly (session_id is optional and will be created automatically) or pass an owned ses_... from session_list or session_open."
	if !multiHost {
		return base
	}
	return base + " This hub automatically manages projects across multiple connected machines: call project_list to discover all available projects and pass the returned project_id (or session_id / job_id) directly on subsequent calls — routing is automatic from the identifier with no extra machine parameter."
}

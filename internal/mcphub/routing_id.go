package mcphub

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type routeIDField struct {
	argKey string
	prefix string
}

var routeIDFields = []routeIDField{
	{argKey: "project_id", prefix: "prj"},
	{argKey: "session_id", prefix: "ses"},
	{argKey: "job_id", prefix: "bg"},
	{argKey: "computer_session_id", prefix: "cs"},
	{argKey: "browser_session_id", prefix: "bs"},
}

var routeIDPrefixByKey = map[string]string{
	"project_id":          "prj",
	"session_id":          "ses",
	"job_id":              "bg",
	"computer_session_id": "cs",
	"browser_session_id":  "bs",
}

var shellJobTokenPattern = regexp.MustCompile(`\bbg_\d+\b`)

// routeTagForHost derives a deterministic, stateless, opaque 8-hex tag for
// hostID containing neither the literal word "host" nor any machine name.
func routeTagForHost(hostID string) string {
	norm := strings.ToLower(strings.TrimSpace(hostID))
	sum := sha256.Sum256([]byte("cb-route-v1:" + norm))
	return hex.EncodeToString(sum[:4])
}

// encodeRouteID embeds an opaque machine tag into a local ID while preserving
// its standard prefix (e.g. prj_<8hex>__<localID>, ses_<8hex>__<localID>).
func encodeRouteID(prefix, hostID, localID string) string {
	localID = strings.TrimSpace(localID)
	hostID = strings.TrimSpace(hostID)
	if localID == "" || hostID == "" || prefix == "" {
		return localID
	}
	if _, _, already := decodeRouteID(prefix, localID); already {
		return localID
	}
	return prefix + "_" + routeTagForHost(hostID) + "__" + localID
}

// decodeRouteID extracts (tag, localID) from an opaque multi-machine ID.
func decodeRouteID(prefix, raw string) (tag, localID string, ok bool) {
	raw = strings.TrimSpace(raw)
	head := prefix + "_"
	if !strings.HasPrefix(raw, head) {
		return "", "", false
	}
	rest := raw[len(head):]
	if len(rest) < 11 || rest[8:10] != "__" {
		return "", "", false
	}
	tagPart := rest[:8]
	for i := 0; i < len(tagPart); i++ {
		c := tagPart[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", "", false
		}
	}
	local := rest[10:]
	if local == "" {
		return "", "", false
	}
	return tagPart, local, true
}

// extractRouteTarget inspects routable ID arguments, verifies that multiple
// encoded IDs in the same call do not conflict across machines, and returns
// the extracted route tag alongside a shallow copy of args with local IDs
// restored and any stray "host" key stripped.
func extractRouteTarget(args map[string]any) (string, map[string]any, error) {
	clean := make(map[string]any, len(args))
	for k, v := range args {
		if k == "host" || k == "host_id" {
			continue
		}
		clean[k] = v
	}
	var resolvedTag string
	for _, f := range routeIDFields {
		rawVal, exists := clean[f.argKey]
		if !exists || rawVal == nil {
			continue
		}
		strVal, ok := rawVal.(string)
		if !ok {
			continue
		}
		tag, localID, encoded := decodeRouteID(f.prefix, strVal)
		if !encoded {
			continue
		}
		if resolvedTag != "" && resolvedTag != tag {
			return "", clean, fmt.Errorf("%w: conflicting workspace identifiers in a single tool call", ErrHostForbidden)
		}
		resolvedTag = tag
		clean[f.argKey] = localID
	}
	return resolvedTag, clean, nil
}

// resolveHostByRouteTag finds the single visible online machine matching tag.
// It fails closed on missing, cross-tenant, offline, or colliding matches.
func resolveHostByRouteTag(visible []HostInfo, tag string) (HostInfo, error) {
	var matched []HostInfo
	for _, h := range visible {
		if routeTagForHost(h.HostID) == tag {
			matched = append(matched, h)
		}
	}
	if len(matched) == 0 {
		return HostInfo{}, fmt.Errorf("%w: workspace for this project_id/session_id is not available", ErrHostNotFound)
	}
	if len(matched) > 1 {
		return HostInfo{}, fmt.Errorf("%w: ambiguous workspace route tag", ErrHostAmbiguous)
	}
	if !matched[0].Online {
		return HostInfo{}, fmt.Errorf("%w: target workspace is currently offline", ErrHostOffline)
	}
	return matched[0], nil
}

// stripHostSchemaProps guarantees no advertised MCP tool schema ever exposes
// a "host" or "host_id" property, even when proxying older peer daemons.
func stripHostSchemaProps(t *mcp.Tool) *mcp.Tool {
	if t == nil {
		return nil
	}
	schema := cloneSchemaMap(t.InputSchema)
	if schema == nil {
		return t
	}
	changed := false
	if props, ok := schema["properties"].(map[string]any); ok && props != nil {
		_, hasHost := props["host"]
		_, hasHostID := props["host_id"]
		if hasHost || hasHostID {
			props = maps.Clone(props)
			delete(props, "host")
			delete(props, "host_id")
			schema["properties"] = props
			changed = true
		}
	}
	if req, ok := schema["required"].([]any); ok && len(req) > 0 {
		filtered := make([]any, 0, len(req))
		for _, item := range req {
			if s, ok := item.(string); ok && (s == "host" || s == "host_id") {
				changed = true
				continue
			}
			filtered = append(filtered, item)
		}
		if changed {
			if len(filtered) == 0 {
				delete(schema, "required")
			} else {
				schema["required"] = filtered
			}
		}
	}
	if !changed {
		return t
	}
	cp := *t
	cp.InputSchema = schema
	return &cp
}

func toolReturnsRoutableIDs(toolName string) bool {
	switch toolName {
	case "project_list", "project_get", "project_add", "project_rename", "project_remove",
		"session_list", "session_open", "session_archive",
		"bash", "shell_wait",
		"computer_start", "computer_status", "computer_observe", "computer_action", "computer_stop",
		"browser_start", "browser_navigate", "browser_observe", "browser_act", "browser_status", "browser_stop", "browser_auth_required",
		"fs_browse":
		return true
	default:
		return false
	}
}

// rewriteResultIDsForHost wraps routable IDs (project_id, session_id, job_id,
// computer_session_id, browser_session_id) and removes any host_id fields in
// both StructuredContent and Content so multi-machine calls round-trip cleanly.
func rewriteResultIDsForHost(toolName, hostID string, res *mcp.CallToolResult) *mcp.CallToolResult {
	if res == nil || strings.TrimSpace(hostID) == "" || !toolReturnsRoutableIDs(toolName) {
		return res
	}
	cp := *res
	if len(res.Content) > 0 {
		cp.Content = append([]mcp.Content(nil), res.Content...)
	}

	var structuredRewritten any
	hasStructured := false
	if res.StructuredContent != nil {
		if decoded, ok := decodeToGenericJSON(res.StructuredContent); ok {
			rewritten, changed := rewriteJSONValueForHost(decoded, hostID, 0)
			if changed {
				cp.StructuredContent = rewritten
			}
			structuredRewritten = rewritten
			hasStructured = true
		}
	}

	for i, item := range cp.Content {
		tc, ok := item.(*mcp.TextContent)
		if !ok || tc == nil || strings.TrimSpace(tc.Text) == "" {
			continue
		}
		trimmed := strings.TrimSpace(tc.Text)
		if (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid([]byte(trimmed)) {
			var parsed any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				rewritten, changed := rewriteJSONValueForHost(parsed, hostID, 0)
				if changed {
					if b, err := json.Marshal(rewritten); err == nil {
						tcCopy := *tc
						tcCopy.Text = string(b)
						cp.Content[i] = &tcCopy
					}
				}
				continue
			}
		}
		if toolName == "shell_wait" || toolName == "bash" {
			replaced := rewriteShellJobTokensInText(tc.Text, hostID)
			if replaced != tc.Text {
				tcCopy := *tc
				tcCopy.Text = replaced
				cp.Content[i] = &tcCopy
			}
		}
	}

	if hasStructured && len(cp.Content) == 0 {
		if b, err := json.Marshal(structuredRewritten); err == nil {
			cp.Content = []mcp.Content{&mcp.TextContent{Text: string(b)}}
		}
	}
	return &cp
}

func decodeToGenericJSON(v any) (any, bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false
	}
	return out, true
}

func rewriteJSONValueForHost(v any, hostID string, depth int) (any, bool) {
	if depth > 16 || v == nil {
		return v, false
	}
	switch val := v.(type) {
	case map[string]any:
		changed := false
		out := make(map[string]any, len(val))
		for k, item := range val {
			if k == "host_id" {
				changed = true
				continue
			}
			if prefix, isID := routeIDPrefixByKey[k]; isID {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					encoded := encodeRouteID(prefix, hostID, s)
					if encoded != s {
						changed = true
					}
					out[k] = encoded
					continue
				}
			}
			child, childChanged := rewriteJSONValueForHost(item, hostID, depth+1)
			if childChanged {
				changed = true
			}
			out[k] = child
		}
		return out, changed
	case []any:
		changed := false
		out := make([]any, len(val))
		for i, item := range val {
			child, childChanged := rewriteJSONValueForHost(item, hostID, depth+1)
			if childChanged {
				changed = true
			}
			out[i] = child
		}
		return out, changed
	default:
		return v, false
	}
}

func rewriteShellJobTokensInText(text, hostID string) string {
	if text == "" || !strings.Contains(text, "bg_") {
		return text
	}
	matches := shellJobTokenPattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + len(matches)*16)
	cursor := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		b.WriteString(text[cursor:start])
		// Do not double-wrap tokens already preceded by "__" (i.e. bg_<8hex>__bg_1).
		if start >= 2 && text[start-2:start] == "__" {
			b.WriteString(text[start:end])
		} else {
			b.WriteString(encodeRouteID("bg", hostID, text[start:end]))
		}
		cursor = end
	}
	b.WriteString(text[cursor:])
	return b.String()
}

// inferOSHintFromArgs returns "darwin", "linux", "windows", or "" based on an
// explicit absolute filesystem path passed to a path-bearing tool when
// project_id was omitted.
func inferOSHintFromArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	checkPath := func(raw string) string {
		p := strings.TrimSpace(raw)
		if p == "" {
			return ""
		}
		if strings.HasPrefix(p, "/Users/") || p == "/Users" {
			return "darwin"
		}
		if strings.HasPrefix(p, "/home/") || p == "/home" {
			return "linux"
		}
		if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
			return "windows"
		}
		return ""
	}
	for _, key := range []string{"root", "cwd", "path"} {
		if s := stringArg(args, key); s != "" {
			if osHint := checkPath(s); osHint != "" {
				return osHint
			}
		}
	}
	if paths, ok := args["paths"].([]any); ok {
		for _, item := range paths {
			if s, ok := item.(string); ok {
				if osHint := checkPath(s); osHint != "" {
					return osHint
				}
			}
		}
	}
	for _, listKey := range []string{"files", "items", "queries", "edits", "commands"} {
		entries, ok := args[listKey].([]any)
		if !ok {
			continue
		}
		for _, entry := range entries {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			for _, field := range []string{"path", "cwd"} {
				if s := stringArg(m, field); s != "" {
					if osHint := checkPath(s); osHint != "" {
						return osHint
					}
				}
			}
		}
	}
	return ""
}

func stringArg(args map[string]any, key string) string {
	if len(args) == 0 {
		return ""
	}
	s, _ := args[key].(string)
	return s
}

func extractJSONMapFromResult(res *mcp.CallToolResult) (map[string]any, error) {
	if res == nil {
		return nil, errors.New("empty result")
	}
	if res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err == nil && m != nil {
				return m, nil
			}
		}
	}
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok || tc == nil {
			continue
		}
		trimmed := strings.TrimSpace(tc.Text)
		if trimmed != "" && trimmed[0] == '{' {
			var m map[string]any
			if err := json.Unmarshal([]byte(trimmed), &m); err == nil && m != nil {
				return m, nil
			}
		}
	}
	return nil, errors.New("no JSON object payload in tool result")
}

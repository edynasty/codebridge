package runengine

import (
	"encoding/json"
	"strings"

	"github.com/edynasty/codebridge/internal/runtime"
)

// safeLocalMetadata is deliberately not an exact native transcript. Content,
// tool arguments, mixed message bodies and hidden reasoning remain solely in
// provider-native History. Only sanitized fixed-shape metadata is retained here.
func safeLocalMetadata(raw json.RawMessage, kind string, redact func(string) string) ([]byte, error) {
	if kind != "runtime" || len(raw) == 0 || len(raw) > runtime.MaxRunRawBytes {
		return nil, nil
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, nil
	}
	if len(record) == 0 {
		return nil, nil
	}
	for key, value := range record {
		switch key {
		case "kind", "type", "event", "session_id", "thread_id", "id", "status", "pid":
		default:
			return nil, nil
		}
		switch v := value.(type) {
		case string:
			lower := strings.ToLower(v)
			if (key == "kind" || key == "type" || key == "event") && (strings.Contains(lower, "think") || strings.Contains(lower, "reason")) {
				return nil, nil
			}
			filtered, err := safeRedact(redact, v)
			if err != nil {
				return nil, err
			}
			record[key] = runtime.BoundRunText(filtered, 1024)
		case float64, bool, nil:
		default:
			return nil, nil
		}
	}
	data, err := json.Marshal(record)
	if len(data) > runtime.MaxRunRawBytes {
		return nil, nil
	}
	return data, err
}

package patcher

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// DeepMerge merges src into dst in-place.
// - Maps are merged recursively.
// - String slices (e.g. minecraft.patches) append unique elements preserving order.
// - Other values overwrite dst.
func DeepMerge(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = make(map[string]any)
	}
	for k, sv := range src {
		dv, exists := dst[k]
		if !exists {
			dst[k] = deepCopyValue(sv)
			continue
		}

		dstMap, dstIsMap := dv.(map[string]any)
		srcMap, srcIsMap := sv.(map[string]any)
		if dstIsMap && srcIsMap {
			dst[k] = DeepMerge(dstMap, srcMap)
			continue
		}

		dstSlice, dstIsSlice := dv.([]any)
		srcSlice, srcIsSlice := sv.([]any)
		if dstIsSlice && srcIsSlice && allStrings(dstSlice) && allStrings(srcSlice) {
			dst[k] = appendUniqueStrings(dstSlice, srcSlice)
			continue
		}

		dst[k] = deepCopyValue(sv)
	}
	return dst
}

func allStrings(items []any) bool {
	for _, it := range items {
		if _, ok := it.(string); !ok {
			return false
		}
	}
	return true
}

func appendUniqueStrings(dst, src []any) []any {
	seen := make(map[string]bool, len(dst))
	out := make([]any, 0, len(dst)+len(src))
	for _, it := range dst {
		s := it.(string)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, it := range src {
		s := it.(string)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func deepCopyValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(val))
		for k, mv := range val {
			cp[k] = deepCopyValue(mv)
		}
		return cp
	case []any:
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = deepCopyValue(item)
		}
		return cp
	default:
		return val
	}
}

// FilterManifestFiles removes entries from manifest["files"] whose projectID or fileID
// match the given exclusion sets. Returns the number of removed entries.
func FilterManifestFiles(manifest map[string]any, removeProjectIDs, removeFileIDs map[int64]bool) int {
	if len(removeProjectIDs) == 0 && len(removeFileIDs) == 0 {
		return 0
	}
	rawFiles, ok := manifest["files"].([]any)
	if !ok {
		return 0
	}

	filtered := make([]any, 0, len(rawFiles))
	removed := 0
	for _, entry := range rawFiles {
		m, ok := entry.(map[string]any)
		if !ok {
			filtered = append(filtered, entry)
			continue
		}
		pid, hasPID := toInt64(m["projectID"])
		fid, hasFID := toInt64(m["fileID"])
		if (hasPID && removeProjectIDs[pid]) || (hasFID && removeFileIDs[fid]) {
			removed++
			continue
		}
		filtered = append(filtered, entry)
	}
	manifest["files"] = filtered
	return removed
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

// GetOverridesDir returns the overrides directory name from manifest.json (default "overrides").
func GetOverridesDir(manifest map[string]any) string {
	if v, ok := manifest["overrides"].(string); ok && v != "" {
		return v
	}
	return "overrides"
}

// ParseManifestJSON parses a JSON object into map[string]any.
func ParseManifestJSON(data []byte) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	if m == nil {
		m = make(map[string]any)
	}
	return m, nil
}

// MarshalManifestJSON formats a manifest map as indented JSON with a trailing newline.
func MarshalManifestJSON(m map[string]any) ([]byte, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ManifestEqual checks deep equality of two manifest maps.
func ManifestEqual(a, b map[string]any) bool {
	return reflect.DeepEqual(a, b)
}

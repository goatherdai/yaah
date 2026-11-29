package wake

import (
	"encoding/json"
	"fmt"
	"strings"
)

// httpEvidenceExcerpt turns a JSON HTTP response into the verdict itself
// instead of the last two kilobytes of raw body (yaah-7ita). A GitHub Actions
// run response carries `status`/`conclusion` and `jobs[].name/conclusion`;
// those fields are the reason the watch exists, and dumping repo URLs in
// their place made the parent spend a follow-up call to learn one word.
//
// Non-JSON bodies keep the old tail behaviour — HTML and plain-text endpoints
// have no declared fields to extract. The result is bounded by evidenceCap.
func httpEvidenceExcerpt(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return tail(body, evidenceCap)
	}
	var doc any
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return tail(body, evidenceCap)
	}

	var lines []string
	add := func(key string, value any) {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return
		}
		lines = append(lines, key+": "+text)
	}
	switch v := doc.(type) {
	case map[string]any:
		for _, key := range []string{"status", "conclusion", "state", "result", "event", "head_sha"} {
			if value, ok := v[key]; ok {
				add(key, value)
			}
		}
		if jobs, ok := v["jobs"].([]any); ok {
			for _, item := range jobs {
				job, ok := item.(map[string]any)
				if !ok {
					continue
				}
				name, _ := job["name"].(string)
				if name == "" {
					continue
				}
				verdict, ok := job["conclusion"]
				if !ok || verdict == nil {
					verdict = job["status"]
				}
				add("  "+name, verdict)
			}
		}
	case []any:
		for i, item := range v {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := fmt.Sprint(i)
			if value, ok := row["name"]; ok {
				name = fmt.Sprint(value)
			}
			add(name, row["conclusion"])
		}
	}
	if len(lines) == 0 {
		return tail(body, evidenceCap)
	}
	return clip(strings.Join(lines, "\n"), evidenceCap)
}

// Package jsonobject owns "read the first JSON object out of model text" for
// yaah. The bounded 128-attempt scan used to be copied byte for byte into the
// workflow engine (exec's settle values, node verdicts and fan-out objects,
// ir's template walk) and the headless supervision decider; supervision must
// not import the workflow engine, so a leaf package is the one place the scan
// can live. A model that wraps its JSON in prose or a code fence is the common
// case the scan exists for, and text with no object at all is a refusal, not
// a payload — the caller owns that wording.
package jsonobject

import (
	"encoding/json"
	"strings"
)

// FirstObject returns the first complete JSON object in s, or false when there
// is none. The scan is bounded (first 128 '{' positions) so a large malformed
// text cannot make it quadratic.
func FirstObject(s string) (map[string]any, bool) {
	attempts := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if attempts++; attempts > 128 {
			return nil, false
		}
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		var m map[string]any
		if err := dec.Decode(&m); err == nil {
			return m, true
		}
	}
	return nil, false
}

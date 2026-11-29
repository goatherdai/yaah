package jsonobject

import (
	"strings"
	"testing"
)

func TestFirstObject(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		want  map[string]any
		found bool
	}{
		{
			name:  "plain object",
			in:    `{"a": 1}`,
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "prose-wrapped object",
			in:    `Sure, here it is: {"a": 1} hope that helps.`,
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "markdown-fenced object",
			in:    "prefix text\n```json\n{\"a\": 1}\n```\nsuffix text",
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "leading junk braces before the object",
			in:    `}} not an object {"a": 1}`,
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "first of many objects wins",
			in:    `{"a": 1} {"b": 2}`,
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "malformed object is a refusal",
			in:    `{"a": `,
			want:  nil,
			found: false,
		},
		{
			name:  "non-object JSON is a refusal",
			in:    `[1, 2, 3]`,
			want:  nil,
			found: false,
		},
		{
			name:  "empty string is a refusal",
			in:    ``,
			want:  nil,
			found: false,
		},
		{
			name:  "prose without any object is a refusal",
			in:    `the model declines to answer`,
			want:  nil,
			found: false,
		},
		{
			name:  "unicode prose and unicode payload",
			in:    `„Hier” — {"ключ": "значение"}`,
			want:  map[string]any{"ключ": "значение"},
			found: true,
		},
		{
			name:  "127 junk braces still reach the object on attempt 128",
			in:    strings.Repeat("{", 127) + `{"a": 1}`,
			want:  map[string]any{"a": float64(1)},
			found: true,
		},
		{
			name:  "128 junk braces exceed the attempt cap",
			in:    strings.Repeat("{", 128) + `{"a": 1}`,
			want:  nil,
			found: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := FirstObject(tt.in)
			if ok != tt.found {
				t.Fatalf("FirstObject(%q) found = %v, want %v", tt.in, ok, tt.found)
			}
			if !tt.found {
				if got != nil {
					t.Fatalf("FirstObject(%q) = %v, want nil on a refusal", tt.in, got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("FirstObject(%q) = %v, want %v", tt.in, got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Fatalf("FirstObject(%q)[%q] = %v (%T), want %v (%T)", tt.in, k, got[k], got[k], v, v)
				}
			}
		})
	}
}

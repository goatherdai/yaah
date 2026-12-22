package commandgate

import (
	"reflect"
	"testing"
)

func TestLiteralCallSources(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cmd    string
		want   []string
		wantOK bool
	}{
		{name: "grouped calls retain quoting", cmd: `(grep 'halt rm -rf /' internal/; echo "done")`, want: []string{`grep 'halt rm -rf /' internal/`, `echo "done"`}, wantOK: true},
		{name: "block calls", cmd: `{ docker exec c1 rm -rf /; }`, want: []string{"docker exec c1 rm -rf /"}, wantOK: true},
		{name: "substitution rejected", cmd: `(echo $(ssh buildhost 'rm -rf /'))`, wantOK: false},
		{name: "redirect rejected", cmd: `(echo hi > /tmp/out)`, wantOK: false},
		{name: "assignment rejected", cmd: `(FOO=bar grep halt internal/)`, wantOK: false},
		{name: "runtime word rejected", cmd: `(echo ${IFS}mkfs)`, wantOK: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LiteralCallSources(tc.cmd)
			if ok != tc.wantOK || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("LiteralCallSources(%q) = %q, %v; want %q, %v", tc.cmd, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

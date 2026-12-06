package cli

import (
	"bytes"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
		fail bool
	}{
		{"default", nil, "Usage: ploos-commerce <help|version>\n", false},
		{"help", []string{"--help"}, "Usage: ploos-commerce <help|version>\n", false},
		{"version", []string{"version"}, Version + "\n", false},
		{"invalid", []string{"publish"}, "", true},
		{"extra", []string{"version", "extra"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run(tc.args, &out)
			if (err != nil) != tc.fail || out.String() != tc.want {
				t.Fatalf("output=%q error=%v", out.String(), err)
			}
		})
	}
}

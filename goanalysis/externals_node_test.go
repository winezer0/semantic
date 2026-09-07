package goanalysis

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExternals_GoModuleNodeID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path    string
		version string
		want    string
	}{
		{"github.com/foo/bar", "v1.2.3", "NODE::[module]::[bar]::[]::[0]::[0]::[QualName:github.com/foo/bar]::[PkgName:github.com/foo/bar]::[Language:go]::[Version:v1.2.3]"},
		{"github.com/foo/bar", "", "NODE::[module]::[bar]::[]::[0]::[0]::[QualName:github.com/foo/bar]::[PkgName:github.com/foo/bar]::[Language:go]"},
		{"stdlib", "", "NODE::[module]::[stdlib]::[]::[0]::[0]::[QualName:stdlib]::[PkgName:stdlib]::[Language:go]"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, goModuleNodeID(tt.path, tt.version))
	}
}

func TestExternals_ShortModulePath(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"":                       "",
		"fmt":                    "fmt",
		"github.com/foo/bar":     "bar",
		"github.com/foo/bar/v2":  "bar",
		"github.com/foo/bar/v10": "bar",
		"github.com/foo/bar/sub": "sub",
		"single":                 "single",
		"vibrant":                "vibrant", // not a semantic version segment
	}
	keys := make([]string, 0, len(tests))
	for k := range tests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		assert.Equal(t, tests[k], shortModulePath(k), "input=%q", k)
	}
}

func TestExternals_IsMajorVersion(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"":         false,
		"v":        false,
		"v0":       true,
		"v1":       true,
		"v999":     true,
		"v1.0":     false,
		"v1a":      false,
		"vibrant":  false,
		"version1": false,
	}
	keys := make([]string, 0, len(cases))
	for k := range cases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		assert.Equal(t, cases[k], isMajorVersion(k), "input=%q", k)
	}
}

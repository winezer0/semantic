package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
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

func TestExternalSymbolForSelectedFieldPreservesReceiver(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "field.go", `package sample
type Payload struct { Body string }
type Request struct { Payload }
func read(request *Request) string { return request.Body }
`, 0)
	require.NoError(t, err)
	info := &types.Info{
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
	}
	_, err = (&types.Config{}).Check("example.com/sample", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	cache := make(map[*types.Package]map[types.Object]fieldOwner)

	for ident, object := range info.Uses {
		if ident.Name != "Body" {
			continue
		}
		symbol := externalSymbolForUse(object, selectedUses(info)[ident], cache)
		require.Equal(t, basetypes.KindField, symbol.kind)
		require.Equal(t, "example.com/sample", symbol.importPath)
		require.Equal(t, "Payload", symbol.receiverType)
		require.Equal(t, "example.com/sample.Request", symbol.callReceiverType)
		require.Len(t, cache, 1)
		return
	}
	t.Fatal("selected field use was not type checked")
}

// TestSelectedReceiverIdentity checks compiler type identity without inferring identity from a short name.
func TestSelectedReceiverIdentity(t *testing.T) {
	pkg := types.NewPackage("example.com/sample", "sample")
	named := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Receiver", nil), types.NewStruct(nil, nil), nil)
	alias := types.NewAlias(types.NewTypeName(token.NoPos, pkg, "Alias", nil), named)
	pointerAlias := types.NewAlias(types.NewTypeName(token.NoPos, pkg, "PointerAlias", nil), types.NewPointer(named))
	generic := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Container", nil), types.NewStruct(nil, nil), nil)
	parameter := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg, "T", nil), types.NewInterfaceType(nil, nil).Complete())
	generic.SetTypeParams([]*types.TypeParam{parameter})
	instance, err := types.Instantiate(nil, generic, []types.Type{types.Typ[types.String]}, true)
	require.NoError(t, err)
	for _, test := range []struct {
		name     string
		value    types.Type
		wantType string
	}{
		{"named", named, "Receiver"},
		{"pointer", types.NewPointer(named), "Receiver"},
		{"alias", alias, "Receiver"},
		{"pointer to alias", types.NewPointer(alias), "Receiver"},
		{"alias to pointer", pointerAlias, "Receiver"},
		{"generic instance", instance, "Container"},
		{"anonymous", types.NewStruct(nil, nil), ""},
		{"unknown", nil, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			path, name := selectedReceiverIdentity(test.value)
			require.Equal(t, test.wantType, name)
			if test.wantType == "" {
				require.Empty(t, path)
			} else {
				require.Equal(t, "example.com/sample", path)
			}
		})
	}
}

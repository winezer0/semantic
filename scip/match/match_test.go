package match

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
)

// TestNodeInfoFromID verifies that unified node IDs provide the matching identity fields.
func TestNodeInfoFromID(t *testing.T) {
	id := (basetypes.ToNode{
		NodeKind: basetypes.KindMethod,
		Name:     "Run",
		TypeName: "Service",
		PkgName:  "example.com/app",
	}).ToNodeID()

	info := NodeInfoFromID(id, basetypes.ModuleWorkspace)
	if info.Kind != basetypes.KindMethod || info.Name != "Run" || info.Owner != "Service" || info.Module != "example.com/app" {
		t.Fatalf("NodeInfoFromID() = %+v", info)
	}
	if info.ModuleClass != basetypes.ModuleWorkspace {
		t.Fatalf("NodeInfoFromID() module class = %v, want workspace", info.ModuleClass)
	}
}

// TestCompareKinds verifies exact, family, unknown, and conflicting kind matches.
func TestCompareKinds(t *testing.T) {
	tests := []struct {
		name      string
		candidate basetypes.NodeKind
		target    basetypes.NodeKind
		want      MatchLevel
	}{
		{name: "exact", candidate: basetypes.KindFunction, target: basetypes.KindFunction, want: MatchExact},
		{name: "same family", candidate: basetypes.KindFunction, target: basetypes.KindMethod, want: MatchFamily},
		{name: "unknown candidate", candidate: "", target: basetypes.KindFunction, want: MatchUnknown},
		{name: "conflict", candidate: basetypes.KindParam, target: basetypes.KindType, want: MatchConflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CompareKinds(tt.candidate, tt.target); got != tt.want {
				t.Fatalf("CompareKinds() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCompareModuleClasses verifies known and incomplete module metadata handling.
func TestCompareModuleClasses(t *testing.T) {
	if got := CompareModuleClasses(basetypes.ModuleDependency, basetypes.ModuleDependency); got != MatchExact {
		t.Fatalf("same module classes = %v, want exact", got)
	}
	if got := CompareModuleClasses(basetypes.ModuleDependency, basetypes.ModuleWorkspace); got != MatchConflict {
		t.Fatalf("different module classes = %v, want conflict", got)
	}
	if got := CompareModuleClasses(basetypes.ModuleUnknown, basetypes.ModuleWorkspace); got != MatchUnknown {
		t.Fatalf("unknown module class = %v, want unknown", got)
	}
}

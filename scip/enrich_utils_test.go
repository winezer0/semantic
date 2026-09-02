package scip

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
)

// TestClassifyNodeID verifies the coarse categories used when matching SCIP edges.
func TestClassifyNodeID(t *testing.T) {
	tests := []struct {
		name        string
		nodeID      string
		moduleClass basetypes.ModuleClass
		want        nodeIDCategory
	}{
		{
			name:   "parameter",
			nodeID: (basetypes.ToNode{NodeKind: basetypes.KindParam, Name: "value"}).ToNodeID(),
			want:   nodeIDCategoryParam,
		},
		{
			name:   "local",
			nodeID: (basetypes.ToNode{NodeKind: basetypes.KindLocal, Name: "value"}).ToNodeID(),
			want:   nodeIDCategoryParam,
		},
		{
			name:   "module",
			nodeID: (basetypes.ToNode{NodeKind: basetypes.KindModule, Name: "pkg"}).ToNodeID(),
			want:   nodeIDCategoryModule,
		},
		{
			name:   "symbol",
			nodeID: (basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "run"}).ToNodeID(),
			want:   nodeIDCategorySymbol,
		},
		{
			name:        "external unknown kind",
			nodeID:      "not-a-unified-node",
			moduleClass: basetypes.ModuleDependency,
			want:        nodeIDCategoryExternal,
		},
		{
			name:   "unknown",
			nodeID: "not-a-unified-node",
			want:   nodeIDCategoryUnknown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyNodeID(tt.nodeID, tt.moduleClass); got != tt.want {
				t.Fatalf("classifyNodeID() = %v, want %v", got, tt.want)
			}
		})
	}
}

package pathmatch

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
)

// TestNodeInfoFromID verifies that unified node IDs provide the matching identity fields.
func TestNodeInfoFromID(t *testing.T) {
	id := (basetypes.ToNode{
		NodeKind: basetypes.KindMethod,
		Name:     "Run",
		QualName: "example.com/app.Service.Run",
		TypeName: "Service",
		PkgName:  "example.com/app",
	}).InitToNodeID()

	info := NodeInfoFromID(id, basetypes.ModuleWorkspace)
	if info.Kind != basetypes.KindMethod || info.Name != "Run" || info.QualifiedName != "example.com/app.Service.Run" || info.Owner != "Service" || info.Module != "example.com/app" {
		t.Fatalf("NodeInfoFromID() = %+v", info)
	}
	if info.ModuleClass != basetypes.ModuleWorkspace {
		t.Fatalf("NodeInfoFromID() module class = %v, want workspace", info.ModuleClass)
	}
}

// TestNodeInfoFromNode verifies that graph node metadata maps to the same matching fields.
func TestNodeInfoFromNode(t *testing.T) {
	node := &basetypes.Node{
		ID:          "NODE::method::Run",
		Kind:        basetypes.KindMethod,
		Name:        "Run",
		QualName:    "example.com/app.Service.Run",
		TypeName:    "Service",
		PkgName:     "example.com/app",
		FilePath:    "service.go",
		ModuleClass: basetypes.ModuleWorkspace,
	}
	info := NodeInfoFromNode(node)
	if info.ID != node.ID || info.Kind != node.Kind || info.Name != node.Name ||
		info.QualifiedName != node.QualName || info.Owner != node.TypeName ||
		info.Module != node.PkgName || info.FilePath != node.FilePath ||
		info.ModuleClass != node.ModuleClass || !info.Resolved {
		t.Fatalf("NodeInfoFromNode() = %+v", info)
	}
}

func TestNodeInfoSymbolNameAndModuleHint(t *testing.T) {
	if got := (NodeInfo{ID: "main.go::Run"}).SymbolName(); got != "Run" {
		t.Fatalf("legacy SymbolName() = %q, want Run", got)
	}
	if got := (NodeInfo{Module: "example.com/pkg"}).SymbolName(); got != "" {
		t.Fatalf("module-only SymbolName() = %q, want empty", got)
	}
	if got := NodeInfoFromID((basetypes.ToNode{NodeKind: basetypes.KindFunction, PkgName: "example.com/pkg", IsResolved: false}).InitToNodeID(), basetypes.ModuleUnknown).SymbolName(); got != "" {
		t.Fatalf("unified ID without symbol SymbolName() = %q, want empty", got)
	}
	target := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Run"}
	if got := NodeInfoFromID(target.NativeNodeID(), basetypes.ModuleUnknown).SymbolName(); got != "" {
		t.Fatalf("native ID without supplied symbol SymbolName() = %q, want empty", got)
	}
	info := NodeInfo{
		Kind:        basetypes.KindFunction,
		Name:        "Run",
		Module:      "example.com/app",
		ModuleClass: basetypes.ModuleDependency,
	}
	if got := info.ModuleHint(); got != "example.com/app::Run" {
		t.Fatalf("ModuleHint() = %q, want example.com/app::Run", got)
	}
}

func TestNodeInfoTrailingName(t *testing.T) {
	tests := []struct {
		name string
		info NodeInfo
		want string
	}{
		{name: "explicit name", info: NodeInfo{Name: "Run", Module: "pkg"}, want: "Run"},
		{name: "import stub", info: NodeInfo{Module: "example.com/pkg"}, want: "pkg"},
		{name: "qualified name", info: NodeInfo{QualifiedName: "pkg.Service.Run"}, want: "Run"},
		{name: "legacy id", info: NodeInfo{ID: "pkg.Service::Run"}, want: "Run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.info.TrailingName(); got != tt.want {
				t.Fatalf("TrailingName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMergeNodeInfoPreservesParsedFields(t *testing.T) {
	base := NodeInfo{
		ID: "NODE::function::Run", Kind: basetypes.KindFunction,
		ModuleClass: basetypes.ModuleDependency, Name: "Run",
		Module: "example.com/app", FilePath: "run.go", Resolved: true,
	}
	overlay := NodeInfo{ID: base.ID, Kind: basetypes.KindFunction, ModuleClass: basetypes.ModuleUnknown}
	got := MergeNodeInfo(base, overlay)
	if got.ModuleClass != basetypes.ModuleDependency || got.Name != "Run" ||
		got.Module != "example.com/app" || got.FilePath != "run.go" || !got.Resolved {
		t.Fatalf("MergeNodeInfo() = %+v", got)
	}
}

func TestSameSymbolLocation(t *testing.T) {
	target := NodeInfo{Name: "Run", FilePath: "pkg/run.go"}
	if !SameSymbolLocation(NodeInfo{Name: "Run", FilePath: "pkg/run.go"}, target, false) {
		t.Fatal("expected exact symbol location to match")
	}
	if SameSymbolLocation(NodeInfo{Name: "Run", FilePath: "other/run.go"}, target, false) {
		t.Fatal("unexpected match for different file")
	}
	if !SameSymbolLocation(NodeInfo{Name: "Run"}, target, true) {
		t.Fatal("expected missing file to be accepted")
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

func TestCompareModules(t *testing.T) {
	tests := []struct {
		name      string
		candidate string
		target    string
		want      MatchLevel
	}{
		{name: "exact", candidate: "example.com/app", target: "example.com/app", want: MatchExact},
		{name: "unknown candidate", candidate: "", target: "example.com/app", want: MatchUnknown},
		{name: "conflict", candidate: "example.com/a", target: "example.com/b", want: MatchConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CompareModules(tt.candidate, tt.target); got != tt.want {
				t.Fatalf("CompareModules() = %v, want %v", got, tt.want)
			}
		})
	}
}

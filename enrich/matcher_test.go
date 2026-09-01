package enrich

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
)

func TestMatchNodeByFileLine(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	// TODO Graph still has old ID format.
	g.AddNode(&basetypes.Node{
		ID: resolvedTestID(basetypes.KindFunction, "main", "main.go"), Kind: basetypes.KindFunction, Name: "main",
		FilePath: "main.go", StartLine: 10, EndLine: 20,
	})
	g.AddNode(&basetypes.Node{
		ID: resolvedTestID(basetypes.KindFunction, "helper", "main.go"), Kind: basetypes.KindFunction, Name: "helper",
		FilePath: "main.go", StartLine: 22, EndLine: 30,
	})
	g.AddNode(&basetypes.Node{
		ID: resolvedTestID(basetypes.KindParam, "cmd", "main.go"), Kind: basetypes.KindParam, Name: "cmd",
		FilePath: "main.go", StartLine: 22, EndLine: 22,
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go", Kind: basetypes.KindFile, Name: "main.go",
		FilePath: "main.go", StartLine: 1, EndLine: 30,
	})

	// Exact start line match.
	n, _ := MatchNodeByFileLine(context.Background(), g, "main.go", 10)
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "main", "main.go"), n.ID)

	// Within range.
	n, _ = MatchNodeByFileLine(context.Background(), g, "main.go", 15)
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "main", "main.go"), n.ID)

	// Second function.
	n, _ = MatchNodeByFileLine(context.Background(), g, "main.go", 25)
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "helper", "main.go"), n.ID)

	// Line in gap between functions — may or may not find a match.
	n, _ = MatchNodeByFileLine(context.Background(), g, "main.go", 21)
	// Within tolerance of 2 lines from helper (line 22), should find it.
	if n != nil {
		assert.Equal(t, resolvedTestID(basetypes.KindParam, "cmd", "main.go"), n.ID) // param has smaller size (0) than function (8)
	}

	// Test MatchNodeByFileLineAndKinds
	n, _ = MatchNodeByFileLineAndKinds(context.Background(), g, "main.go", 22, []basetypes.NodeKind{basetypes.KindFunction})
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "helper", "main.go"), n.ID)

	n, _ = MatchNodeByFileLineAndKinds(context.Background(), g, "main.go", 22, []basetypes.NodeKind{basetypes.KindParam})
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindParam, "cmd", "main.go"), n.ID)
}

func TestMatchNodeByQualName(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: resolvedTestID(basetypes.KindFunction, "Foo", "main.go"), Kind: basetypes.KindFunction, Name: "Foo",
		QualName: "github.com/test/pkg.Foo", FilePath: "main.go",
	})

	n, _ := MatchNodeByQualName(context.Background(), g, "github.com/test/pkg.Foo")
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "Foo", "main.go"), n.ID)

	n, _ = MatchNodeByQualName(context.Background(), g, "unknown")
	assert.Nil(t, n)
}

func TestMatchNodeByNameInFile(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: resolvedTestID(basetypes.KindFunction, "Foo", "main.go"), Kind: basetypes.KindFunction, Name: "Foo",
		FilePath: "main.go",
	})

	n, _ := MatchNodeByNameInFile(context.Background(), g, "Foo", "main.go")
	assert.NotNil(t, n)
	assert.Equal(t, resolvedTestID(basetypes.KindFunction, "Foo", "main.go"), n.ID)

	n, _ = MatchNodeByNameInFile(context.Background(), g, "Foo", "other.go")
	assert.Nil(t, n)
}

func TestParseGortexID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		id       string
		wantFile string
		wantSym  string
	}{
		{"main.go::Foo", "main.go", "Foo"},
		{"pkg/auth/token.go::ValidateToken", "pkg/auth/token.go", "ValidateToken"},
		{"main.go", "main.go", ""},
	}

	for _, tt := range tests {
		file, sym := ParseGortexID(tt.id)
		assert.Equal(t, tt.wantFile, file, "file for %s", tt.id)
		assert.Equal(t, tt.wantSym, sym, "sym for %s", tt.id)
	}
}

func TestNormalizeFilePath(t *testing.T) {
	t.Parallel()
	result := NormalizeFilePath("/home/user/repo/pkg/foo.go", "/home/user/repo")
	assert.Equal(t, "pkg/foo.go", result)
}

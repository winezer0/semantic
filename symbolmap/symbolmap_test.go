package symbolmap

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/winezer0/parser/basetypes"
)

func TestSymbolMap(t *testing.T) {
	t.Parallel()
	m := NewSymbolMap()
	fooID := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", FilePath: "main.go", IsResolved: true}.ToNodeID()
	barID := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Bar", FilePath: "lib.go", IsResolved: true}.ToNodeID()
	m.Add("scip::Foo", fooID)
	m.Add("scip::Bar", barID)
	assert.Equal(t, 2, m.Size())
	id, ok := m.GortexID("scip::Foo")
	assert.True(t, ok)
	assert.Equal(t, fooID, id)
	ext, ok := m.ExternalID(barID)
	assert.True(t, ok)
	assert.Equal(t, "scip::Bar", ext)
	_, ok = m.GortexID("scip::Unknown")
	assert.False(t, ok)
}

package symbolmap

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSymbolMap(t *testing.T) {
	t.Parallel()
	m := NewSymbolMap()

	m.Add("scip::Foo", "main.go::Foo")
	m.Add("scip::Bar", "lib.go::Bar")

	assert.Equal(t, 2, m.Size())

	id, ok := m.GortexID("scip::Foo")
	assert.True(t, ok)
	assert.Equal(t, "main.go::Foo", id)

	ext, ok := m.ExternalID("lib.go::Bar")
	assert.True(t, ok)
	assert.Equal(t, "scip::Bar", ext)

	_, ok = m.GortexID("scip::Unknown")
	assert.False(t, ok)
}

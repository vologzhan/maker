package template

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBlockInsertParsed(t *testing.T) {
	nodes := parseContent([]byte("a {\n▶☰Ns➡Body≔\t// todo◀\n\n}\n"))

	require.Len(t, nodes, 8) // a, ' ', {, \n, вставка, \n, }, \n
	ins, ok := nodes[4].(*Insert)
	require.True(t, ok)
	assert.True(t, ins.Block)
	assert.Equal(t, "ns", ins.Namespace)
	assert.Equal(t, "body", ins.Name)
	assert.Equal(t, "\t// todo", ins.Default)
	// перевод строки после вставки принадлежит ей: остаётся только пустая строка
	assert.Equal(t, &LineFeed{Value: 1}, nodes[5])
	assert.Equal(t, "}", nodes[6].(*Word).Value)
}

func TestBlockInsertInvalid(t *testing.T) {
	cases := map[string]string{
		"not alone before":    "a ▶☰Ns➡Body◀\n",
		"not alone after":     "▶☰Ns➡Body◀ a\n",
		"no line feed at end": "a\n▶☰Ns➡Body◀",
		"adjacent blocks":     "▶☰Ns➡A◀\n▶☰Ns➡B◀\n",
		"first in child":      "⏩▶☰Ns➡Body◀\n⏪\n",
		"marker after key":    "▶⬇☰Ns➡Body◀\n",
		"with condition":      "▶☰Ns➡Body↔x◀\n",
		"in inline template":  "▶a ▶☰Ns➡Body◀◀\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Panics(t, func() { parseContent([]byte(content)) })
		})
	}
}

package template

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCondLineParsed(t *testing.T) {
	nodes := parseContent([]byte("a\n▶Ns➡Flag↔\tf(▶ns_name◀)◀\n\nb\n"))

	require.Len(t, nodes, 6) // a, \n, условная строка, пустая строка, b, \n
	ins, ok := nodes[2].(*Insert)
	require.True(t, ok)
	assert.True(t, ins.Line)
	assert.Equal(t, "flag", ins.Name)
	require.Len(t, ins.Items, 4) // \t, f(, вставка, )
	inner, ok := ins.Items[2].(*Insert)
	require.True(t, ok)
	assert.Equal(t, "name", inner.Name)
	assert.Equal(t, &LineFeed{Value: 1}, nodes[3])
}

func TestCondLineNotLine(t *testing.T) {
	cases := map[string]string{
		"text before":         "a ▶Ns➡Flag↔x◀\n",
		"text after":          "▶Ns➡Flag↔x◀ a\n",
		"first line of child": "⏩▶Ns➡Flag↔x◀\n⏪\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			var found *Insert
			var walk func([]Node)
			walk = func(nodes []Node) {
				for _, n := range nodes {
					if ins, ok := n.(*Insert); ok && len(ins.Items) > 0 {
						found = ins
					}
					if tpl, ok := n.(*Template); ok {
						walk(tpl.Items)
					}
				}
			}
			walk(parseContent([]byte(content)))
			require.NotNil(t, found)
			assert.False(t, found.Line)
		})
	}
}

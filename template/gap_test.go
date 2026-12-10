package template

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGapParsed(t *testing.T) {
	cases := map[string]struct {
		content string
		gap     int
	}{
		"without gap": {"⏩\tx⏪\n", 0},
		"one line":    {"⏩↵\tx⏪\n", 1},
		"two lines":   {"⏩↵↵\tx⏪\n", 2},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			nodes := parseContent([]byte(c.content))

			require.Len(t, nodes, 1)
			tpl, ok := nodes[0].(*Template)
			require.True(t, ok)
			assert.True(t, tpl.Entry)
			assert.Equal(t, c.gap, tpl.Gap)
			assert.Equal(t, []Node{&Separator{Value: "\t"}, &Word{Value: "x"}}, tpl.Items)
		})
	}
}

// Пустые строки шаблона над `⏩↵` принадлежат группе: их число — Gap, в тексте шаблона их нет;
// без пустых строк `↵` добавляет по одной.
func TestGapTakesBlankLinesAbove(t *testing.T) {
	cases := map[string]struct {
		content string
		gap     int
		before  []Node
	}{
		"after child, no blank":   {"⏩a⏪\n⏩↵b⏪\n", 1, nil},
		"after child, one blank":  {"⏩a⏪\n\n⏩↵b⏪\n", 1, nil},
		"after child, two blanks": {"⏩a⏪\n\n\n⏩↵b⏪\n", 2, nil},
		"after text, no blank":    {"x\n⏩↵b⏪\n", 1, []Node{&Word{Value: "x"}, &LineFeed{Value: 1}}},
		"after text, one blank":   {"x\n\n⏩↵b⏪\n", 1, []Node{&Word{Value: "x"}, &LineFeed{Value: 1}}},
		"after text, two blanks":  {"x\n\n\n⏩↵b⏪\n", 2, []Node{&Word{Value: "x"}, &LineFeed{Value: 1}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			nodes := parseContent([]byte(c.content))

			tpl, ok := nodes[len(nodes)-1].(*Template)
			require.True(t, ok)
			assert.Equal(t, c.gap, tpl.Gap)
			if c.before != nil {
				assert.Equal(t, c.before, nodes[:len(nodes)-1])
			} else {
				require.Len(t, nodes, 2, "пустые строки ушли в Gap")
			}
		})
	}
}

func TestGapInvalid(t *testing.T) {
	cases := map[string]string{
		"not first in child":  "⏩\t↵x⏪\n",
		"outside child":       "a ↵\n",
		"in insert":           "▶↵Ns➡A◀\n",
		"nested child":        "⏩a\n⏩↵\tx⏪\n⏪\n",
		"blanks and two gaps": "x\n\n⏩↵↵\tx⏪\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Panics(t, func() { parseContent([]byte(content)) })
		})
	}
}

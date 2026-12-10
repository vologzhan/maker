package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// условная строка: вставка с условием (↔) одна на строке шаблона — строка
// пишется вместе с переводом строки только при непустом значении
var condLineTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("begin ▶Item➡Name◀\n" +
		"▶⬇Item➡Flag↔\treg(▶ItemName◀)◀\n" +
		"end\n")},
}

func TestCondLineCreate(t *testing.T) {
	cases := map[string]struct {
		flag string
		want string
	}{
		"with value":    {"1", "begin a\n\treg(A)\nend\n"},
		"without value": {"", "begin a\nend\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := newTplMaker(t, dir, condLineTpl)
			_, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a", "flag": c.flag})
			require.NoError(t, err)
			require.NoError(t, root.Flush())
			assert.Equal(t, c.want, readFile(t, filepath.Join(dir, "a", "x.txt")))
		})
	}
}

func TestCondLineRead(t *testing.T) {
	cases := map[string]struct {
		src, flag, renamed string
	}{
		"with line":       {"begin a\n\treg(A)\nend\n", "1", "begin b\n\treg(B)\nend\n"},
		"without line":    {"begin a\nend\n", "", "begin b\nend\n"},
		"blank lines":     {"begin a\n\n\treg(A)\n\nend\n", "1", "begin b\n\n\treg(B)\n\nend\n"},
		"other line":      {"begin a\n\tother\nend\n", "", "begin b\n\tother\nend\n"},
		"end of template": {"begin a\n", "", "begin b\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": c.src})
			root := newTplMaker(t, dir, condLineTpl)

			item := readGapItem(t, root)
			assert.Equal(t, c.flag, item.ValueString("flag"))

			require.NoError(t, item.SetValues(map[string]string{"name": "b"}))
			require.NoError(t, root.Flush())
			assert.Equal(t, c.renamed, readFile(t, filepath.Join(dir, "b", "x.txt")))
		})
	}
}

// значение, заданное после чтения, добавляет и убирает строку
func TestCondLineSetValue(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "begin a\nend\n"})
	root := newTplMaker(t, dir, condLineTpl)
	item := readGapItem(t, root)
	path := filepath.Join(dir, "a", "x.txt")

	require.NoError(t, item.SetValues(map[string]string{"flag": "1"}))
	require.NoError(t, root.Flush())
	require.Equal(t, "begin a\n\treg(A)\nend\n", readFile(t, path))

	require.NoError(t, item.SetValues(map[string]string{"flag": ""}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "begin a\nend\n", readFile(t, path))
}

// условная строка внутри многострочного дочернего шаблона
var condLineEntryTpl = fstest.MapFS{
	"tpl/x.txt.t": {Data: []byte("begin\n" +
		"⏩func ▶⬇Elem➡Name◀() {\n" +
		"▶⬇Elem➡Flag↔\tflag(▶elem_name◀)◀\n" +
		"}⏪\n" +
		"end\n")},
}

func TestCondLineInChildTemplate(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"x.txt": "begin\n" +
		"func a() {\n\tflag(a)\n}\n" +
		"func b() {\n\tbody()\n}\n" +
		"func c() {\n}\n" +
		"end\n"})
	root := newTplMaker(t, dir, condLineEntryTpl)
	elems, err := root.Children("elem")
	require.NoError(t, err)
	require.Len(t, elems, 3)
	assert.Equal(t, []string{"1", "", ""}, []string{
		elems[0].ValueString("flag"), elems[1].ValueString("flag"), elems[2].ValueString("flag"),
	})

	require.NoError(t, elems[0].SetValues(map[string]string{"name": "x"}))
	require.NoError(t, elems[1].SetValues(map[string]string{"flag": "1"}))
	_, err = root.CreateChild("elem", uuid.New(), map[string]string{"name": "d", "flag": "1"})
	require.NoError(t, err)
	_, err = root.CreateChild("elem", uuid.New(), map[string]string{"name": "e"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "begin\n"+
		"func x() {\n\tflag(x)\n}\n"+
		"func b() {\n\tflag(b)\n\tbody()\n}\n"+
		"func c() {\n}\n"+
		"func d() {\n\tflag(d)\n}\n"+
		"func e() {\n}\n"+
		"end\n", readFile(t, filepath.Join(dir, "x.txt")))
}

// импорт из шаблона, удалённый как неиспользуемый, возвращается вместе с условной строкой
var condLineGoTpl = fstest.MapFS{
	"tpl/{!item-name}/x.go.t": {Data: []byte("package x\n" +
		"\n" +
		"import \"example.com/▶item-name◀/entity\"\n" +
		"\n" +
		"func F() {\n" +
		"▶⬇Item➡Flag↔\tentity.Reg(▶ItemName◀{})◀\n" +
		"}\n")},
}

func TestCondLineRestoresImport(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.go": "package x\n\nfunc F() {\n}\n"})
	root := newTplMaker(t, dir, condLineGoTpl)
	item := readGapItem(t, root)
	path := filepath.Join(dir, "a", "x.go")

	require.NoError(t, item.SetValues(map[string]string{"flag": "1"}))
	require.NoError(t, root.Flush())
	require.Equal(t, "package x\n\nimport \"example.com/a/entity\"\n\nfunc F() {\n\tentity.Reg(A{})\n}\n", readFile(t, path))

	require.NoError(t, item.SetValues(map[string]string{"flag": ""}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "package x\n\nfunc F() {\n}\n", readFile(t, path))
}

// условная строка сразу после записей дочернего шаблона
var condLineAfterEntriesTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀ struct {\n" +
		"⏩\t▶⬇Col➡Name◀ int⏪\n" +
		"▶⬇Item➡Flag↔\t// flag◀\n" +
		"}\n")},
}

func TestCondLineAfterEntries(t *testing.T) {
	cases := map[string]struct {
		src, flag string
		cols      []string
	}{
		"with line":       {"type a struct {\n\tx int\n\t// flag\n}\n", "1", []string{"x"}},
		"without line":    {"type a struct {\n\tx int\n}\n", "", []string{"x"}},
		"no entries":      {"type a struct {\n}\n", "", []string{}},
		"no entries flag": {"type a struct {\n\t// flag\n}\n", "1", []string{}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": c.src})
			root := newTplMaker(t, dir, condLineAfterEntriesTpl)
			item := readGapItem(t, root)
			assert.Equal(t, c.flag, item.ValueString("flag"))
			assert.Equal(t, c.cols, gapNames(t, item, "col"))

			flag := "1"
			if c.flag != "" {
				flag = ""
			}
			require.NoError(t, item.SetValues(map[string]string{"flag": flag}))
			require.NoError(t, root.Flush())
			require.NoError(t, item.SetValues(map[string]string{"flag": c.flag}))
			require.NoError(t, root.Flush())
			assert.Equal(t, c.src, readFile(t, filepath.Join(dir, "a", "x.txt")))
		})
	}
}

package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

func newTplMaker(t *testing.T, dir string, tpl fstest.MapFS) *Node {
	t.Helper()
	source.Test = false
	nspace, err := template.New(tpl, "tpl")
	require.NoError(t, err)
	n, err := New(nspace, dir)
	require.NoError(t, err)
	return n
}

// блочная переменная — тело struct
var blockTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀ struct {\n▶☰Item➡Di≔\t// todo di◀\n}\n")},
}

func TestBlockDefaultWrittenOnCreate(t *testing.T) {
	dir := t.TempDir()
	root := newTplMaker(t, dir, blockTpl)

	_, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "type a struct {\n\t// todo di\n}\n", readFile(t, filepath.Join(dir, "a", "x.txt")))
}

// renameItem читает единственный узел item, переименовывает его в b и записывает.
func renameItem(t *testing.T, root *Node) {
	t.Helper()
	children, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, children, 1)
	require.NoError(t, children[0].SetValues(map[string]string{"name": "b"}))
	require.NoError(t, root.Flush())
}

func TestBlockKeptOnRename(t *testing.T) {
	cases := map[string]string{
		"empty":         "",
		"two lines":     "\tx int // a\n\ty /* b */ string\n",
		"nested braces": "\tf := func() {\n\t}\n\n\tg()\n",
		"blank lines":   "\n\tx int\n\n\n",
		"only blank":    "\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": "type a struct {\n" + body + "}\n"})
			root := newTplMaker(t, dir, blockTpl)

			renameItem(t, root)

			assert.Equal(t, "type b struct {\n"+body+"}\n", readFile(t, filepath.Join(dir, "b", "x.txt")))
		})
	}
}

func TestBlockSetValue(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "type a struct {\n\told\n}\n"})
	root := newTplMaker(t, dir, blockTpl)

	children, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, children, 1)
	require.NoError(t, children[0].SetValues(map[string]string{"di": ""}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "type a struct {\n}\n", readFile(t, filepath.Join(dir, "a", "x.txt")))

	require.NoError(t, children[0].SetValues(map[string]string{"di": "\tn1\n\tn2"}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "type a struct {\n\tn1\n\tn2\n}\n", readFile(t, filepath.Join(dir, "a", "x.txt")))
}

// блок в конце файла
var blockEndTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀\n▶☰Item➡Tail≔// tail◀\n")},
}

func TestBlockAtEndOfFile(t *testing.T) {
	dir := t.TempDir()
	root := newTplMaker(t, dir, blockEndTpl)
	_, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())
	assert.Equal(t, "type a\n// tail\n", readFile(t, filepath.Join(dir, "a", "x.txt")))

	for name, body := range map[string]string{"empty": "", "lines": "x\n\ny\n", "blank tail": "x\n\n"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": "type a\n" + body})
			root := newTplMaker(t, dir, blockEndTpl)

			renameItem(t, root)

			assert.Equal(t, "type b\n"+body, readFile(t, filepath.Join(dir, "b", "x.txt")))
		})
	}
}

// блок в многострочном дочернем шаблоне: в середине записи и последней строкой
var blockEntryTpl = fstest.MapFS{
	"tpl/x.txt.t": {Data: []byte("begin\n" +
		"⏩func ▶⬇Item➡Name◀() {\n" +
		"▶☰Item➡Body≔\tpanic(\"implement me\") // todo◀\n" +
		"}⏪\n" +
		"⏩var ▶⬇Elem➡Name◀\n" +
		"▶☰Elem➡Body≔// elem◀\n" +
		"⏪\n" +
		"end\n")},
}

func TestBlockInChildTemplate(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"x.txt": "begin\nend\n"})
	root := newTplMaker(t, dir, blockEntryTpl)

	_, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	_, err = root.CreateChild("elem", uuid.New(), map[string]string{"name": "e"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "begin\n"+
		"func a() {\n\tpanic(\"implement me\") // todo\n}\n"+
		"var e\n// elem\n"+
		"end\n", readFile(t, filepath.Join(dir, "x.txt")))
}

func TestBlockInChildTemplateRead(t *testing.T) {
	src := "begin\n" +
		"func a() {\n\tif x {\n\t}\n\n}\n" +
		"func b() {\n}\n" +
		"var e\n\tq\n\n" +
		"var f\n" +
		"end\n"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"x.txt": src})
	root := newTplMaker(t, dir, blockEntryTpl)

	items, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, items, 2)
	elems, err := root.Children("elem")
	require.NoError(t, err)
	require.Len(t, elems, 2)

	require.NoError(t, items[0].SetValues(map[string]string{"name": "c"}))
	require.NoError(t, elems[1].SetValues(map[string]string{"name": "g"}))
	require.NoError(t, root.Flush())

	want := "begin\n" +
		"func c() {\n\tif x {\n\t}\n\n}\n" +
		"func b() {\n}\n" +
		"var e\n\tq\n\n" +
		"var g\n" +
		"end\n"
	assert.Equal(t, want, readFile(t, filepath.Join(dir, "x.txt")))
}

// go-файл endpoint: тело struct и тело метода — блочные переменные
var blockGoTpl = fstest.MapFS{
	"tpl/{!item-name}/x.go.t": {Data: []byte("package ▶item_name◀\n" +
		"\n" +
		"import (\n\t\"context\"\n)\n" +
		"\n" +
		"type ▶ItemName◀ struct {\n" +
		"\t// maker:keep-di-endpoint\n" +
		"▶☰Item➡Di≔\t// todo di◀\n" +
		"}\n" +
		"\n" +
		"func (c *▶ItemName◀) Handle(ctx context.Context) error {\n" +
		"▶☰Item➡Body≔\tpanic(\"implement me\") // todo◀\n" +
		"}\n")},
}

func TestBlockGoFile(t *testing.T) {
	dir := t.TempDir()
	root := newTplMaker(t, dir, blockGoTpl)
	_, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	created := "package a\n\nimport \"context\"\n\n" +
		"type A struct {\n\t// maker:keep-di-endpoint\n\t// todo di\n}\n\n" +
		"func (c *A) Handle(ctx context.Context) error {\n\tpanic(\"implement me\") // todo\n}\n"
	require.Equal(t, created, readFile(t, filepath.Join(dir, "a", "x.go")))

	edited := "package a\n\nimport \"context\"\n\n" +
		"type A struct {\n\t// maker:keep-di-endpoint\n\trepo Repo\n}\n\n" +
		"func (c *A) Handle(ctx context.Context) error {\n\tif ctx == nil {\n\t\treturn nil\n\t}\n\n\treturn nil\n}\n"
	writeFiles(t, dir, map[string]string{"a/x.go": edited})
	root = newTplMaker(t, dir, blockGoTpl)

	renameItem(t, root)

	want := "package b\n\nimport \"context\"\n\n" +
		"type B struct {\n\t// maker:keep-di-endpoint\n\trepo Repo\n}\n\n" +
		"func (c *B) Handle(ctx context.Context) error {\n\tif ctx == nil {\n\t\treturn nil\n\t}\n\n\treturn nil\n}\n"
	assert.Equal(t, want, readFile(t, filepath.Join(dir, "b", "x.go")))
}

// блок последней строкой вложенного дочернего шаблона
var blockNestedTpl = fstest.MapFS{
	"tpl/x.txt.t": {Data: []byte("⏩type ▶⬇Item➡Name◀ struct {\n" +
		"⏩\t▶⬇Field➡Name◀ int\n" +
		"▶☰Field➡Doc≔\t// doc◀⏪\n" +
		"}⏪\n")},
}

func TestBlockInNestedChildTemplate(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"x.txt": "type A struct {\n\tx int\n\t// about x\n\n\ty int\n}\n"})
	root := newTplMaker(t, dir, blockNestedTpl)

	items, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, items, 1)
	fields, err := items[0].Children("field")
	require.NoError(t, err)
	require.Len(t, fields, 2)

	require.NoError(t, fields[0].SetValues(map[string]string{"name": "w"}))
	_, err = items[0].CreateChild("field", uuid.New(), map[string]string{"name": "z"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "type A struct {\n\tw int\n\t// about x\n\n\ty int\n\tz int\n\t// doc\n}\n",
		readFile(t, filepath.Join(dir, "x.txt")))
}

// файл без завершающего перевода строки: блок в записи дочитывается до конца файла
func TestBlockInChildTemplateNoTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"x.txt": "begin\nvar e\n\tq"})
	root := newTplMaker(t, dir, blockEntryTpl)

	elems, err := root.Children("elem")
	require.NoError(t, err)
	require.Len(t, elems, 1)
	require.NoError(t, elems[0].SetValues(map[string]string{"name": "g"}))
	require.NoError(t, root.Flush())

	// блок владеет переводом строки после себя: он дописывается
	assert.Equal(t, "begin\nvar g\n\tq\n", readFile(t, filepath.Join(dir, "x.txt")))
}

package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// struct с двумя дочерними шаблонами: колонки и связи; перед первой связью —
// пустая строка (`↵` сразу после `⏩`), только если связи есть
var gapTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀ struct {\n" +
		"\tbase\n" +
		"⏩\t▶⬇Col➡Name◀ int⏪\n" +
		"⏩↵\t▶⬇Rel➡Name◀ *Rel⏪\n" +
		"}\n")},
}

// тот же struct, пустая строка записана в шаблоне над `⏩↵` — результат тот же
var gapTplBlank = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀ struct {\n" +
		"\tbase\n" +
		"⏩\t▶⬇Col➡Name◀ int⏪\n" +
		"\n" +
		"⏩↵\t▶⬇Rel➡Name◀ *Rel⏪\n" +
		"}\n")},
}

var gapTpls = map[string]fstest.MapFS{"gap only": gapTpl, "blank line above": gapTplBlank}

const (
	gapNoRel   = "type a struct {\n\tbase\n\tx int\n\ty int\n}\n"
	gapWithRel = "type a struct {\n\tbase\n\tx int\n\ty int\n\n\tr *Rel\n\ts *Rel\n}\n"
)

func createGapItem(t *testing.T, root *Node, rels ...string) *Node {
	t.Helper()
	item, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	for _, c := range []string{"x", "y"} {
		_, err = item.CreateChild("col", uuid.New(), map[string]string{"name": c})
		require.NoError(t, err)
	}
	for _, r := range rels {
		_, err = item.CreateChild("rel", uuid.New(), map[string]string{"name": r})
		require.NoError(t, err)
	}
	require.NoError(t, root.Flush())
	return item
}

func TestGapCreate(t *testing.T) {
	for name, tpl := range gapTpls {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			createGapItem(t, newTplMaker(t, dir, tpl))
			assert.Equal(t, gapNoRel, readFile(t, filepath.Join(dir, "a", "x.txt")))

			dir = t.TempDir()
			createGapItem(t, newTplMaker(t, dir, tpl), "r", "s")
			assert.Equal(t, gapWithRel, readFile(t, filepath.Join(dir, "a", "x.txt")))
		})
	}
}

func gapNames(t *testing.T, item *Node, nspace string) []string {
	t.Helper()
	children, err := item.Children(nspace)
	require.NoError(t, err)
	out := []string{}
	for _, ch := range children {
		out = append(out, ch.ValueString("name"))
	}
	return out
}

func readGapItem(t *testing.T, root *Node) *Node {
	t.Helper()
	items, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, items, 1)
	return items[0]
}

func TestGapRead(t *testing.T) {
	cases := map[string]struct {
		src  string
		rels []string
	}{
		"no relations":   {gapNoRel, []string{}},
		"with relations": {gapWithRel, []string{"r", "s"}},
	}
	for tplName, tpl := range gapTpls {
		for name, c := range cases {
			t.Run(tplName+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				writeFiles(t, dir, map[string]string{"a/x.txt": c.src})
				root := newTplMaker(t, dir, tpl)

				item := readGapItem(t, root)
				assert.Equal(t, []string{"x", "y"}, gapNames(t, item, "col"))
				assert.Equal(t, c.rels, gapNames(t, item, "rel"))

				require.NoError(t, item.SetValues(map[string]string{"name": "b"}))
				require.NoError(t, root.Flush())
				assert.Equal(t, "type b"+c.src[len("type a"):], readFile(t, filepath.Join(dir, "b", "x.txt")))
			})
		}
	}
}

// ручные строки (комментарий, лишние пустые строки) сохраняются при правке
func TestGapKeepsManualLines(t *testing.T) {
	cases := map[string]string{
		"comment before relations": "type a struct {\n\tbase\n\tx int\n\t// manual\n\n\tr *Rel\n}\n",
		"two blank lines":          "type a struct {\n\tbase\n\tx int\n\n\n\tr *Rel\n}\n",
		"blank between relations":  "type a struct {\n\tbase\n\tx int\n\n\tr *Rel\n\n\ts *Rel\n}\n",
		"no columns":               "type a struct {\n\tbase\n\n\tr *Rel\n}\n",
		"comment right before":     "type a struct {\n\tbase\n\tx int\n\t// relations\n\tr *Rel\n}\n",
		"no blank line":            "type a struct {\n\tbase\n\tx int\n\tr *Rel\n}\n",
		"manual line after":        "type a struct {\n\tbase\n\tx int\n\n\tr *Rel\n\t// tail\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": src})
			root := newTplMaker(t, dir, gapTpl)

			renameItem(t, root)

			assert.Equal(t, "type b"+src[len("type a"):], readFile(t, filepath.Join(dir, "b", "x.txt")))
		})
	}
}

// первая связь добавляет пустую строку, удаление последней — убирает
func TestGapAddDeleteRelation(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": gapNoRel})
	root := newTplMaker(t, dir, gapTpl)
	item := readGapItem(t, root)

	_, err := item.CreateChild("rel", uuid.New(), map[string]string{"name": "r"})
	require.NoError(t, err)
	_, err = item.CreateChild("rel", uuid.New(), map[string]string{"name": "s"})
	require.NoError(t, err)
	_, err = item.CreateChild("col", uuid.New(), map[string]string{"name": "z"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())
	path := filepath.Join(dir, "a", "x.txt")
	require.Equal(t, "type a struct {\n\tbase\n\tx int\n\ty int\n\tz int\n\n\tr *Rel\n\ts *Rel\n}\n", readFile(t, path))

	root = newTplMaker(t, dir, gapTpl)
	item = readGapItem(t, root)
	rels, err := item.Children("rel")
	require.NoError(t, err)
	require.NoError(t, rels[0].Delete())
	require.NoError(t, root.Flush())
	require.Equal(t, "type a struct {\n\tbase\n\tx int\n\ty int\n\tz int\n\n\ts *Rel\n}\n", readFile(t, path))

	require.NoError(t, rels[1].Delete())
	require.NoError(t, root.Flush())
	assert.Equal(t, "type a struct {\n\tbase\n\tx int\n\ty int\n\tz int\n}\n", readFile(t, path))
}

// перед первой связью нет пустой строки: удаление связи не трогает строку перед ней
func TestGapDeleteWithoutBlankLine(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "type a struct {\n\tbase\n\tx int\n\t// relations\n\tr *Rel\n}\n"})
	root := newTplMaker(t, dir, gapTpl)
	rels, err := readGapItem(t, root).Children("rel")
	require.NoError(t, err)
	require.Len(t, rels, 1)

	require.NoError(t, rels[0].Delete())
	require.NoError(t, root.Flush())

	assert.Equal(t, "type a struct {\n\tbase\n\tx int\n\t// relations\n}\n", readFile(t, filepath.Join(dir, "a", "x.txt")))
}

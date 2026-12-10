package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// условная запись: дочерний шаблон из одной вставки с условием — запись узла есть в общем
// файле только при непустом значении; пустая строка над группой (`↵`) — только при записях
var condEntryTpl = fstest.MapFS{
	"tpl/{!svc-name}/e/{!item-name}.txt.t": {Data: []byte("item ▶⬇Item➡Name◀\n")},
	"tpl/{!svc-name}/di.txt.t": {Data: []byte("begin\n" +
		"⏩\t▶ItemName◀ *▶ItemName◀⏪\n" +
		"\n" +
		"⏩↵▶⬇Item➡Flag↔\treg(▶ItemName◀)◀⏪\n" +
		"end\n")},
}

func condEntrySvc(t *testing.T, root *Node) *Node {
	t.Helper()
	svcs, err := root.Children("svc")
	require.NoError(t, err)
	require.Len(t, svcs, 1)
	return svcs[0]
}

func condEntryFlags(t *testing.T, svc *Node) map[string]string {
	t.Helper()
	items, err := svc.Children("item")
	require.NoError(t, err)
	out := map[string]string{}
	for _, it := range items {
		out[it.ValueString("name")] = it.ValueString("flag")
	}
	return out
}

func TestCondEntryCreate(t *testing.T) {
	cases := map[string]struct {
		items [][2]string
		want  string
	}{
		"some":        {[][2]string{{"a", "1"}, {"b", ""}, {"c", "1"}}, "begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(C)\nend\n"},
		"first empty": {[][2]string{{"a", ""}, {"b", "1"}}, "begin\n\tA *A\n\tB *B\n\n\treg(B)\nend\n"},
		"none":        {[][2]string{{"a", ""}, {"b", ""}}, "begin\n\tA *A\n\tB *B\nend\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := newTplMaker(t, dir, condEntryTpl)
			svc, err := root.CreateChild("svc", uuid.New(), map[string]string{"name": "s"})
			require.NoError(t, err)
			for _, it := range c.items {
				_, err = svc.CreateChild("item", uuid.New(), map[string]string{"name": it[0], "flag": it[1]})
				require.NoError(t, err)
			}
			require.NoError(t, root.Flush())
			assert.Equal(t, c.want, readFile(t, filepath.Join(dir, "s", "di.txt")))
		})
	}
}

func TestCondEntryRead(t *testing.T) {
	items := map[string]string{"s/e/a.txt": "item a\n", "s/e/b.txt": "item b\n", "s/e/c.txt": "item c\n"}
	cases := map[string]struct {
		di    string
		flags map[string]string
	}{
		"some":   {"begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(C)\nend\n", map[string]string{"a": "1", "b": "", "c": "1"}},
		"none":   {"begin\n\tA *A\n\tB *B\n\tC *C\nend\n", map[string]string{"a": "", "b": "", "c": ""}},
		"manual": {"begin\n\tA *A\n\tB *B\n\tC *C\n\n\t// m2m\n\treg(B)\nend\n", map[string]string{"a": "", "b": "1", "c": ""}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"s/di.txt": c.di}
			for k, v := range items {
				files[k] = v
			}
			writeFiles(t, dir, files)
			root := newTplMaker(t, dir, condEntryTpl)
			svc := condEntrySvc(t, root)
			assert.Equal(t, c.flags, condEntryFlags(t, svc))

			// правка без изменений файл не меняет
			items, err := svc.Children("item")
			require.NoError(t, err)
			require.NoError(t, items[0].SetValues(map[string]string{"name": "a"}))
			require.NoError(t, root.Flush())
			assert.Equal(t, c.di, readFile(t, filepath.Join(dir, "s", "di.txt")))
		})
	}
}

// переименование и удаление узла с записью; последняя запись уходит вместе с пустой строкой
func TestCondEntryRenameDelete(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"s/e/a.txt": "item a\n", "s/e/b.txt": "item b\n",
		"s/di.txt": "begin\n\tA *A\n\tB *B\n\n\treg(B)\nend\n",
	})
	root := newTplMaker(t, dir, condEntryTpl)
	svc := condEntrySvc(t, root)
	items, err := svc.Children("item")
	require.NoError(t, err)
	b := items[1]
	require.Equal(t, "b", b.ValueString("name"))
	path := filepath.Join(dir, "s", "di.txt")

	require.NoError(t, b.SetValues(map[string]string{"name": "x"}))
	require.NoError(t, root.Flush())
	require.Equal(t, "begin\n\tA *A\n\tX *X\n\n\treg(X)\nend\n", readFile(t, path))

	require.NoError(t, b.Delete())
	require.NoError(t, root.Flush())
	assert.Equal(t, "begin\n\tA *A\nend\n", readFile(t, path))
}

// признак ставится узлу, у которого после чтения записи в группе нет: запись встаёт
// по порядку узлов; снятие возвращает файл к исходному
func TestCondEntrySetAfterRead(t *testing.T) {
	cases := map[string]struct {
		di   string
		name string
		want string
	}{
		"before":   {"begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(B)\nend\n", "a", "begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(B)\nend\n"},
		"middle":   {"begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(C)\nend\n", "b", "begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(B)\n\treg(C)\nend\n"},
		"after":    {"begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\nend\n", "c", "begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(A)\n\treg(C)\nend\n"},
		"no group": {"begin\n\tA *A\n\tB *B\n\tC *C\nend\n", "b", "begin\n\tA *A\n\tB *B\n\tC *C\n\n\treg(B)\nend\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"s/e/a.txt": "item a\n", "s/e/b.txt": "item b\n", "s/e/c.txt": "item c\n",
				"s/di.txt": c.di,
			})
			root := newTplMaker(t, dir, condEntryTpl)
			svc := condEntrySvc(t, root)
			items, err := svc.Children("item")
			require.NoError(t, err)
			var it *Node
			for _, i := range items {
				if i.ValueString("name") == c.name {
					it = i
				}
			}
			require.NotNil(t, it)
			path := filepath.Join(dir, "s", "di.txt")

			require.NoError(t, it.SetValues(map[string]string{"flag": "1"}))
			require.NoError(t, root.Flush())
			assert.Equal(t, c.want, readFile(t, path))

			require.NoError(t, it.SetValues(map[string]string{"flag": ""}))
			require.NoError(t, root.Flush())
			assert.Equal(t, c.di, readFile(t, path))
		})
	}
}

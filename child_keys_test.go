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

// Ключи узла и в общем файле родителя, и в своём файле: читаются у всех узлов, а не у первого.
func TestKeysInOwnFileOfEachChild(t *testing.T) {
	source.Test = false
	tpl, err := template.New(fstest.MapFS{
		"tpl/{!group-name}/di.txt.t":          {Data: []byte("routes:\n⏩add ▶⬇ItemName◀ ▶⬇Item➡Method◀⏪\n")},
		"tpl/{!group-name}/{item-name}.txt.t": {Data: []byte("item ▶ItemName◀ ▶⬇Item➡Type◀\n▶☰⬇Item➡Body≔todo◀\nend\n")},
	}, "tpl")
	require.NoError(t, err)

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"user/di.txt":  "routes:\nadd one get\nadd two post\nadd lost put\n",
		"user/one.txt": "item one int\na\nb\nend\n",
		"user/two.txt": "item two text\nc\nend\n",
	})
	root, err := New(tpl, dir)
	require.NoError(t, err)
	groups, err := root.Children("group")
	require.NoError(t, err)
	items, err := groups[0].Children("item")
	require.NoError(t, err)

	got := map[string][]string{}
	for _, item := range items {
		got[item.ValueString("name")] = []string{item.ValueString("method"), item.ValueString("type"), item.ValueString("body")}
	}
	assert.Equal(t, map[string][]string{
		"one": {"get", "int", "a\nb"}, "two": {"post", "text", "c"}, "lost": {"put", "", ""},
	}, got)
}

// Файл шаблона только из записей: первая запись встаёт в начало файла.
func TestCreateChildInFileOfEntriesOnly(t *testing.T) {
	source.Test = false
	tpl, err := template.New(fstest.MapFS{
		"tpl/{!group-name}/items/{!item-name}.txt.t": {Data: []byte("item\n")},
		"tpl/{!group-name}/index.txt.t":              {Data: []byte("⏩export ▶ItemName◀⏪\n")},
	}, "tpl")
	require.NoError(t, err)
	dir := t.TempDir()
	root, err := New(tpl, dir)
	require.NoError(t, err)
	group, err := root.CreateChild("group", uuid.New(), map[string]string{"name": "user"})
	require.NoError(t, err)
	for _, name := range []string{"one", "two"} {
		_, err := group.CreateChild("item", uuid.New(), map[string]string{"name": name})
		require.NoError(t, err)
	}
	require.NoError(t, root.Flush())
	assert.Equal(t, "export One\nexport Two\n", readFile(t, filepath.Join(dir, "user/index.txt")))
}

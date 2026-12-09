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

func newDefaultMaker(t *testing.T, dir string) *Node {
	t.Helper()
	tpl := fstest.MapFS{
		"tpl/{!item-name}/x.txt.t": {Data: []byte("x{▶⬇Item➡Di≔/* todo di */◀}")},
	}

	source.Test = false
	nspace, err := template.New(tpl, "tpl")
	require.NoError(t, err)
	n, err := New(nspace, dir)
	require.NoError(t, err)
	return n
}

func TestDefaultValueWrittenOnCreate(t *testing.T) {
	dir := t.TempDir()
	root := newDefaultMaker(t, dir)

	child, err := root.CreateChild("item", uuid.New(), map[string]string{"name": "a"})
	require.NoError(t, err)
	assert.Equal(t, "/* todo di */", child.ValueString("di"))
	require.NoError(t, root.Flush())

	assert.Equal(t, "x{/* todo di */}", readFile(t, filepath.Join(dir, "a", "x.txt")))
}

func TestDefaultValueNotAppliedOnRead(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "x{}"})
	root := newDefaultMaker(t, dir)

	children, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, children, 1)
	assert.Empty(t, children[0].ValueString("di"))

	require.NoError(t, children[0].SetValues(map[string]string{"other": "v"}))
	assert.Empty(t, children[0].ValueString("di"))
	require.NoError(t, root.Flush())
	assert.Equal(t, "x{}", readFile(t, filepath.Join(dir, "a", "x.txt")))
}

func TestDefaultInsertReadsSlashAndEmpty(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "x{/* 1 */}"})
	root := newDefaultMaker(t, dir)

	children, err := root.Children("item")
	require.NoError(t, err)
	require.Len(t, children, 1)
	assert.Equal(t, "/* 1 */", children[0].ValueString("di"))
}

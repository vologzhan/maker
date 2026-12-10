package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// колонки — в struct (ключ) и списком во втором файле
var createAtTpl = fstest.MapFS{
	"tpl/{!item-name}/x.txt.t": {Data: []byte("type ▶Item➡Name◀ struct {\n" +
		"\tbase\n" +
		"⏩\t▶⬇Col➡Name◀ int⏪\n" +
		"⏩↵\t▶⬇Rel➡Name◀ *Rel⏪\n" +
		"}\n")},
	"tpl/{!item-name}/y.txt.t": {Data: []byte("list:\n" +
		"⏩- ▶col_name◀⏪\n" +
		"end\n")},
}

const createAtStruct = "type a struct {\n\tbase\n\tx int\n\t// manual\n\ty int\n\n\tz int\n\n\tr *Rel\n}\n"
const createAtList = "list:\n- x\n- y\n- z\nend\n"

func newCreateAtMaker(t *testing.T) (string, *Node, *Node) {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": createAtStruct, "a/y.txt": createAtList})
	root := newTplMaker(t, dir, createAtTpl)
	return dir, root, readGapItem(t, root)
}

func TestCreateChildAt(t *testing.T) {
	cases := map[string]struct {
		index        int
		wantStruct   string
		wantList     string
		wantChildren []string
	}{
		"first": {0,
			"type a struct {\n\tbase\n\tn int\n\tx int\n\t// manual\n\ty int\n\n\tz int\n\n\tr *Rel\n}\n",
			"list:\n- n\n- x\n- y\n- z\nend\n",
			[]string{"n", "x", "y", "z"}},
		"negative": {-1,
			"type a struct {\n\tbase\n\tn int\n\tx int\n\t// manual\n\ty int\n\n\tz int\n\n\tr *Rel\n}\n",
			"list:\n- n\n- x\n- y\n- z\nend\n",
			[]string{"n", "x", "y", "z"}},
		"middle": {1,
			"type a struct {\n\tbase\n\tx int\n\t// manual\n\tn int\n\ty int\n\n\tz int\n\n\tr *Rel\n}\n",
			"list:\n- x\n- n\n- y\n- z\nend\n",
			[]string{"x", "n", "y", "z"}},
		"end": {3,
			"type a struct {\n\tbase\n\tx int\n\t// manual\n\ty int\n\n\tz int\n\tn int\n\n\tr *Rel\n}\n",
			"list:\n- x\n- y\n- z\n- n\nend\n",
			[]string{"x", "y", "z", "n"}},
		"beyond end": {10,
			"type a struct {\n\tbase\n\tx int\n\t// manual\n\ty int\n\n\tz int\n\tn int\n\n\tr *Rel\n}\n",
			"list:\n- x\n- y\n- z\n- n\nend\n",
			[]string{"x", "y", "z", "n"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, root, item := newCreateAtMaker(t)

			child, err := item.CreateChildAt("col", uuid.New(), map[string]string{"name": "n"}, c.index)
			require.NoError(t, err)
			assert.Equal(t, "n", child.ValueString("name"))
			assert.Equal(t, c.wantChildren, gapNames(t, item, "col"))
			require.NoError(t, root.Flush())

			assert.Equal(t, c.wantStruct, readFile(t, filepath.Join(dir, "a", "x.txt")))
			assert.Equal(t, c.wantList, readFile(t, filepath.Join(dir, "a", "y.txt")))

			reread := readGapItem(t, newTplMaker(t, dir, createAtTpl))
			assert.Equal(t, c.wantChildren, gapNames(t, reread, "col"))
		})
	}
}

// запись перед первой в группе с пустой строкой (`⏩↵`) забирает её пустую строку
func TestCreateChildAtGap(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"blank line": {
			"type a struct {\n\tbase\n\tx int\n\n\tr *Rel\n}\n",
			"type a struct {\n\tbase\n\tx int\n\n\tn *Rel\n\tr *Rel\n}\n",
		},
		"no blank line": {
			"type a struct {\n\tbase\n\tx int\n\t// relations\n\tr *Rel\n}\n",
			"type a struct {\n\tbase\n\tx int\n\t// relations\n\tn *Rel\n\tr *Rel\n}\n",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a/x.txt": c.src, "a/y.txt": "list:\n- x\nend\n"})
			root := newTplMaker(t, dir, createAtTpl)
			item := readGapItem(t, root)

			_, err := item.CreateChildAt("rel", uuid.New(), map[string]string{"name": "n"}, 0)
			require.NoError(t, err)
			require.NoError(t, root.Flush())

			assert.Equal(t, c.want, readFile(t, filepath.Join(dir, "a", "x.txt")))
		})
	}
}

// у узла без детей CreateChildAt ведёт себя как CreateChild
func TestCreateChildAtEmpty(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a/x.txt": "type a struct {\n\tbase\n}\n", "a/y.txt": "list:\nend\n"})
	root := newTplMaker(t, dir, createAtTpl)
	item := readGapItem(t, root)

	_, err := item.CreateChildAt("col", uuid.New(), map[string]string{"name": "n"}, 0)
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "type a struct {\n\tbase\n\tn int\n}\n", readFile(t, filepath.Join(dir, "a", "x.txt")))
	assert.Equal(t, "list:\n- n\nend\n", readFile(t, filepath.Join(dir, "a", "y.txt")))
}

func TestCreateChildAtUnknownNamespace(t *testing.T) {
	_, _, item := newCreateAtMaker(t)
	_, err := item.CreateChildAt("nope", uuid.New(), nil, 0)
	assert.Error(t, err)
}

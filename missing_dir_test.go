package maker

import (
	"maps"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

// Шаблон контроллера с файлом в глубокой статической директории (как фронтенд maker-gui).
func newFrontMaker(t *testing.T, dir string) *Node {
	t.Helper()
	tpl := maps.Clone(controllerTpl)
	tpl["tpl/front/api/controller/{controller-name}.txt.t"] = &fstest.MapFile{Data: []byte("export const ▶controllerName◀ = {}\n")}

	source.Test = false
	nspace, err := template.New(tpl, "tpl")
	require.NoError(t, err)
	n, err := New(nspace, dir)
	require.NoError(t, err)
	return n
}

// Недостающие статические директории на пути к точке входа создаются вместе с узлом.
func TestCreateChildMakesMissingDirs(t *testing.T) {
	for name, existing := range map[string]map[string]string{
		"нет ни одной директории": {},
		"есть часть пути":         {"front/api/types.txt": "types\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				"controller/entity/di.txt": "package entity\n\nfunc New() {\n\tg := group(\"/api/entity\")\n\n}\n",
				"request/entity.txt":       "package request\n",
			}
			maps.Copy(files, existing)
			writeFiles(t, dir, files)

			root := newFrontMaker(t, dir)
			_, err := root.CreateChild("controller", uuid.New(), map[string]string{"name": "item", "path": "/api/item"})
			require.NoError(t, err)
			require.NoError(t, root.Flush())

			assert.Equal(t, "export const item = {}\n", readFile(t, filepath.Join(dir, "front/api/controller/item.txt")))
			for path, content := range existing {
				assert.Equal(t, content, readFile(t, filepath.Join(dir, path)))
			}
		})
	}
}

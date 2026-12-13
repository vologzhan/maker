package maker

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/template"
)

// ImportPath видит ручной импорт, псевдоним и импорт шаблона, которого в файле нет.
func TestImportPath(t *testing.T) {
	tpl, err := template.New(fstest.MapFS{
		"tpl/{!service-name}/{!entity-name}.go.t": &fstest.MapFile{Data: []byte("package shop\n\n" +
			"import \"x/util/http\"\n\n" +
			"type ▶EntityName◀ struct {\n}\n")},
	}, "tpl")
	require.NoError(t, err)

	for name, tc := range map[string]struct{ imports, want string }{
		"ручной":            {"import \"net/http\"\n\n", "net/http"},
		"псевдоним занял":   {"import http \"y/client\"\n\n", "y/client"},
		"псевдоним снял":    {"import nethttp \"net/http\"\n\n", "x/util/http"},
		"импортов нет":      {"", "x/util/http"},
		"импорт из шаблона": {"import \"x/util/http\"\n\n", "x/util/http"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, "shop"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shop/user.go"), []byte("package shop\n\n"+tc.imports+"type User struct {\n}\n"), 0o644))
			root, err := New(tpl, dir)
			require.NoError(t, err)
			services, err := root.Children("service")
			require.NoError(t, err)
			require.Len(t, services, 1)
			entities, err := services[0].Children("entity")
			require.NoError(t, err)
			require.Len(t, entities, 1)

			got, err := entities[0].ImportPath("http")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			got, err = entities[0].ImportPath("other")
			require.NoError(t, err)
			assert.Empty(t, got)

			created, err := services[0].CreateChild("entity", uuid.New(), map[string]string{"name": "item"})
			require.NoError(t, err)
			got, err = created.ImportPath("http")
			require.NoError(t, err)
			assert.Equal(t, "x/util/http", got)
		})
	}
}

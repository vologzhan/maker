package maker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

// Папка request шаблона подключена симлинком, рядом лежат `{!group-name}.go`
// и `{group-name}_factory.go`: файл user_factory.go — часть группы user, а не своя группа.
func TestSymlinkedTemplateDirPicksLongerFileTemplateFirst(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, filepath.Join(root, "shared"), map[string]string{
		"request/{!request-name}.go.t":        "package request\n\ntype ▶RequestName◀ struct{}\n",
		"request/{request-name}_factory.go.t": "package request\n\nfunc New▶RequestName◀() *▶RequestName◀ {\n\treturn &▶RequestName◀{}\n}\n",
	})
	require.NoError(t, os.MkdirAll(filepath.Join(root, "tpl"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(root, "shared", "request"), filepath.Join(root, "tpl", "request")))

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"request/user.go":         "package request\n\ntype User struct{}\n",
		"request/user_factory.go": "package request\n\nfunc NewUser() *User {\n\treturn &User{}\n}\n",
	})

	source.Test = false
	tpl, err := template.New(os.DirFS(root), "tpl")
	require.NoError(t, err)
	n, err := New(tpl, dir)
	require.NoError(t, err)

	groups := names(t, n, "request")
	assert.Len(t, groups, 1)
	assert.Contains(t, groups, "user")
}

// Симлинк на саму себя — понятная ошибка при чтении шаблона, а не зависание.
func TestSymlinkCycleIsError(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "tpl", "a"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(root, "tpl"), filepath.Join(root, "tpl", "a", "loop")))

	_, err := template.New(os.DirFS(root), "tpl")
	assert.Error(t, err)
}

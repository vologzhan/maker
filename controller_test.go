package maker

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

// Шаблон в духе контроллеров maker-gui: путь маршрута с "/" (и пустой),
// имена типов из двух вставок подряд, лишние файлы в директориях.
var controllerTpl = fstest.MapFS{
	"tpl/controller/{!controller-name}/di.txt.t": {Data: []byte("package ▶controller_name◀\n" +
		"\n" +
		"func New() {\n" +
		"\tg := group(\"▶⬇Controller➡Path≔◀\")\n" +
		"\n" +
		"⏩\tg.Add(\"▶⬇Endpoint➡Path≔◀\", ▶⬇EndpointName◀)⏪\n" +
		"}\n")},
	"tpl/controller/{!controller-name}/{endpoint-name}.txt.t": {Data: []byte("type ▶EndpointName◀ struct{}\n" +
		"\n" +
		"func (c *▶EndpointName◀) Handle(req request.▶ControllerName◀▶EndpointName◀) response.▶ControllerName◀▶EndpointName◀ {\n" +
		"}\n")},
	"tpl/request/{controller-name}.txt.t": {Data: []byte("package request\n" +
		"\n" +
		"⏩type ▶ControllerName◀▶EndpointName◀ struct {\n" +
		"}\n" +
		"⏪\n")},
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func newControllerMaker(t *testing.T, dir string) *Node {
	t.Helper()
	source.Test = false
	tpl, err := template.New(controllerTpl, "tpl")
	require.NoError(t, err)
	n, err := New(tpl, dir)
	require.NoError(t, err)
	return n
}

func childByName(t *testing.T, n *Node, nspace, name string) *Node {
	t.Helper()
	children, err := n.Children(nspace)
	require.NoError(t, err)
	for _, ch := range children {
		if ch.ValueString("name") == name {
			return ch
		}
	}
	t.Fatalf("%s %q not found", nspace, name)
	return nil
}

func names(t *testing.T, n *Node, nspace string) map[string]map[string]string {
	t.Helper()
	children, err := n.Children(nspace)
	require.NoError(t, err)
	out := map[string]map[string]string{}
	for _, ch := range children {
		out[ch.ValueString("name")] = ch.Values()
	}
	return out
}

func TestControllerTemplate(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"controller/entity/di.txt": "package entity\n\nfunc New() {\n" +
			"\tg := group(\"/api/entity\")\n\n" +
			"\tg.Add(\"/service/:service-id\", List)\n" +
			"\tg.Add(\"\", Create)\n" +
			"}\n",
		"controller/entity/list.txt": "type List struct{}\n\n" +
			"func (c *List) Handle(req request.EntityList) response.EntityList {\n\t// своё тело\n}\n",
		"controller/entity/create.txt": "type Create struct{}\n\n" +
			"func (c *Create) Handle(req request.EntityCreate) response.Success {\n}\n",
		// лишний файл в директории контроллера — не endpoint
		"controller/entity/helper.txt": "// helper\n",
		"request/entity.txt": "package request\n\n" +
			"type EntityList struct {\n\tServiceId string\n}\n\n" +
			"type EntityCreate struct {\n\tName string\n}\n",
		// лишний файл в request — не контроллер
		"request/validate.txt": "package request\n",
	})

	root := newControllerMaker(t, dir)

	controllers := names(t, root, "controller")
	assert.Len(t, controllers, 1, "validate.txt не должен стать контроллером")
	assert.Equal(t, "/api/entity", controllers["entity"]["path"])

	entity := childByName(t, root, "controller", "entity")
	endpoints := names(t, entity, "endpoint")
	assert.Len(t, endpoints, 2, "helper.txt не должен стать endpoint: %v", endpoints)
	assert.Equal(t, "/service/:service-id", endpoints["List"]["path"], "путь с / читается")
	assert.Equal(t, "", endpoints["Create"]["path"], "пустой путь читается")

	// переименование: обе вставки подряд (request.EntityList) обновляются правильно
	list := childByName(t, entity, "endpoint", "List")
	require.NoError(t, list.SetValues(map[string]string{"name": "get_all", "path": "/all"}))
	require.NoError(t, root.Flush())

	di := readFile(t, filepath.Join(dir, "controller/entity/di.txt"))
	assert.Contains(t, di, "\tg.Add(\"/all\", GetAll)\n")
	assert.Contains(t, di, "\tg.Add(\"\", Create)\n")

	req := readFile(t, filepath.Join(dir, "request/entity.txt"))
	assert.Contains(t, req, "type EntityGetAll struct {\n\tServiceId string\n}")
	assert.Contains(t, req, "type EntityCreate struct {\n\tName string\n}")

	ep := readFile(t, filepath.Join(dir, "controller/entity/get-all.txt"))
	assert.Contains(t, ep, "func (c *GetAll) Handle(req request.EntityGetAll) response.EntityGetAll {\n\t// своё тело\n}")

	// response.Success не делится по известному имени контроллера: вставки
	// отсоединены и не портят код при переименовании
	create := childByName(t, entity, "endpoint", "Create")
	require.NoError(t, create.SetValues(map[string]string{"name": "add"}))
	require.NoError(t, root.Flush())

	add := readFile(t, filepath.Join(dir, "controller/entity/add.txt"))
	assert.Contains(t, add, "func (c *Add) Handle(req request.EntityAdd) response.Success {")

	// новый endpoint и повторное чтение
	_, err := entity.CreateChild("endpoint", uuid.New(), map[string]string{"name": "archive", "path": "/:id/archive"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	reread := childByName(t, newControllerMaker(t, dir), "controller", "entity")
	endpoints = names(t, reread, "endpoint")
	assert.Len(t, endpoints, 3)
	assert.Equal(t, "/:id/archive", endpoints["Archive"]["path"])
	assert.Equal(t, "/all", endpoints["GetAll"]["path"])
}

// Файл, изменённый на диске после чтения, не перезаписывается.
func TestFlushChangedOnDisk(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"controller/entity/di.txt":   "package entity\n\nfunc New() {\n\tg := group(\"/api/entity\")\n\n\tg.Add(\"\", List)\n}\n",
		"controller/entity/list.txt": "type List struct{}\n\nfunc (c *List) Handle(req request.EntityList) response.EntityList {\n}\n",
		"request/entity.txt":         "package request\n\ntype EntityList struct {\n}\n",
	})

	root := newControllerMaker(t, dir)
	list := childByName(t, childByName(t, root, "controller", "entity"), "endpoint", "List")

	// первая запись читает все файлы endpoint
	require.NoError(t, list.SetValues(map[string]string{"name": "all"}))
	require.NoError(t, root.Flush())

	reqPath := filepath.Join(dir, "request/entity.txt")
	edited := "package request\n\ntype EntityAll struct {\n\tLimit int\n}\n"
	require.NoError(t, os.WriteFile(reqPath, []byte(edited), 0o644))

	require.NoError(t, list.SetValues(map[string]string{"name": "every"}))

	var changed *source.ErrChangedOnDisk
	require.ErrorAs(t, root.Flush(), &changed)
	assert.Equal(t, edited, readFile(t, reqPath))
	assert.FileExists(t, filepath.Join(dir, "controller/entity/all.txt"), "ни один файл не записан")
}

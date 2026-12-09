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

// Шаблон с вложенным дочерним шаблоном: на endpoint — struct, на каждое поле
// (namespace input) — строка внутри struct.
func nestedTpl() fstest.MapFS {
	tpl := maps.Clone(controllerTpl)
	tpl["tpl/request/{controller-name}.txt.t"] = &fstest.MapFile{Data: []byte("package request\n" +
		"\n" +
		"⏩type ▶ControllerName◀▶EndpointName◀ struct {\n" +
		"⏩\t▶⬇InputName◀ ▶⬇Input➡Type◀⏪\n" +
		"}\n" +
		"⏪\n")}
	return tpl
}

func newNestedMaker(t *testing.T, dir string) *Node {
	t.Helper()
	source.Test = false
	tpl, err := template.New(nestedTpl(), "tpl")
	require.NoError(t, err)
	n, err := New(tpl, dir)
	require.NoError(t, err)
	return n
}

type field struct{ name, typ string }

func inputs(t *testing.T, endpoint *Node) []field {
	t.Helper()
	children, err := endpoint.Children("input")
	require.NoError(t, err)
	out := []field{}
	for _, ch := range children {
		out = append(out, field{ch.ValueString("name"), ch.ValueString("type")})
	}
	return out
}

const nestedRequest = "package request\n\n" +
	"type EntityList struct {\n" +
	"\tServiceId string\n" +
	"\t// ручной комментарий\n" +
	"\tLimit int\n" +
	"}\n\n" +
	"func (r EntityList) Validate() error {\n" +
	"\treturn nil\n" +
	"}\n\n" +
	"type EntityCreate struct {\n" +
	"}\n"

func writeNestedService(t *testing.T, dir string) {
	t.Helper()
	writeFiles(t, dir, map[string]string{
		"controller/entity/di.txt": "package entity\n\nfunc New() {\n" +
			"\tg := group(\"/api/entity\")\n\n" +
			"\tg.Add(\"/list\", List)\n" +
			"\tg.Add(\"\", Create)\n" +
			"}\n",
		"controller/entity/list.txt":   "type List struct{}\n",
		"controller/entity/create.txt": "type Create struct{}\n",
		"request/entity.txt":           nestedRequest,
	})
}

func TestNestedTemplateRead(t *testing.T) {
	dir := t.TempDir()
	writeNestedService(t, dir)

	entity := childByName(t, newNestedMaker(t, dir), "controller", "entity")

	list := childByName(t, entity, "endpoint", "List")
	assert.Equal(t, []field{{"ServiceId", "string"}, {"Limit", "int"}}, inputs(t, list), "поля в порядке кода")

	create := childByName(t, entity, "endpoint", "Create")
	assert.Empty(t, inputs(t, create), "пустая struct")
}

func TestNestedTemplateWrite(t *testing.T) {
	dir := t.TempDir()
	writeNestedService(t, dir)
	reqPath := filepath.Join(dir, "request/entity.txt")

	root := newNestedMaker(t, dir)
	entity := childByName(t, root, "controller", "entity")
	list := childByName(t, entity, "endpoint", "List")
	create := childByName(t, entity, "endpoint", "Create")

	// создание поля во втором endpoint — строка в его struct
	_, err := create.CreateChild("input", uuid.New(), map[string]string{"name": "title", "type": "string"})
	require.NoError(t, err)
	// новое поле — в конец своей struct
	_, err = list.CreateChild("input", uuid.New(), map[string]string{"name": "offset", "type": "int"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.Equal(t, "package request\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId string\n"+
		"\t// ручной комментарий\n"+
		"\tLimit int\n"+
		"\tOffset int\n"+
		"}\n\n"+
		"func (r EntityList) Validate() error {\n"+
		"\treturn nil\n"+
		"}\n\n"+
		"type EntityCreate struct {\n"+
		"\tTitle string\n"+
		"}\n\n", readFile(t, reqPath))

	// переименование endpoint не портит поля; переименование и удаление поля
	require.NoError(t, list.SetValues(map[string]string{"name": "get_all"}))
	limit := childByName(t, list, "input", "Limit")
	require.NoError(t, limit.SetValues(map[string]string{"name": "page_size", "type": "int64"}))
	require.NoError(t, childByName(t, list, "input", "ServiceId").Delete())
	require.NoError(t, root.Flush())

	assert.Equal(t, "package request\n\n"+
		"type EntityGetAll struct {\n"+
		"\t// ручной комментарий\n"+
		"\tPageSize int64\n"+
		"\tOffset int\n"+
		"}\n\n"+
		"func (r EntityList) Validate() error {\n"+
		"\treturn nil\n"+
		"}\n\n"+
		"type EntityCreate struct {\n"+
		"\tTitle string\n"+
		"}\n\n", readFile(t, reqPath))

	// новый endpoint: пустая struct, затем поле в ней
	archive, err := entity.CreateChild("endpoint", uuid.New(), map[string]string{"name": "archive", "path": "/:id/archive"})
	require.NoError(t, err)
	_, err = entity.CreateChild("endpoint", uuid.New(), map[string]string{"name": "restore", "path": "/:id/restore"})
	require.NoError(t, err)
	_, err = archive.CreateChild("input", uuid.New(), map[string]string{"name": "id", "type": "uuid"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	reread := childByName(t, newNestedMaker(t, dir), "controller", "entity")
	assert.Equal(t, []field{{"PageSize", "int64"}, {"Offset", "int"}}, inputs(t, childByName(t, reread, "endpoint", "GetAll")))
	assert.Equal(t, []field{{"Title", "string"}}, inputs(t, childByName(t, reread, "endpoint", "Create")))
	assert.Equal(t, []field{{"Id", "uuid"}}, inputs(t, childByName(t, reread, "endpoint", "Archive")))
	assert.Empty(t, inputs(t, childByName(t, reread, "endpoint", "Restore")))

	req := readFile(t, reqPath)
	assert.Contains(t, req, "type EntityArchive struct {\n\tId uuid\n}\n")
	assert.Contains(t, req, "type EntityRestore struct {\n}\n")
}

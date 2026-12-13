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

// Go-файл request без импортов в шаблоне: импорты добавляются по типам полей.
func newImportsMaker(t *testing.T, dir string) *Node {
	t.Helper()
	tpl := maps.Clone(controllerTpl)
	delete(tpl, "tpl/request/{controller-name}.txt.t")
	tpl["tpl/request/{controller-name}.go.t"] = &fstest.MapFile{Data: []byte("package request\n" +
		"\n" +
		"⏩type ▶ControllerName◀▶EndpointName◀ struct {\n" +
		"⏩\t▶⬇InputName◀ ▶⬇Input➡TypeGo◀⏪\n" +
		"}\n" +
		"⏪\n")}

	source.Test = false
	nspace, err := template.New(tpl, "tpl")
	require.NoError(t, err)
	n, err := New(nspace, dir)
	require.NoError(t, err)
	return n
}

func writeImportsService(t *testing.T, dir, request string) {
	t.Helper()
	writeFiles(t, dir, map[string]string{
		"controller/entity/di.txt": "package entity\n\nfunc New() {\n" +
			"\tg := group(\"/api/entity\")\n\n" +
			"\tg.Add(\"/list\", List)\n" +
			"}\n",
		"controller/entity/list.txt": "type List struct{}\n",
		"request/entity.go":          request,
	})
}

func listEndpoint(t *testing.T, root *Node) *Node {
	t.Helper()
	return childByName(t, childByName(t, root, "controller", "entity"), "endpoint", "List")
}

func TestImportByTypeRemovedWhenUnused(t *testing.T) {
	dir := t.TempDir()
	writeImportsService(t, dir, "package request\n\n"+
		"import \"github.com/google/uuid\"\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId uuid.UUID\n"+
		"}\n")
	reqPath := filepath.Join(dir, "request/entity.go")

	root := newImportsMaker(t, dir)
	serviceID := childByName(t, listEndpoint(t, root), "input", "ServiceId")

	require.NoError(t, serviceID.SetValues(map[string]string{"type_go": "string"}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "package request\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId string\n"+
		"}\n", readFile(t, reqPath))

	require.NoError(t, serviceID.SetValues(map[string]string{"type_go": "uuid.UUID"}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "package request\n\n"+
		"import \"github.com/google/uuid\"\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId uuid.UUID\n"+
		"}\n", readFile(t, reqPath))
}

// Пустой список импортов читается и пишется; новое поле добавляет импорт,
// удаление последнего поля с типом — убирает.
func TestImportByTypeEmptyImports(t *testing.T) {
	dir := t.TempDir()
	writeImportsService(t, dir, "package request\n\n"+
		"type EntityList struct {\n"+
		"}\n")
	reqPath := filepath.Join(dir, "request/entity.go")

	root := newImportsMaker(t, dir)
	list := listEndpoint(t, root)

	at, err := list.CreateChild("input", uuid.New(), map[string]string{"name": "at", "type_go": "time.Time"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())
	assert.Equal(t, "package request\n\n"+
		"import \"time\"\n\n"+
		"type EntityList struct {\n"+
		"\tAt time.Time\n"+
		"}\n", readFile(t, reqPath))

	require.NoError(t, at.Delete())
	require.NoError(t, root.Flush())
	assert.Equal(t, "package request\n\n"+
		"type EntityList struct {\n"+
		"}\n", readFile(t, reqPath))
}

// Импорт, написанный руками и используемый кодом, остаётся.
func TestImportByTypeKeepsManualImports(t *testing.T) {
	dir := t.TempDir()
	writeImportsService(t, dir, "package request\n\n"+
		"import (\n"+
		"\t\"fmt\"\n\n"+
		"\t\"github.com/google/uuid\"\n"+
		")\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId uuid.UUID\n"+
		"}\n\n"+
		"func (r EntityList) String() string {\n"+
		"\treturn fmt.Sprint(r.ServiceId)\n"+
		"}\n")
	reqPath := filepath.Join(dir, "request/entity.go")

	root := newImportsMaker(t, dir)
	serviceID := childByName(t, listEndpoint(t, root), "input", "ServiceId")

	require.NoError(t, serviceID.SetValues(map[string]string{"type_go": "int"}))
	require.NoError(t, root.Flush())
	assert.Equal(t, "package request\n\n"+
		"import (\n"+
		"\t\"fmt\"\n"+
		")\n\n"+
		"type EntityList struct {\n"+
		"\tServiceId int\n"+
		"}\n\n"+
		"func (r EntityList) String() string {\n"+
		"\treturn fmt.Sprint(r.ServiceId)\n"+
		"}\n", readFile(t, reqPath))
}

// Импорт одной строкой в шаблоне: строка шаблона после него читается из файла, переименование
// узла меняет её (раньше она склеивалась с импортом и оставалась обычным текстом).
func TestLineAfterSingleLineImportRenamed(t *testing.T) {
	dir := t.TempDir()
	source.Test = false
	nspace, err := template.New(fstest.MapFS{
		"tpl/entity/{!entity-name}.go.t": &fstest.MapFile{Data: []byte("package entity\n\n" +
			"import \"github.com/uptrace/bun\"\n\n" +
			"type ▶EntityName◀ struct {\n" +
			"\tbun.BaseModel `bun:\"table:▶⬇Entity➡NameDb◀\"`\n" +
			"}\n")},
	}, "tpl")
	require.NoError(t, err)
	root, err := New(nspace, dir)
	require.NoError(t, err)

	src := func(name, table string) string {
		return "package entity\n\nimport \"github.com/uptrace/bun\"\n\n" +
			"type " + name + " struct {\n\tbun.BaseModel `bun:\"table:" + table + "\"`\n}\n"
	}
	writeFiles(t, dir, map[string]string{"entity/user.go": src("User", "user")})

	childByName(t, root, "entity", "user").mustSetValues(t, map[string]string{"name": "account", "name_db": "account"})
	root.mustFlush(t)

	assert.NoFileExists(t, filepath.Join(dir, "entity/user.go"))
	assert.Equal(t, src("Account", "account"), readFile(t, filepath.Join(dir, "entity/account.go")))
}

// Импорт шаблона, который не записан в файле, не восстанавливается, если его имя (http)
// занято импортом файла net/http: второй http в файле не появляется.
func TestRestoredImportSkipsTakenName(t *testing.T) {
	dir := t.TempDir()
	writeImportsService(t, dir, "package request\n\n"+
		"import \"net/http\"\n\n"+
		"type EntityList struct {\n}\n\n"+
		"var _ http.Request\n")
	reqPath := filepath.Join(dir, "request/entity.go")

	tpl := maps.Clone(controllerTpl)
	delete(tpl, "tpl/request/{controller-name}.txt.t")
	tpl["tpl/request/{controller-name}.go.t"] = &fstest.MapFile{Data: []byte("package request\n\n" +
		"import \"x/util/http\"\n\n" +
		"⏩type ▶ControllerName◀▶EndpointName◀ struct {\n" +
		"⏩\t▶⬇InputName◀ ▶⬇Input➡TypeGo◀⏪\n" +
		"}\n" +
		"⏪\n" +
		"var _ http.Request\n")}
	source.Test = false
	nspace, err := template.New(tpl, "tpl")
	require.NoError(t, err)
	root, err := New(nspace, dir)
	require.NoError(t, err)

	list := listEndpoint(t, root)
	_, err = list.CreateChild("input", uuid.New(), map[string]string{"name": "id", "type_go": "string"})
	require.NoError(t, err)
	require.NoError(t, root.Flush())

	assert.NotContains(t, readFile(t, reqPath), "x/util/http")
}

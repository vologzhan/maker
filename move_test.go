package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// группа — struct'ы в одном файле (ключ), фабрики с произвольным телом — в другом;
// в строке фабрики есть вставка имени группы
var moveTpl = fstest.MapFS{
	"tpl/api/{!group-name}.go.t": {Data: []byte("package api\n" +
		"\n" +
		"⏩type ▶⬇DtoName◀ struct {\n" +
		"⏩\t▶⬇FieldName◀ ▶⬇Field➡Type◀⏪\n" +
		"}\n" +
		"⏪\n")},
	"tpl/api/{group-name}_factory.go.t": {Data: []byte("package api\n" +
		"\n" +
		"import \"example.com/util/log\"\n" +
		"\n" +
		"⏩// ▶GroupName◀Group: ▶DtoName◀\n" +
		"func New▶DtoName◀(▶⬇Dto➡Params≔◀) *▶DtoName◀ {\n" +
		"▶☰Dto➡Body≔\treturn nil◀\n" +
		"}\n" +
		"⏪\n")},
	"tpl/other/{!other-name}.txt.t": {Data: []byte("⏩- ▶⬇DtoName◀⏪\n")},
}

const (
	moveUser = "package api\n\n" +
		"type First struct {\n\tA int\n}\n\n" +
		"type Second struct {\n\tB int\n\t// manual comment\n\tA string\n}\n\n" +
		"type Third struct {\n}\n"
	moveUserFactory = "package api\n\n" +
		"import \"strings\"\n\n" +
		"// UserGroup: First\nfunc NewFirst() *First {\n\treturn nil\n}\n\n" +
		"// UserGroup: Second\nfunc NewSecond(a string) *Second {\n\t// manual body\n\n\treturn &Second{A: strings.ToUpper(a)}\n}\n\n" +
		"// UserGroup: Third\nfunc NewThird() *Third {\n\treturn nil\n}\n"
	moveOrder        = "package api\n\ntype Item struct {\n}\n"
	moveOrderFactory = "package api\n\n// OrderGroup: Item\nfunc NewItem() *Item {\n\treturn nil\n}\n"

	movedFactory = "func NewSecond(a string) *Second {\n\t// manual body\n\n\treturn &Second{A: strings.ToUpper(a)}\n}\n"
)

type moveFixture struct {
	dir         string
	root        *Node
	user, order *Node
	second      *Node
}

// newMoveFixture: files заменяют файлы по умолчанию; пустое содержимое — файла нет.
func newMoveFixture(t *testing.T, files map[string]string) moveFixture {
	t.Helper()
	all := map[string]string{
		"api/user.go":          moveUser,
		"api/user_factory.go":  moveUserFactory,
		"api/order.go":         moveOrder,
		"api/order_factory.go": moveOrderFactory,
		"other/x.txt":          "- Q\n",
	}
	for name, content := range files {
		all[name] = content
		if content == "" {
			delete(all, name)
		}
	}
	f := moveFixture{dir: t.TempDir()}
	writeFiles(t, f.dir, all)
	f.root = newTplMaker(t, f.dir, moveTpl)
	f.user = childByName(t, f.root, "group", "user")
	f.order = childByName(t, f.root, "group", "order")
	f.second = childByName(t, f.user, "dto", "Second")
	return f
}

func (f moveFixture) read(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(f.dir, "api", name))
}

// requireUnchanged — запись после отказа ничего не меняет в файлах и дереве.
func (f moveFixture) requireUnchanged(t *testing.T, want map[string]string) {
	t.Helper()
	assert.Same(t, f.user, f.second.Parent())
	assert.Equal(t, []string{"First", "Second", "Third"}, gapNames(t, f.user, "dto"))
	assert.Equal(t, []string{"Item"}, gapNames(t, f.order, "dto"))
	require.NoError(t, f.root.Flush())
	for name, content := range want {
		assert.Equal(t, content, f.read(t, name), name)
	}
}

func TestMove(t *testing.T) {
	f := newMoveFixture(t, nil)
	id := f.second.Id()
	fields, err := f.second.Children("field")
	require.NoError(t, err)
	fieldID := fields[0].Id()

	require.NoError(t, f.second.Move(f.order))

	assert.Equal(t, id, f.second.Id())
	assert.Same(t, f.order, f.second.Parent())
	assert.Equal(t, []string{"First", "Third"}, gapNames(t, f.user, "dto"))
	assert.Equal(t, []string{"Item", "Second"}, gapNames(t, f.order, "dto"))
	fields, err = f.second.Children("field")
	require.NoError(t, err)
	assert.Equal(t, fieldID, fields[0].Id())

	require.NoError(t, f.root.Flush())

	assert.Equal(t, "package api\n\ntype First struct {\n\tA int\n}\n\ntype Third struct {\n}\n", f.read(t, "user.go"))
	assert.Equal(t, "package api\n\n"+
		"// UserGroup: First\nfunc NewFirst() *First {\n\treturn nil\n}\n\n"+
		"// UserGroup: Third\nfunc NewThird() *Third {\n\treturn nil\n}\n", f.read(t, "user_factory.go"))
	assert.Equal(t, "package api\n\ntype Item struct {\n}\n\n"+
		"type Second struct {\n\tB int\n\t// manual comment\n\tA string\n}\n", f.read(t, "order.go"))
	assert.Equal(t, "package api\n\nimport (\n\t\"strings\"\n)\n\n"+
		"// OrderGroup: Item\nfunc NewItem() *Item {\n\treturn nil\n}\n\n"+
		"// OrderGroup: Second\n"+movedFactory, f.read(t, "order_factory.go"))

	root := newTplMaker(t, f.dir, moveTpl)
	order := childByName(t, root, "group", "order")
	assert.Equal(t, []string{"Item", "Second"}, gapNames(t, order, "dto"))
	second := childByName(t, order, "dto", "Second")
	assert.Equal(t, []string{"B", "A"}, gapNames(t, second, "field"))
	assert.Equal(t, []string{"First", "Third"}, gapNames(t, childByName(t, root, "group", "user"), "dto"))
}

// перенесённые записи следуют за именем нового родителя, а не старого
func TestMoveThenRename(t *testing.T) {
	f := newMoveFixture(t, nil)
	require.NoError(t, f.second.Move(f.order))

	require.NoError(t, f.order.SetValues(map[string]string{"name": "orders"}))
	require.NoError(t, f.user.SetValues(map[string]string{"name": "users"}))
	require.NoError(t, f.second.SetValues(map[string]string{"name": "moved"}))
	require.NoError(t, f.root.Flush())

	factory := f.read(t, "orders_factory.go")
	assert.Contains(t, factory, "// OrdersGroup: Moved\nfunc NewMoved(a string) *Moved {\n\t// manual body\n")
	assert.Contains(t, f.read(t, "orders.go"), "type Moved struct {\n\tB int\n\t// manual comment\n")
	assert.Contains(t, f.read(t, "users_factory.go"), "// UsersGroup: First\n")
}

// туда и обратно: записи снова в исходных файлах, последними
func TestMoveBack(t *testing.T) {
	f := newMoveFixture(t, nil)
	require.NoError(t, f.second.Move(f.order))
	require.NoError(t, f.root.Flush())
	require.NoError(t, f.second.Move(f.user))
	require.NoError(t, f.root.Flush())

	assert.Equal(t, []string{"First", "Third", "Second"}, gapNames(t, f.user, "dto"))
	assert.Equal(t, moveOrder, f.read(t, "order.go"))
	assert.Equal(t, moveOrderFactory, f.read(t, "order_factory.go"))
	assert.Contains(t, f.read(t, "user_factory.go"), "\"strings\"\n")
	assert.Contains(t, f.read(t, "user_factory.go"), "// UserGroup: Second\n"+movedFactory)
}

func TestMoveBetweenUnsavedParents(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"api/z.go": moveOrder, "api/z_factory.go": moveOrderFactory})
	root := newTplMaker(t, dir, moveTpl)
	from, err := root.CreateChild("group", uuid.New(), map[string]string{"name": "from"})
	require.NoError(t, err)
	to, err := root.CreateChild("group", uuid.New(), map[string]string{"name": "to"})
	require.NoError(t, err)
	dto, err := from.CreateChild("dto", uuid.New(), map[string]string{
		"name": "user", "params": "n int", "body": "\tlog.Print(n)\n\treturn &User{}"})
	require.NoError(t, err)
	_, err = dto.CreateChild("field", uuid.New(), map[string]string{"name": "a", "type": "int"})
	require.NoError(t, err)

	require.NoError(t, dto.Move(to))
	require.NoError(t, root.Flush())

	read := func(name string) string { return readFile(t, filepath.Join(dir, "api", name)) }
	assert.Equal(t, "package api\n", read("from.go"))
	assert.Equal(t, "package api\n", read("from_factory.go"))
	assert.Equal(t, "package api\n\ntype User struct {\n\tA int\n}\n", read("to.go"))
	assert.Equal(t, "package api\n\nimport \"example.com/util/log\"\n\n"+
		"// ToGroup: User\nfunc NewUser(n int) *User {\n\tlog.Print(n)\n\treturn &User{}\n}\n", read("to_factory.go"))
}

func TestMoveSameParent(t *testing.T) {
	f := newMoveFixture(t, nil)
	require.NoError(t, f.second.Move(f.user))
	f.requireUnchanged(t, map[string]string{"user.go": moveUser, "user_factory.go": moveUserFactory})
}

func TestMoveRejected(t *testing.T) {
	const usesLog = "\treturn nil\n}\n"
	logFactory := func(imp, group, name string) string {
		return "package api\n\nimport \"" + imp + "\"\n\n// " + group + "Group: " + name +
			"\nfunc New" + name + "() *" + name + " {\n\tlog.Print()\n" + usesLog
	}
	cases := map[string]struct {
		files  map[string]string
		parent func(f moveFixture) *Node
	}{
		"namespace of another parent": {nil, func(f moveFixture) *Node { return childByName(t, f.root, "other", "x") }},
		"parent without namespace":    {nil, func(f moveFixture) *Node { return f.root }},
		"nil parent":                  {nil, func(moveFixture) *Node { return nil }},
		// первая запись нашла бы место, вторая — нет
		"no factory file": {map[string]string{"api/order_factory.go": ""}, func(f moveFixture) *Node { return f.order }},
		"import name used by both files": {map[string]string{
			"api/user_factory.go":  logFactory("log", "User", "Second"),
			"api/order_factory.go": logFactory("example.com/util/log", "Order", "Item"),
		}, func(f moveFixture) *Node { return f.order }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newMoveFixture(t, c.files)
			before := map[string]string{"user.go": moveUser, "order.go": moveOrder, "user_factory.go": f.read(t, "user_factory.go")}

			require.Error(t, f.second.Move(c.parent(f)))

			f.requireUnchanged(t, before)
		})
	}
}

// узел-файл и корень не переносятся
func TestMoveUnsupportedNode(t *testing.T) {
	f := newMoveFixture(t, nil)
	assert.Error(t, f.root.Move(f.user))

	dir := t.TempDir()
	src := "package a\n\nfunc New() {\n\tg := group(\"/a\")\n\n\tg.Add(\"/list\", List)\n}\n"
	writeFiles(t, dir, map[string]string{
		"controller/a/di.txt": src, "controller/a/list.txt": "type List struct{}\n",
		"controller/b/di.txt": "package b\n\nfunc New() {\n\tg := group(\"/b\")\n\n}\n",
	})
	root := newControllerMaker(t, dir)
	list := childByName(t, childByName(t, root, "controller", "a"), "endpoint", "List")

	require.ErrorContains(t, list.Move(childByName(t, root, "controller", "b")), "file")
	require.NoError(t, root.Flush())
	assert.Equal(t, src, readFile(t, filepath.Join(dir, "controller/a/di.txt")))
}

// имя импорта занято в новом файле, но используется только в одном из двух:
// остаётся импорт, который нужен коду
func TestMoveImportNameTaken(t *testing.T) {
	const order = "// OrderGroup: Item\nfunc NewItem() *Item {\n\treturn nil\n}\n\n"
	second := func(body string) string {
		return "Group: Second\nfunc NewSecond() *Second {\n" + body + "\treturn nil\n}\n"
	}
	cases := map[string]struct{ user, order, want string }{
		"used by moved": {
			"package api\n\nimport \"log\"\n\n// User" + second("\tlog.Print()\n"),
			"package api\n\n" + order,
			"package api\n\nimport \"log\"\n\n" + order + "// Order" + second("\tlog.Print()\n"),
		},
		"used by target": {
			"package api\n\nimport \"log\"\n\nvar _ = log.Print\n\n// User" + second(""),
			"package api\n\nimport \"example.com/util/log\"\n\nvar _ = log.X\n\n" + order,
			"package api\n\nimport \"example.com/util/log\"\n\nvar _ = log.X\n\n" + order + "// Order" + second(""),
		},
		"side effect import stays": {
			"package api\n\nimport _ \"embed\"\n\n// User" + second(""),
			"package api\n\n" + order,
			"package api\n\n" + order + "// Order" + second(""),
		},
		"alias": {
			"package api\n\nimport stdlog \"log\"\n\n// User" + second("\tstdlog.Print()\n"),
			"package api\n\nimport \"example.com/util/log\"\n\nvar _ = log.X\n\n" + order,
			"package api\n\nimport (\n\tstdlog \"log\"\n\n\t\"example.com/util/log\"\n)\n\nvar _ = log.X\n\n" + order +
				"// Order" + second("\tstdlog.Print()\n"),
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newMoveFixture(t, map[string]string{"api/user_factory.go": c.user, "api/order_factory.go": c.order})
			require.NoError(t, f.second.Move(f.order))
			require.NoError(t, f.root.Flush())
			assert.Equal(t, c.want, f.read(t, "order_factory.go"))
		})
	}
}

// вложенная запись (поле) переезжает в struct другого узла, в том числе в том же файле
func TestMoveNested(t *testing.T) {
	f := newMoveFixture(t, nil)
	field := childByName(t, f.second, "field", "A")

	require.NoError(t, field.Move(childByName(t, f.user, "dto", "Third")))
	require.NoError(t, f.root.Flush())

	assert.Equal(t, "package api\n\n"+
		"type First struct {\n\tA int\n}\n\n"+
		"type Second struct {\n\tB int\n\t// manual comment\n}\n\n"+
		"type Third struct {\n\tA string\n}\n", f.read(t, "user.go"))
}

// запись, ставшая первой в группе `⏩↵`, получает пустую строку перед собой
func TestMoveGap(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a/x.txt": "type a struct {\n\tbase\n\tx int\n\t// tight\n\tr *Rel\n}\n",
		"b/x.txt": "type b struct {\n\tbase\n\ty int\n}\n",
	})
	root := newTplMaker(t, dir, gapTpl)
	rel := childByName(t, childByName(t, root, "item", "a"), "rel", "r")

	require.NoError(t, rel.Move(childByName(t, root, "item", "b")))
	require.NoError(t, root.Flush())

	assert.Equal(t, "type a struct {\n\tbase\n\tx int\n\t// tight\n}\n", readFile(t, filepath.Join(dir, "a/x.txt")))
	assert.Equal(t, "type b struct {\n\tbase\n\ty int\n\n\tr *Rel\n}\n", readFile(t, filepath.Join(dir, "b/x.txt")))
}

// запись-импорт переезжает вместе с остальными записями узла и остаётся связанной с ним
func TestMoveImportEntry(t *testing.T) {
	tpl := fstest.MapFS{"tpl/{!group-name}.go.t": {Data: []byte("package di\n\n" +
		"import (\n\t\"fmt\"\n⏩\t\"example.com/▶dto_name◀\"⏪\n)\n\n" +
		"var _ = fmt.Print\n\n" +
		"⏩var _ = ▶⬇dto_name◀.New⏪\n")}}
	file := func(names ...string) string {
		out := "package di\n\nimport (\n\t\"fmt\"\n"
		for i, n := range names {
			if i == 0 {
				out += "\n"
			}
			out += "\t\"example.com/" + n + "\"\n"
		}
		out += ")\n\nvar _ = fmt.Print\n\n"
		for _, n := range names {
			out += "var _ = " + n + ".New\n"
		}
		return out
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": file("one", "two"), "b.go": file("six")})
	root := newTplMaker(t, dir, tpl)
	two := childByName(t, childByName(t, root, "group", "a"), "dto", "two")

	require.NoError(t, two.Move(childByName(t, root, "group", "b")))
	require.NoError(t, root.Flush())
	assert.Equal(t, file("one"), readFile(t, filepath.Join(dir, "a.go")))
	assert.Equal(t, file("six", "two"), readFile(t, filepath.Join(dir, "b.go")))

	require.NoError(t, two.SetValues(map[string]string{"name": "zed"}))
	require.NoError(t, root.Flush())
	assert.Equal(t, file("six", "zed"), readFile(t, filepath.Join(dir, "b.go")))
}

// файл без ключа читается при переносе; вставки, значение которых не определилось
// (Shared — не имя группы и колонки), остаются исходным текстом
func TestMoveUnreadFileAndUnknownInserts(t *testing.T) {
	tpl := fstest.MapFS{
		"tpl/{!item-name}/x.txt.t": {Data: []byte("head\n⏩- ▶⬇ColName◀⏪\n")},
		"tpl/{!item-name}/y.txt.t": {Data: []byte("list\n⏩▶ColName◀: ▶ItemName◀▶ColName◀⏪\n")},
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a/x.txt": "head\n- One\n- Two\n", "a/y.txt": "list\nOne: AOne\nTwo: Shared\n",
		"b/x.txt": "head\n- Six\n", "b/y.txt": "list\nSix: BSix\n",
	})
	root := newTplMaker(t, dir, tpl)
	a, b := childByName(t, root, "item", "a"), childByName(t, root, "item", "b")

	require.NoError(t, childByName(t, a, "col", "One").Move(b))
	require.NoError(t, childByName(t, a, "col", "Two").Move(b))
	require.NoError(t, root.Flush())

	assert.Equal(t, "head\n", readFile(t, filepath.Join(dir, "a/x.txt")))
	assert.Equal(t, "list\n", readFile(t, filepath.Join(dir, "a/y.txt")))
	assert.Equal(t, "head\n- Six\n- One\n- Two\n", readFile(t, filepath.Join(dir, "b/x.txt")))
	assert.Equal(t, "list\nSix: BSix\nOne: BOne\nTwo: Shared\n", readFile(t, filepath.Join(dir, "b/y.txt")))
	assert.Equal(t, []string{"Six", "One", "Two"}, gapNames(t, b, "col"))
}

// в одном из файлов нового родителя нет места для записи: не меняется ни один файл
func TestMoveNoPlace(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a/x.txt": "type a struct {\n\tbase\n\tx int\n}\n", "a/y.txt": "list:\n- x\nend\n",
		"b/x.txt": "type b struct {\n\tbase\n}\n", "b/y.txt": "manual\n",
	}
	writeFiles(t, dir, files)
	root := newTplMaker(t, dir, createAtTpl)
	a := childByName(t, root, "item", "a")

	require.Error(t, childByName(t, a, "col", "x").Move(childByName(t, root, "item", "b")))

	assert.Equal(t, []string{"x"}, gapNames(t, a, "col"))
	require.NoError(t, root.Flush())
	for name, content := range files {
		assert.Equal(t, content, readFile(t, filepath.Join(dir, name)), name)
	}
}

package source

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/template"
)

func parseTestFile(t *testing.T, tplContent, src string) *File {
	t.Helper()

	tpl, err := template.New(fstest.MapFS{
		"tpl/{!controller-name}/{endpoint-name}.txt.t": {Data: []byte("x\n")},
		"tpl/{!controller-name}/request.txt.t":         {Data: []byte(tplContent)},
	}, "tpl")
	require.NoError(t, err)

	var tplFile *template.File
	for _, dir := range tpl.Entrypoints[0].(*template.Dir).Items {
		for _, item := range dir.(*template.Dir).Items {
			if f, ok := item.(*template.File); ok && len(f.Name) == 1 && isWord(f.Name[0], "request.txt") {
				tplFile = f
			}
		}
	}
	require.NotNil(t, tplFile)

	file := &File{Template: tplFile}
	require.NoError(t, parseContent([]byte(src), file))

	return file
}

func isWord(n template.Node, v string) bool {
	w, ok := n.(*template.Word)
	return ok && w.Value == v
}

func entries(file *File) []*Template {
	var out []*Template
	for _, n := range file.Content {
		if tpl, ok := n.(*Template); ok && tpl.Template.Entry {
			out = append(out, tpl)
		}
	}
	return out
}

func entryNames(file *File) []string {
	var out []string
	for _, e := range entries(file) {
		for _, item := range e.Items {
			if ins, ok := item.(*Insert); ok && ins.Template.Name == "name" {
				out = append(out, ins.Value)
			}
		}
	}
	return out
}

const multilineTpl = "package request\n" +
	"\n" +
	"// maker:keep-requests\n" +
	"⏩type ▶EndpointName◀ struct {\n" +
	"}\n" +
	"⏪\n"

func TestParseMultilineEntry(t *testing.T) {
	src := "package request\n" +
		"\n" +
		"// maker:keep-requests\n" +
		"type GetActive struct {\n" +
		"\tId   int    `json:\"id\"`\n" +
		"\n" +
		"\tName string `json:\"name\"`\n" +
		"}\n" +
		"\n" +
		"type Archive struct {\n" +
		"}\n" +
		"\n" +
		"// хвост файла\n"

	file := parseTestFile(t, multilineTpl, src)

	assert.Equal(t, src, concat(file.Content), "текст должен восстанавливаться без потерь")
	assert.Equal(t, []string{"GetActive", "Archive"}, entryNames(file))

	first := concat(entries(file)[0].Items)
	assert.Contains(t, first, "\tName string `json:\"name\"`", "произвольное тело сохраняется внутри шаблона")
}

func TestParseMultilineEntryRename(t *testing.T) {
	src := "package request\n" +
		"\n" +
		"// maker:keep-requests\n" +
		"type GetActive struct {\n" +
		"\tId int\n" +
		"}\n" +
		"\n"

	file := parseTestFile(t, multilineTpl, src)

	for _, item := range entries(file)[0].Items {
		if ins, ok := item.(*Insert); ok && ins.Template.Name == "name" {
			ins.Value = "get_all"
		}
	}

	assert.Equal(t, "package request\n\n// maker:keep-requests\ntype GetAll struct {\n\tId int\n}\n\n", concat(file.Content))
}

func TestParseMultilineEntryWithoutTail(t *testing.T) {
	tpl := "package request\n" +
		"\n" +
		"⏩type ▶EndpointName◀ struct {\n" +
		"}⏪\n" +
		"// end\n"
	src := "package request\n" +
		"\n" +
		"type A struct {\n" +
		"\tX int\n" +
		"}\n" +
		"type B struct {\n" +
		"}\n" +
		"// end\n"

	file := parseTestFile(t, tpl, src)

	assert.Equal(t, src, concat(file.Content))
	assert.Equal(t, []string{"A", "B"}, entryNames(file))
}

func TestSplitEntryToLines(t *testing.T) {
	w := func(v string) template.Node { return &template.Word{Value: v} }
	lf := func(n int) template.Node { return &template.LineFeed{Value: n} }

	nodes := func(lines []*templateLine) [][]template.Node {
		var out [][]template.Node
		for _, l := range lines {
			out = append(out, l.nodes)
		}
		return out
	}

	lines, tail := splitEntryToLines([]template.Node{w("a"), lf(2), w("b"), lf(1)})
	assert.Equal(t, [][]template.Node{{w("a")}, {w("b")}}, nodes(lines))
	assert.Equal(t, 1, tail)

	lines, tail = splitEntryToLines([]template.Node{w("a")})
	assert.Equal(t, [][]template.Node{{w("a")}}, nodes(lines))
	assert.Equal(t, 0, tail)

	// вложенный дочерний шаблон — отдельная строка, даже без перевода строки после него
	inner := &template.Template{Items: []template.Node{w("x")}, Entry: true}
	lines, tail = splitEntryToLines([]template.Node{w("a"), lf(1), inner, w("b"), lf(1)})
	assert.Equal(t, [][]template.Node{{w("a")}, {w("x")}, {w("b")}}, nodes(lines))
	assert.Equal(t, inner, lines[1].tplEntry)
	assert.Nil(t, lines[0].tplEntry)
	assert.Equal(t, 1, tail)
}

func TestParseMultilineEntryTailAtEOF(t *testing.T) {
	src := "package request\n" +
		"\n" +
		"// maker:keep-requests\n" +
		"type A struct {\n" +
		"}\n"

	file := parseTestFile(t, multilineTpl, src)

	assert.Equal(t, src+"\n", concat(file.Content), "хвост шаблона достраивается, чтобы следующий элемент не встал вплотную")
}

func TestParseSkipsMissingTemplateLine(t *testing.T) {
	tpl := "package ▶controller_name◀\n" +
		"\n" +
		"import (\n" +
		"\t\"a\"\n" +
		"\t\"b\"\n" +
		")\n" +
		"\n" +
		"func New() {\n" +
		"\tg := group(\"▶⬇Controller➡Path≔◀\")\n" +
		"}\n"
	src := "package entity\n" +
		"\n" +
		"import (\n" +
		"\t\"a\"\n" +
		")\n" +
		"\n" +
		"func New() {\n" +
		"\tg := group(\"/api/entity\")\n" +
		"}\n"

	file := parseTestFile(t, tpl, src)

	var path string
	for _, n := range file.Content {
		if ins, ok := n.(*Insert); ok && ins.Template.Name == "path" {
			path = ins.Value
		}
	}
	assert.Equal(t, "/api/entity", path, "строки после отсутствующего импорта сопоставляются")
	assert.Equal(t, src, concat(file.Content), "исходник не меняется")
}

func TestParseNestedEntry(t *testing.T) {
	tpl := "package request\n" +
		"\n" +
		"⏩type ▶EndpointName◀ struct {\n" +
		"⏩\t// ▶InputName◀\n" +
		"\t▶InputName◀ int⏪\n" +
		"}\n" +
		"⏪\n"
	src := "package request\n" +
		"\n" +
		"type A struct {\n" +
		"\t// B\n" +
		"\tB int\n" +
		"\n" +
		"\t// C\n" +
		"\tC int\n" +
		"}\n" +
		"\n" +
		"func (a A) M() {\n" +
		"}\n" +
		"\n" +
		"type D struct {\n" +
		"}\n" +
		"\n"

	file := parseTestFile(t, tpl, src)

	assert.Equal(t, src, concat(file.Content), "исходник выводится без изменений")
	require.Len(t, entries(file), 2)

	var inner []*Template
	for _, item := range entries(file)[0].Items {
		if tpl, ok := item.(*Template); ok && tpl.Template.Entry {
			inner = append(inner, tpl)
		}
	}
	require.Len(t, inner, 2, "две многострочные записи вложенного шаблона")
	assert.Equal(t, "\t// C\n\tC int\n", inner[1].String())
}

// Записи второго дочернего шаблона узнаются и без записей первого,
// и после них; строка-маркер отличает их от записей первого.
func TestParseNextEntry(t *testing.T) {
	tpl := "package request\n" +
		"\n" +
		"⏩type ▶EndpointName◀ struct {\n" +
		"}\n" +
		"⏪\n" +
		"⏩// dto\n" +
		"type ▶EndpointName◀ struct {\n" +
		"}\n" +
		"⏪\n"
	for name, src := range map[string]string{
		"после записей": "package request\n\ntype A struct {\n}\n\n// dto\ntype B struct {\n}\n\n",
		"без записей":   "package request\n\n// dto\ntype B struct {\n}\n\n",
	} {
		file := parseTestFile(t, tpl, src)
		assert.Equal(t, src, concat(file.Content), name)

		var dto []string
		for _, e := range entries(file) {
			if e.Template == file.Template.Content[len(file.Template.Content)-1] {
				dto = append(dto, e.String())
			}
		}
		assert.Equal(t, []string{"// dto\ntype B struct {\n}\n\n"}, dto, name)
	}
}

package maker

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

// Файл endpoint упоминает имя сервиса в импорте и лежит в папке контроллера: при удалении
// сервис дочитывает его как свой путь, а разбирать его нужно через контроллер (вставка
// в импорте — внутри блока импортов, а не прямо в файле).
var serviceTpl = fstest.MapFS{
	"tpl/{!service-name}/{!}controller/di.go.t": {Data: []byte(
		"package controller\n\nimport (\n⏩\t▶controller_name◀ \"▶service-name◀/controller/▶controller-name◀\"⏪\n)\n\nfunc New() {\n⏩\t▶controller_name◀.New()⏪\n}\n")},
	"tpl/{!service-name}/{!}controller/{!controller-name}/di.go.t": {Data: []byte(
		"package ▶controller_name◀\n\nfunc New() {\n⏩\tadd(\"▶⬇Endpoint➡Path≔◀\", ▶⬇EndpointName◀{})⏪\n}\n")},
	"tpl/{!service-name}/{!}controller/{!controller-name}/{endpoint-name}.go.t": {Data: []byte(
		"package ▶controller_name◀\n\nimport (\n\t\"▶service-name◀/request\"\n)\n\ntype ▶EndpointName◀ struct{ r request.R }\n")},
}

func TestDeleteServiceWithNestedEntries(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"shop/controller/di.go":           "package controller\n\nimport (\n\titem \"shop/controller/item\"\n)\n\nfunc New() {\n\titem.New()\n}\n",
		"shop/controller/item/di.go":      "package item\n\nfunc New() {\n\tadd(\"/list\", List{})\n\tadd(\"/archive\", Archive{})\n}\n",
		"shop/controller/item/list.go":    "package item\n\nimport (\n\t\"shop/request\"\n)\n\ntype List struct{ r request.R }\n",
		"shop/controller/item/archive.go": "package item\n\nimport (\n\t\"shop/request\"\n)\n\ntype Archive struct{ r request.R }\n",
	})
	source.Test = false
	tpl, err := template.New(serviceTpl, "tpl")
	require.NoError(t, err)
	root, err := New(tpl, dir)
	require.NoError(t, err)

	services, err := root.Children("service")
	require.NoError(t, err)
	require.Len(t, services, 1)

	require.NoError(t, services[0].Delete())
	require.NoError(t, services[0].Flush())

	assert.NoDirExists(t, filepath.Join(dir, "shop"))
	services, err = root.Children("service")
	require.NoError(t, err)
	assert.Empty(t, services)
}

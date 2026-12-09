package template

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Шаблон: ключ-папка {!service-name} в корне, в той же папке ключ-файл .env.t (namespace service),
// внутри ключ-папки — подпапка {!}controller без имени. Путь ключа подпапки идёт от ближайшего
// предока-ключа (папка {!service-name}, а не последний ключ service — файл .env.t) вниз к подпапке.
func TestKeyDirAfterKeyFile(t *testing.T) {
	fsys := fstest.MapFS{
		"{!service-name}/.env.t":                  {Data: []byte("HTTP_PORT=▶⬇Service➡HttpPort≔8080◀\n")},
		"{!service-name}/{!}controller/item.go.t": {Data: []byte("package controller\n")},
	}

	root, err := New(fsys, "")
	require.NoError(t, err)

	// корневой ключ path, затем папка сервиса, затем подпапка controller
	require.Len(t, root.Keys, 1)
	pathKey, ok := root.Keys[0].(*Dir)
	require.True(t, ok)
	serviceDir, ok := pathKey.NextInKeyPath.(*Dir)
	require.True(t, ok, "путь ключа продолжается папкой сервиса")
	controller, ok := serviceDir.NextInKeyPath.(*Dir)
	require.True(t, ok, "путь ключа заканчивается подпапкой {!}controller")
	assert.Equal(t, "controller", fsName(controller))
	assert.Nil(t, controller.NextInKeyPath)
}

// Без ключа-предка у {!}-узла — понятная паника с именем, а не nil dereference.
func TestKeyWithoutKeyAncestorPanicsWithMessage(t *testing.T) {
	nspace := &Namespace{Name: "service", Values: map[string]bool{}}
	folder := &Dir{Name: []Node{&key{}, &Word{Value: "controller"}}}

	assert.PanicsWithValue(t,
		`template: key {!}-folder "controller" has no key ancestor in namespace "service"`,
		func() { addKeyForce(nspace, folder) })
}

package source

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	slicesHelper "github.com/vologzhan/maker-common/slices"
	"github.com/vologzhan/maker/template"
)

type (
	Dir struct {
		Template *template.Dir
		Parent   *Dir
		Name     []Stringer
		Items    []Fs
		RealName string
		Status   FsStatus
	}
	File struct {
		Template *template.File
		Parent   *Dir
		Name     []Stringer
		Content  []Stringer
		RealName string
		Status   FsStatus
		// Original — содержимое файла на диске на момент чтения или последней
		// записи: перед записью сверяется с диском, чтобы не затереть чужие правки
		Original []byte
	}
	Template struct {
		Template *template.Template
		Parent   Node
		Items    []Stringer
		// Gap — пустые строки перед записью, если она первая в группе
		// (шаблон `⏩↵`): у новой записи — из шаблона, у прочитанной первой —
		// сколько их было в исходнике
		Gap int
	}
	Insert struct {
		Template *template.Insert
		Parent   Node
		Value    string
		Items    []Stringer
		// Detached — значение вставки не удалось определить (например, две вставки
		// подряд без известного значения); такая вставка не обновляется
		Detached bool
	}
	Imports struct {
		Template *template.Imports
		Parent   *File
		Items    []*Import
	}
	Import struct {
		Template *template.Import
		Parent   *Imports
		Name     []Stringer
		Alias    []Stringer
		// Restored — импорт из шаблона, которого нет в файле (удалён как
		// неиспользуемый): пишется, а неиспользуемый снова убирается при записи
		Restored bool
	}
	Word struct {
		Template *template.Word
		Parent   Node
		Value    string
	}
	LineFeed struct {
		Template *template.LineFeed
		Parent   Node
		Value    int
	}
	Separator struct {
		Template *template.Separator
		Parent   Node
		Value    string
	}
)

type Node interface {
	GetTemplate() template.Node
	GetParent() Node
}

func (n *Dir) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *File) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Template) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Insert) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Imports) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Import) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Word) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *LineFeed) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}
func (n *Separator) GetTemplate() template.Node {
	if n.Template == nil {
		return nil
	}
	return n.Template
}

func (n *Dir) GetParent() Node       { return n.Parent }
func (n *File) GetParent() Node      { return n.Parent }
func (n *Template) GetParent() Node  { return n.Parent }
func (n *Insert) GetParent() Node    { return n.Parent }
func (n *Imports) GetParent() Node   { return n.Parent }
func (n *Import) GetParent() Node    { return n.Parent }
func (n *Word) GetParent() Node      { return n.Parent }
func (n *LineFeed) GetParent() Node  { return n.Parent }
func (n *Separator) GetParent() Node { return n.Parent }

func GetChildren(n Node) []Node {
	var children []Node
	switch n := n.(type) {
	case *Dir:
		for _, child := range n.Name {
			children = append(children, child)
		}
		for _, child := range n.Items {
			children = append(children, child)
		}
	case *File:
		for _, child := range n.Name {
			children = append(children, child)
		}
		for _, child := range n.Content {
			children = append(children, child)
		}
	case *Template:
		for _, child := range n.Items {
			children = append(children, child)
		}
	case *Insert:
		for _, child := range n.Items {
			children = append(children, child)
		}
	case *Imports:
		for _, child := range n.Items {
			children = append(children, child)
		}
	case *Import:
		for _, child := range n.Name {
			children = append(children, child)
		}
		for _, child := range n.Alias {
			children = append(children, child)
		}
	}

	return children
}

func FindChildByTemplate(src Node, tpl template.Node) Node {
	nearestNode, path := findNearestNodeAndPath(src, tpl)
	if len(path) > 0 {
		return nil
	}
	fs, ok := nearestNode.(Fs)
	if ok && fs.GetFsStatus() < FsStatusNotChanged {
		return nil
	}

	return nearestNode
}

func findNearestNodeAndPath(src Node, tpl template.Node) (Node, []template.Node) {
	var path []template.Node
	for ; tpl != nil; tpl = tpl.Parent() {
		if tpl != src.GetTemplate() {
			path = append(path, tpl)
			continue
		}

		slices.Reverse(path)

		for i, p := range path {
			var child Node

			switch src := src.(type) {
			case *Dir:
				for _, node := range src.Items {
					if node.GetTemplate() == p {
						child = node
						break
					}
				}
			case *File:
				for _, node := range src.Content {
					if node.GetTemplate() == p {
						child = node
						break
					}
				}
			default:
				panic(fmt.Sprintf("source: findChildByTemplate: unexpected parent node type '%T'", src))
			}

			if child == nil {
				return src, path[i:]
			}
			src = child
		}
	}

	return src, nil
}

func (n *Insert) SetValue(v string) error {
	n.Value = v

	fs, err := upToFsNode(n)
	if err != nil {
		return err
	}

	if fs.GetFsStatus() == FsStatusNotChanged {
		fs.SetFsStatus(FsStatusChanged)
	}

	if n.Template.Name != "type_go" {
		return nil
	}

	file, ok := fs.(*File)
	if !ok {
		return errors.New("source: Insert.SetValue: expected file node")
	}

	var imports *Imports
	for _, node := range file.Content {
		imports, ok = node.(*Imports)
		if ok {
			break
		}
	}

	if imports == nil {
		return errors.New("source: Insert.SetValue: not found node imports")
	}

	imports.AddImportByTypeGo(n.Value)

	return nil
}

// NameTaken — имя занято импортом этого файла (псевдоним или последний сегмент пути).
func (n *Imports) NameTaken(name string) bool {
	for _, imp := range n.Items {
		if importName(concat(imp.Alias), concat(imp.Name)) == name {
			return true
		}
	}
	return false
}

// ImportPath — путь импорта файла, доступного в коде под именем name; пусто — такого нет.
func ImportPath(file *File, name string) string {
	imports := fileImports(file)
	if imports == nil {
		return ""
	}
	for _, imp := range imports.Items {
		if imp.codeName() == name {
			return concat(imp.Name)
		}
	}
	return ""
}

// importName — псевдоним, если он есть, иначе последний сегмент пути импорта.
func importName(alias, path string) string {
	if alias != "" {
		return alias
	}
	return path[strings.LastIndex(path, "/")+1:]
}

func (n *Imports) AddImportByTypeGo(typeGo string) {
	var nameInImport string
	switch typeGo {
	case "uuid.UUID":
		nameInImport = "github.com/google/uuid"
	case "time.Time":
		nameInImport = "time"
	case "json.RawMessage":
		nameInImport = "encoding/json"
	default:
		return
	}

	for _, i := range n.Items {
		if nameInImport == concat(i.Name) {
			return
		}
	}

	imp := &Import{Parent: n, Name: make([]Stringer, 1)}

	imp.Name[0] = &Word{
		nil,
		imp,
		nameInImport,
	}

	n.Items = append(n.Items, imp)
}

// NotInFile — узел создан из шаблона при чтении, в файле его нет: внутри
// условной строки без значения или восстановленного импорта.
func NotInFile(n Node) bool {
	for p := n.GetParent(); p != nil; p = p.GetParent() {
		switch p := p.(type) {
		case *Insert:
			if p.Template.Line && p.Value == "" {
				return true
			}
		case *Import:
			return p.Restored
		case Fs:
			return false
		}
	}
	return false
}

func DeleteNode(n Node) error {
	if fs, ok := n.(Fs); ok {
		switch fs.GetFsStatus() {
		case FsStatusNotRead, FsStatusNotExist:
			return nil
		case FsStatusNew:
			parentDir := fs.GetParentDir()
			parentDir.Items = slicesHelper.Delete(parentDir.Items, fs)
		default:
			fs.SetFsStatus(FsStatusDeleted)
		}
		return nil
	}

	switch parent := n.GetParent().(type) {
	case *Imports:
		parent.Items = slicesHelper.Delete(parent.Items, n.(*Import))
	case *Template:
		parent.Items = slicesHelper.Delete(parent.Items, n.(Stringer))
	case *File:
		parent.Content = slicesHelper.Delete(parent.Content, n.(Stringer))
	default:
		return fmt.Errorf("source: DeleteNode: unexpected node type '%T'", n)
	}

	fs, err := upToFsNode(n)
	if err != nil {
		return err
	}

	if fs.GetFsStatus() == FsStatusNotChanged {
		fs.SetFsStatus(FsStatusChanged)
	}

	return nil
}

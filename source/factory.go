package source

import (
	"fmt"
	"slices"

	"github.com/vologzhan/maker/template"
)

func New(tpl *template.Dir, path string) *Dir {
	dir := &Dir{tpl, nil, make([]Stringer, 1), nil, path, FsStatusNotRead}
	dir.Name[0] = &Insert{Template: tpl.Name[0].(*template.Insert), Parent: dir, Value: path}

	return dir
}

func CreateEntry(tpl template.Node, parent Node) (Node, error) {
	entry := createNodeRecursive(tpl, parent, false)

	err := addEntryToParent(entry, parent)
	if err != nil {
		return nil, err
	}

	return entry, nil
}

// CreateEntryBefore создаёт запись дочернего шаблона перед записью before
// того же родителя; before nil или у другого родителя — как CreateEntry.
func CreateEntryBefore(tpl template.Node, parent Node, before Node) (Node, error) {
	if before == nil || before.GetParent() != parent {
		return CreateEntry(tpl, parent)
	}

	entry := createNodeRecursive(tpl, parent, false)
	switch parent := parent.(type) {
	case *File:
		parent.Content = insertBefore(parent.Content, entry.(Stringer), before)
	case *Template:
		parent.Items = insertBefore(parent.Items, entry.(Stringer), before)
	case *Imports:
		i := slices.Index(parent.Items, before.(*Import))
		parent.Items = slices.Insert(parent.Items, i, entry.(*Import))
	default:
		if err := addEntryToParent(entry, parent); err != nil {
			return nil, err
		}
	}

	return entry, nil
}

// insertBefore вставляет запись перед before. Если before была первой в
// группе с пустыми строками (`⏩↵`), они переходят к новой записи.
func insertBefore(items []Stringer, child Stringer, before Node) []Stringer {
	i := slices.IndexFunc(items, func(s Stringer) bool { return Node(s) == before })
	if t, ok := child.(*Template); ok {
		if b, ok := before.(*Template); ok && isFirstEntry(items, i, b.Template) {
			t.Gap = b.Gap
		}
	}

	return slices.Insert(items, i, child)
}

func addEntryToParent(child, parent Node) error {
	switch parent := parent.(type) {
	case nil:
		// nothing
	case *Dir:
		parent.Items = append(parent.Items, child.(Fs))
	case *Imports:
		parent.Items = append(parent.Items, child.(*Import))
	case *File:
		content, err := insertEntry(parent.Template.Content, parent.Content, child.(Stringer))
		if err != nil {
			return err
		}
		parent.Content = content
	case *Template:
		// вложенный дочерний шаблон
		items, err := insertEntry(parent.Template.Items, parent.Items, child.(Stringer))
		if err != nil {
			return err
		}
		parent.Items = items
	default:
		return fmt.Errorf("source: addEntryToParent: unexpected parent node type '%T'", parent)
	}

	return nil
}

// insertEntry вставляет дочерний шаблон после последней записи того же шаблона,
// а если записей нет — после ближайшего предшествующего ему в шаблоне узла,
// который есть в исходнике (например, после записей другого дочернего шаблона).
func insertEntry(tplItems []template.Node, items []Stringer, child Stringer) ([]Stringer, error) {
	pos, err := entryPosition(tplItems, items, child.GetTemplate())
	if err != nil {
		return nil, err
	}
	return slices.Insert(items, pos, child), nil
}

// entryPosition — позиция новой записи шаблона tpl среди items, см. insertEntry.
func entryPosition(tplItems []template.Node, items []Stringer, tpl template.Node) (int, error) {
	var tplPrev []template.Node // ближайший — первым
	for _, n := range tplItems {
		if n == tpl {
			break
		}
		if _, ok := n.(*template.LineFeed); !ok {
			tplPrev = append([]template.Node{n}, tplPrev...)
		}
	}

	for _, want := range append([]template.Node{tpl}, tplPrev...) {
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].GetTemplate() != want {
				continue
			}

			pos := i + 1
			if _, ok := items[i].(*Template); !ok && want != tpl && pos < len(items) {
				if _, ok := items[pos].(*LineFeed); ok {
					pos++ // вставка после перевода строки
				}
			}

			return pos, nil
		}
	}

	if len(tplPrev) == 0 {
		return 0, nil // перед записями в шаблоне ничего нет
	}

	return 0, fmt.Errorf("source: addEntryToParent: in file no found place to insert node")
}

func createNodeRecursive(tpl template.Node, parent Node, skipEntry bool) Node {
	switch tpl := tpl.(type) {
	case *template.Dir:
		if tpl.Entry && skipEntry {
			return nil
		}
		parentDir, _ := parent.(*Dir)
		src := &Dir{
			tpl,
			parentDir,
			nil,
			nil,
			"",
			FsStatusNew,
		}
		for _, tpl := range tpl.Name {
			if newNode := createNodeRecursive(tpl, src, true); newNode != nil {
				src.Name = append(src.Name, newNode.(Stringer))
			}
		}
		for _, tpl := range tpl.Items {
			srcItem := createNodeRecursive(tpl, src, true)
			if srcItem == nil {
				continue
			}
			src.Items = append(src.Items, srcItem.(Fs))
		}
		return src
	case *template.File:
		if tpl.Entry && skipEntry {
			return nil
		}
		src := &File{
			Template: tpl,
			Parent:   parent.(*Dir),
			Status:   FsStatusNew,
		}
		for _, tpl := range tpl.Name {
			if newNode := createNodeRecursive(tpl, src, true); newNode != nil {
				src.Name = append(src.Name, newNode.(Stringer))
			}
		}
		for _, tpl := range tpl.Content {
			if newNode := createNodeRecursive(tpl, src, true); newNode != nil {
				src.Content = append(src.Content, newNode.(Stringer))
			}
		}
		return src
	case *template.Template:
		if tpl.Entry && skipEntry {
			return nil
		}
		src := &Template{Template: tpl, Parent: parent, Gap: tpl.Gap}
		for _, tpl := range tpl.Items {
			// вложенный дочерний шаблон создаётся вместе со своим узлом
			if newNode := createNodeRecursive(tpl, src, true); newNode != nil {
				src.Items = append(src.Items, newNode.(Stringer))
			}
		}
		return src
	case *template.Insert:
		src := &Insert{Template: tpl, Parent: parent}
		if len(tpl.Items) > 0 {
			for _, tpl := range tpl.Items {
				src.Items = append(src.Items, createNodeRecursive(tpl, src, true).(Stringer))
			}
		}
		return src
	case *template.Imports:
		src := &Imports{Template: tpl, Parent: parent.(*File), Items: nil}
		for _, tpl := range tpl.Items {
			srcItem := createNodeRecursive(tpl, src, true)
			if srcItem == nil {
				continue
			}
			src.Items = append(src.Items, srcItem.(*Import))
		}
		return src
	case *template.Import:
		if tpl.Entry && skipEntry {
			return nil
		}
		src := &Import{Template: tpl, Parent: parent.(*Imports)}
		for _, tpl := range tpl.Name {
			src.Name = append(src.Name, createNodeRecursive(tpl, src, true).(Stringer))
		}
		for _, tpl := range tpl.Alias {
			src.Alias = append(src.Alias, createNodeRecursive(tpl, src, true).(Stringer))
		}
		return src
	case *template.Word:
		return &Word{tpl, parent, tpl.Value}
	case *template.LineFeed:
		return &LineFeed{tpl, parent, tpl.Value}
	case *template.Separator:
		return &Separator{tpl, parent, tpl.Value}
	default:
		panic(fmt.Sprintf("source: createNodeRecursive: unexpected node type '%T'", tpl))
	}
}

// CreatePath создаёт в исходнике недостающие директории на пути от src к шаблону
// директории tpl и возвращает её. Создаются только статические директории
// (имя без вставок, не точка входа дочернего шаблона), без содержимого.
func CreatePath(src Fs, tpl *template.Dir) (*Dir, error) {
	if _, err := Read(src, tpl); err != nil {
		return nil, err
	}

	nearest, path := findNearestNodeAndPath(src, tpl)
	dir, ok := nearest.(*Dir)
	if !ok {
		return nil, fmt.Errorf("source: CreatePath: unexpected parent node type '%T'", nearest)
	}

	for d := dir; d != nil && d != src; d = d.Parent {
		if d.Status != FsStatusNotExist {
			continue
		}
		name, err := staticDirName(d.Template, d)
		if err != nil {
			return nil, err
		}
		d.Name, d.Status = name, FsStatusNew
	}

	for _, p := range path {
		dirTpl, ok := p.(*template.Dir)
		if !ok {
			return nil, fmt.Errorf("source: CreatePath: unexpected template node type '%T'", p)
		}
		child := &Dir{dirTpl, dir, nil, nil, "", FsStatusNew}
		name, err := staticDirName(dirTpl, child)
		if err != nil {
			return nil, err
		}
		child.Name = name
		dir.Items = append(dir.Items, child)
		dir = child
	}

	return dir, nil
}

// staticDirName — имя статической директории из шаблона; у директории со вставкой
// в имени или точки входа имя без значений не построить — ошибка.
func staticDirName(tpl *template.Dir, dir *Dir) ([]Stringer, error) {
	if tpl.Entry {
		return nil, fmt.Errorf("source: CreatePath: directory is an entry of a child template")
	}

	var name []Stringer
	for _, n := range tpl.Name {
		word, ok := n.(*template.Word)
		if !ok {
			return nil, fmt.Errorf("source: CreatePath: directory name is not static")
		}
		name = append(name, &Word{word, dir, word.Value})
	}

	return name, nil
}

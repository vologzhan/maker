package source

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/vologzhan/maker/template"
)

// CheckMove — запись entry можно перенести в parent: это запись внутри файла, для неё
// есть место, и имена импортов, которые ей нужны, не заняты. Ничего не меняет.
func CheckMove(entry, parent Node) error {
	if _, ok := entry.(Fs); ok {
		return fmt.Errorf("source: Move: file or directory '%s' cannot be moved", entry.(Fs).GetRealName())
	}
	if err := checkPlace(entry.GetTemplate(), parent); err != nil {
		return err
	}

	from, to := fileImports(entry), fileImports(parent)
	if from == nil || to == nil {
		return nil
	}
	for _, imp := range from.Items {
		taken := to.conflict(imp)
		if taken != nil && usesImport(entry.(Stringer).String(), imp) && usesImport(concat(to.Parent.Content), taken) {
			return fmt.Errorf("source: Move: import name '%s' in file '%s' is taken by '%s', required '%s'",
				imp.codeName(), to.Parent.GetName(), concat(taken.Name), concat(imp.Name))
		}
	}

	return nil
}

// Move переносит запись файла в parent — после последней записи того же шаблона — вместе с
// импортами старого файла, которых нет в новом. Содержимое записи не меняется.
func Move(entry, parent Node) error {
	if err := CheckMove(entry, parent); err != nil {
		return err
	}

	copyImports(entry, parent)

	if err := DeleteNode(entry); err != nil {
		return err
	}
	switch entry := entry.(type) {
	case *Template:
		entry.Parent = parent
		entry.Gap = entry.Template.Gap
	case *Import:
		entry.Parent = parent.(*Imports)
	}
	if err := addEntryToParent(entry, parent); err != nil {
		return err
	}

	fs, err := upToFsNode(parent)
	if err != nil {
		return err
	}
	if fs.GetFsStatus() == FsStatusNotChanged {
		fs.SetFsStatus(FsStatusChanged)
	}

	return nil
}

// checkPlace — в parent есть место для записи шаблона tpl.
func checkPlace(tpl template.Node, parent Node) error {
	var err error
	switch parent := parent.(type) {
	case *File:
		_, err = entryPosition(parent.Template.Content, parent.Content, tpl)
	case *Template:
		_, err = entryPosition(parent.Template.Items, parent.Items, tpl)
	}
	return err
}

// copyImports добавляет в файл parent импорты файла entry, которых в нём нет; лишние
// уберёт запись. Импорты `_` и `.` не копируются: запись их не убирает. Занятое имя
// переходит к новому импорту, только если он нужен записи entry.
func copyImports(entry, parent Node) {
	from, to := fileImports(entry), fileImports(parent)
	if from == nil || to == nil || from == to {
		return
	}

	for _, imp := range from.Items {
		name := imp.codeName()
		if name == "_" || name == "." || to.has(imp) {
			continue
		}
		if taken := to.conflict(imp); taken != nil {
			if !usesImport(entry.(Stringer).String(), imp) {
				continue
			}
			to.Items = slices.DeleteFunc(to.Items, func(i *Import) bool { return i == taken })
		}
		to.Items = append(to.Items, imp.staticCopy(to))
	}
}

// staticCopy — импорт с тем же текстом, не связанный с шаблоном.
func (n *Import) staticCopy(parent *Imports) *Import {
	out := &Import{Parent: parent}
	out.Name = []Stringer{&Word{nil, out, concat(n.Name)}}
	if len(n.Alias) > 0 {
		out.Alias = []Stringer{&Word{nil, out, concat(n.Alias)}}
	}
	return out
}

// codeName — имя, которым импорт доступен в коде.
func (n *Import) codeName() string {
	return importName(concat(n.Alias), concat(n.Name))
}

// has — есть импорт с тем же путём и именем.
func (n *Imports) has(imp *Import) bool {
	return slices.ContainsFunc(n.Items, func(i *Import) bool {
		return i.codeName() == imp.codeName() && concat(i.Name) == concat(imp.Name)
	})
}

// conflict — импорт другого пути, который занимает имя imp; nil — имя свободно.
func (n *Imports) conflict(imp *Import) *Import {
	for _, i := range n.Items {
		if i.codeName() == imp.codeName() && concat(i.Name) != concat(imp.Name) {
			return i
		}
	}
	return nil
}

// usesImport — в тексте есть обращение к импорту (`name.X`).
func usesImport(text string, imp *Import) bool {
	return regexp.MustCompile(`(^|[^\w.])` + regexp.QuoteMeta(imp.codeName()) + `\.`).MatchString(text)
}

// fileImports — импорты файла, в котором лежит n; nil — в файле их нет.
func fileImports(n Node) *Imports {
	fs, err := upToFsNode(n)
	if err != nil {
		return nil
	}
	file, ok := fs.(*File)
	if !ok {
		return nil
	}
	for _, item := range file.Content {
		if imports, ok := item.(*Imports); ok {
			return imports
		}
	}
	return nil
}

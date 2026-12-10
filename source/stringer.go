package source

import (
	"fmt"
	"strings"

	"github.com/vologzhan/maker/template"
)

type Stringer interface {
	Node
	fmt.Stringer
}

func (n *Word) String() string      { return n.Value }
func (n *Separator) String() string { return n.Value }
func (n *LineFeed) String() string  { return strings.Repeat("\n", n.Value) }

func (n *Template) String() string {
	if n.Template.Entry {
		if endsWithOwnLine(n.Items) {
			// перевод строки последней строки принадлежит блочной вставке
			return concat(n.Items)
		}
		return fmt.Sprintf("%s\n", concat(n.Items))
	}
	if templateHasValue(n) {
		return concat(n.Items)
	}

	return ""
}

// endsWithOwnLine — последняя непустая строка узлов — блочная вставка или
// условная строка: свой перевод строки они выводят сами.
func endsWithOwnLine(items []Stringer) bool {
	for i := len(items) - 1; i >= 0; i-- {
		if _, ok := items[i].(*LineFeed); ok {
			continue
		}
		ins, ok := items[i].(*Insert)
		return ok && ins.Template != nil && (ins.Template.Block || ins.Template.Line)
	}
	return false
}

func templateHasValue(n Node) bool {
	for _, child := range GetChildren(n) {
		if childIns, ok := child.(*Insert); ok && childIns.Value != "" {
			return true
		}

		if templateHasValue(child) {
			return true
		}
	}

	return false
}

func (n *Insert) String() string {
	if n.Detached {
		// значение не определено: исходный текст выводится как есть
		return n.Value
	}

	if n.Template.Block {
		if n.Value == "" {
			return ""
		}
		return n.Value + "\n"
	}

	if n.Template.Func != nil {
		return n.Template.Func(n.Value)
	}

	if len(n.Template.Items) > 0 {
		if n.Value == "" {
			return ""
		}
		if n.Template.Line {
			return concat(n.Items) + "\n"
		}
		return concat(n.Items)
	}

	return n.Value
}

func (n *Imports) String() string {
	if len(n.Items) == 0 {
		return ""
	}
	if len(n.Items) == 1 {
		return fmt.Sprintf("import %s\n", n.Items[0].String())
	}

	buf := strings.Builder{}
	for _, item := range n.Items {
		buf.WriteString(fmt.Sprintf("\t%s\n", item.String()))
	}

	return fmt.Sprintf("import (\n%s)\n", buf.String())
}

func (n *Import) String() string {
	if len(n.Alias) > 0 {
		return fmt.Sprintf("%s \"%s\"", concat(n.Alias), concat(n.Name))
	}
	return fmt.Sprintf("\"%s\"", concat(n.Name))
}

func concat(nodes []Stringer) string {
	buf := strings.Builder{}
	for i, node := range nodes {
		text := node.String()
		if t, ok := node.(*Template); ok && t.Gap > 0 && text != "" && isFirstEntry(nodes, i, t.Template) {
			buf.WriteString(strings.Repeat("\n", t.Gap))
		}
		buf.WriteString(text)
	}
	return buf.String()
}

// isFirstEntry — запись шаблона tpl на позиции i первая в группе: ближайший
// перед ней узел, не перевод строки, — не запись того же шаблона.
// Условные записи без значения (их нет в файле) пропускаются.
func isFirstEntry(nodes []Stringer, i int, tpl *template.Template) bool {
	for i--; i >= 0; i-- {
		if _, ok := nodes[i].(*LineFeed); ok {
			continue
		}
		if nodes[i].GetTemplate() != tpl {
			return true
		}
		if !tpl.Cond || nodes[i].String() != "" {
			return false
		}
	}
	return true
}

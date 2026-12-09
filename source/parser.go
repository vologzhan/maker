package source

import (
	"fmt"
	"github.com/vologzhan/maker/template"
	"regexp"
	"strings"
)

const (
	stateBase = iota
	stateExpectedImport
	stateInImport
)

type templateLine struct {
	nodes    []template.Node
	imports  *template.Imports
	tplEntry *template.Template
	next     *templateLine

	// многострочный дочерний шаблон: непустые строки шаблона по порядку
	// (entryLines[0] == nodes) и число пустых строк в его конце
	entryLines [][]template.Node
	entryTail  int
}

// entryState — разбор многострочного дочернего шаблона.
// Строки исходника, не совпавшие с очередной строкой шаблона, считаются
// произвольным телом и сохраняются внутри дочернего шаблона.
type entryState struct {
	src     *Template
	tplLine *templateLine
	next    int // индекс следующей ожидаемой строки шаблона
	tail    int // сколько ещё пустых строк забрать после последней строки
}

// handle обрабатывает строку исходника; false — строка не относится к шаблону.
func (e *entryState) handle(value string) (bool, error) {
	if e.next < len(e.tplLine.entryLines) {
		e.src.Items = append(e.src.Items, &LineFeed{nil, e.src, 1})

		if value != "" {
			line, matched, err := parse(value, e.tplLine.entryLines[e.next], e.src)
			if err != nil {
				return false, err
			}
			e.src.Items = append(e.src.Items, line...)
			if matched {
				e.next++
				if e.next == len(e.tplLine.entryLines) {
					e.tail = e.tplLine.entryTail
				}
			}
		}

		return true, nil
	}

	if value == "" && e.tail > 0 {
		e.src.Items = append(e.src.Items, &LineFeed{nil, e.src, 1})
		e.tail--
		return true, nil
	}

	return false, nil
}

// finish достраивает пустые строки в конце дочернего шаблона, если файл
// закончился раньше них: иначе следующий добавленный элемент встанет вплотную.
func (e *entryState) finish() {
	if e.next < len(e.tplLine.entryLines) {
		return
	}
	for ; e.tail > 0; e.tail-- {
		e.src.Items = append(e.src.Items, &LineFeed{nil, e.src, 1})
	}
}

func (e *entryState) done() bool {
	return e.next == len(e.tplLine.entryLines) && e.tail == 0
}

type sourceLine struct {
	value string
	next  *sourceLine
	index int
}

func parseContent(content []byte, file *File) error {
	srcLine := splitSrcToLines(content)
	tplLine := splitTplToLines(file.Template.Content)
	var buf []string
	state := stateBase
	var entry *entryState
	found := make(map[*templateLine]*sourceLine)

	for ; srcLine != nil; srcLine = srcLine.next {
		// пустая строка после завершающего "\n" — артефакт разбиения на строки:
		// перевод строки уже добавлен вместе с предыдущей строкой
		if srcLine.next == nil && srcLine.value == "" {
			if entry != nil {
				entry.finish()
			}
			break
		}

		if entry != nil {
			handled, err := entry.handle(srcLine.value)
			if err != nil {
				return err
			}
			if handled {
				if entry.done() {
					entry = nil
				}
				continue
			}
			entry = nil
		}

		// строка шаблона, которой нет во всём оставшемся исходнике (например,
		// неиспользуемый импорт), пропускается: иначе разбор останавливается на ней
		if srcLine.value != "" && state == stateBase {
			for tplLine != nil && tplLine.tplEntry == nil && tplLine.imports == nil && len(tplLine.nodes) > 0 {
				found, err := tplLineInRest(srcLine, tplLine, file, found)
				if err != nil {
					return err
				}
				if found {
					break
				}
				tplLine = tplLine.next
			}
		}

		if tplLine == nil {
			var tail []string
			for ; srcLine != nil; srcLine = srcLine.next {
				tail = append(tail, srcLine.value)
			}
			file.Content = append(file.Content, &Word{nil, file, strings.Join(tail, "\n")})

			break
		}
		if srcLine.value == "" {
			file.Content = append(file.Content, &LineFeed{nil, file, 1})
			continue
		}

		if tplLine.imports != nil && state == stateBase {
			state = stateExpectedImport
		}

		switch state {
		case stateBase:
		case stateExpectedImport:
			if !strings.HasPrefix(srcLine.value, "import") {
				err := parseImports(nil, tplLine.imports, file)
				if err != nil {
					return err
				}
				tplLine = tplLine.next
				state = stateBase
				break
			} else if strings.HasSuffix(srcLine.value, "(") {
				state = stateInImport
				continue
			} else {
				srcImp := strings.TrimPrefix(srcLine.value, "import")
				srcImp = strings.TrimSpace(srcImp)
				err := parseImports([]string{srcImp}, tplLine.imports, file)
				if err != nil {
					return err
				}
				tplLine = tplLine.next
				state = stateBase
				continue
			}
		case stateInImport:
			srcImp := strings.TrimSpace(srcLine.value)
			if srcImp == "" {
				continue
			}
			if srcImp != ")" {
				buf = append(buf, srcImp)
				continue
			}
			err := parseImports(buf, tplLine.imports, file)
			if err != nil {
				return err
			}
			buf = nil
			tplLine = tplLine.next
			state = stateBase
			continue
		}

		line, matched, err := parse(srcLine.value, tplLine.nodes, file)
		if err != nil {
			return err
		}

		if matched && tplLine.tplEntry != nil {
			src := &Template{tplLine.tplEntry, file, line}
			file.Content = append(file.Content, src)

			if len(tplLine.entryLines) > 1 || tplLine.entryTail > 0 {
				entry = &entryState{src, tplLine, 1, tplLine.entryTail}
				if len(tplLine.entryLines) > 1 {
					entry.tail = 0
				}
			}
			continue
		}
		if matched {
			file.Content = append(file.Content, append(line, &LineFeed{nil, file, 1})...)
			tplLine = tplLine.next
			continue
		}
		if tplLine.tplEntry != nil && tplLine.next != nil {
			next := tplLine.next
			line, matched, err := parse(srcLine.value, next.nodes, file)
			if err != nil {
				return err
			}
			if matched {
				file.Content = append(file.Content, append(line, &LineFeed{nil, file, 1})...)
				tplLine = next.next
				continue
			}
		}
		file.Content = append(file.Content, append(line, &LineFeed{nil, file, 1})...)
	}

	return nil
}

// tplLineInRest — строка шаблона совпадает с текущей или одной из следующих
// строк исходника. Найденная позиция запоминается в found.
func tplLineInRest(src *sourceLine, tpl *templateLine, file *File, found map[*templateLine]*sourceLine) (bool, error) {
	if pos, ok := found[tpl]; ok && pos.index >= src.index {
		return true, nil
	}

	for cur := src; cur != nil; cur = cur.next {
		if cur.value == "" {
			continue
		}
		_, matched, err := parse(cur.value, tpl.nodes, file)
		if err != nil {
			return false, err
		}
		if matched {
			found[tpl] = cur
			return true, nil
		}
	}

	return false, nil
}

func splitSrcToLines(content []byte) *sourceLine {
	lines := strings.Split(string(content), "\n")

	var first *sourceLine
	var prev *sourceLine

	for i, line := range lines {
		cur := &sourceLine{value: line, index: i}
		if prev != nil {
			prev.next = cur
		}
		if first == nil {
			first = cur
		}
		prev = cur
	}

	return first
}

func splitTplToLines(content []template.Node) *templateLine {
	zeroLine := &templateLine{}
	prev := zeroLine
	var buf []template.Node
	var imps *template.Imports

	for _, node := range content {
		switch n := node.(type) {
		case *template.LineFeed:
			if len(buf) > 0 || imps != nil {
				prev = newTemplateLine(buf, prev, imps, nil)
				buf = nil
				imps = nil
			}
			continue
		case *template.Imports:
			imps = n
			continue
		case *template.Template:
			if n.Entry {
				lines, tail := splitEntryToLines(n.Items)
				prev = newTemplateLine(lines[0], prev, nil, n)
				prev.entryLines = lines
				prev.entryTail = tail
				continue
			}
		}

		buf = append(buf, node)
	}

	if len(buf) > 0 || imps != nil {
		prev = newTemplateLine(buf, prev, imps, nil)
	}

	return zeroLine.next
}

// splitEntryToLines делит дочерний шаблон на непустые строки
// и считает пустые строки в его конце.
func splitEntryToLines(items []template.Node) ([][]template.Node, int) {
	var lines [][]template.Node
	var cur []template.Node
	tail := 0

	for _, item := range items {
		lf, ok := item.(*template.LineFeed)
		if !ok {
			cur = append(cur, item)
			tail = 0
			continue
		}

		// перевод строки после последней строки тоже считается пустой строкой:
		// Template.String сам добавляет "\n" в конец дочернего шаблона
		if len(cur) > 0 {
			lines = append(lines, cur)
			cur = nil
			tail = lf.Value
		} else {
			tail += lf.Value
		}
	}

	if len(cur) > 0 {
		lines = append(lines, cur)
		tail = 0
	}

	if len(lines) == 0 {
		lines = [][]template.Node{nil}
	}

	return lines, tail
}

func newTemplateLine(nodes []template.Node, prev *templateLine, imps *template.Imports, tplEntry *template.Template) *templateLine {
	tplLine := &templateLine{nodes: nodes, imports: imps, tplEntry: tplEntry}
	if prev != nil {
		prev.next = tplLine
	}
	return tplLine
}

func parseImports(imps []string, tpl *template.Imports, f *File) error {
	srcImps := &Imports{tpl, f, nil}
	f.Content = append(f.Content, srcImps)
	f.Content = append(f.Content, &LineFeed{nil, f, 1})

	for i := range imps {
		imps[i] = strings.Replace(imps[i], "\"", "", 2)
	}

	tplImps := getSortedTplImports(tpl)

	for _, imp := range imps {
		nameAndAlias := strings.Split(imp, " ")

		var name string
		var alias string
		if len(nameAndAlias) == 2 {
			name = nameAndAlias[1]
			alias = nameAndAlias[0]
		} else {
			name = nameAndAlias[0]
		}

		srcImp := &Import{nil, srcImps, nil, nil}
		srcImps.Items = append(srcImps.Items, srcImp)

		for i, tplImp := range tplImps {
			srcName, matched, err := parse(name, tplImp.Name, srcImp)
			if err != nil {
				return err
			}
			if !matched {
				continue
			}

			srcImp.Template = tplImp
			srcImp.Name = srcName

			if !tplImp.Entry {
				tplImps = append(tplImps[:i], tplImps[i+1:]...)
			}

			if len(alias) > 0 {
				srcAlias, _, err := parse(alias, tplImp.Alias, srcImp)
				if err != nil {
					return err
				}
				srcImp.Alias = srcAlias
			}

			break
		}

		if len(srcImp.Name) > 0 {
			continue
		}

		srcImp.Name = []Stringer{
			&Word{nil, srcImp, name},
		}

		if len(alias) == 0 {
			continue
		}

		srcImp.Alias = []Stringer{
			&Word{nil, srcImp, alias},
		}
	}

	return nil
}

func getSortedTplImports(imps *template.Imports) []*template.Import {
	var head []*template.Import
	var tail []*template.Import

	for _, imp := range imps.Items {
		hasInsert := false
		for _, nameNode := range imp.Name {
			_, hasInsert = nameNode.(*template.Insert)
			if hasInsert {
				break
			}
		}

		if hasInsert {
			tail = append(tail, imp)
		} else {
			head = append(head, imp)
		}
	}

	return append(head, tail...)
}

func mustParse(str string, tplNodes []template.Node, parent Node) []Stringer {
	nodes, matched, err := parse(str, tplNodes, parent)
	if err != nil {
		panic(fmt.Sprintf("source: mustParse: %s", err.Error()))
	}

	if !matched {
		panic("source: mustParse: no matches")
	}

	return nodes
}

func parse(str string, tplNodes []template.Node, parent Node) ([]Stringer, bool, error) {
	reg, err := compileRegexp(tplNodes)
	if err != nil {
		return nil, false, err
	}
	srcNodes, matched := matchRegexp(str, tplNodes, reg, parent)

	return srcNodes, matched, nil
}

// PathInsertName — вставка с таким именем хранит путь (маршрут URL и т.п.):
// её значение может содержать "/" и быть пустым.
const PathInsertName = "path"

func compileRegexp(tpls []template.Node) (*regexp.Regexp, error) {
	var buf strings.Builder
	buf.WriteString("^")
	for _, tplItem := range tpls {
		buf.WriteString(buildRegexp(tplItem))
	}
	if len(tpls) > 0 {
		if _, ok := tpls[len(tpls)-1].(*template.Word); ok {
			buf.WriteString("(.*)")
		}
	}
	buf.WriteString("$")

	return regexp.Compile(buf.String())
}

func buildRegexp(tpls template.Node) string {
	switch tpl := tpls.(type) {
	case *template.Word:
		return fmt.Sprintf("(%s)", regexp.QuoteMeta(tpl.Value))
	case *template.Separator:
		return `([\t ]+)`
	case *template.Insert:
		if len(tpl.Items) == 0 {
			if tpl.Name == PathInsertName {
				return `(.*?)`
			}
			// "/" исключён намеренно: иначе с шаблонами совпадают комментарии "// ..."
			return `([^/]+?)`
		}

		var buf strings.Builder
		for _, tplItem := range tpl.Items {
			buf.WriteString(buildRegexp(tplItem))
		}

		return fmt.Sprintf("(%s)?", buf.String())
	case *template.Template:
		var buf strings.Builder
		for _, tplItem := range tpl.Items {
			buf.WriteString(buildRegexp(tplItem))
		}
		return fmt.Sprintf("(%s)?", buf.String())
	default:
		panic(fmt.Sprintf("source: buildRegexp: unexpected template node type '%T'", tpl))
	}
}

func matchRegexp(str string, tplItems []template.Node, reg *regexp.Regexp, parent Node) ([]Stringer, bool) {
	match := reg.FindStringSubmatch(str)

	if len(match) < 1 {
		return []Stringer{
			&Word{
				nil,
				parent,
				str,
			},
		}, false
	}

	match = match[1:] // remove full match
	matchPos := 0

	var out []Stringer
	for _, tplItem := range tplItems {
		out = append(out, stringToNode(match, &matchPos, tplItem, parent))
	}

	if len(match) > matchPos && match[matchPos] != "" {
		out = append(out, &Word{
			nil,
			nil,
			match[matchPos],
		})
	}

	return out, true
}

func stringToNode(match []string, matchPos *int, tpl template.Node, parent Node) Stringer {
	switch tpl := tpl.(type) {
	case *template.Word:
		w := &Word{
			tpl,
			parent,
			tpl.Value,
		}
		*matchPos++
		return w
	case *template.Separator:
		sep := &Separator{
			tpl,
			parent,
			match[*matchPos],
		}
		*matchPos++
		return sep
	case *template.Insert:
		if len(tpl.Items) == 0 {
			ins := &Insert{
				Template: tpl,
				Parent:   parent,
				Value:    match[*matchPos],
			}

			*matchPos++
			return ins
		}

		out := &Insert{
			Template: tpl,
			Parent:   parent,
		}
		if match[*matchPos] != "" {
			out.Value = "1"
		}
		*matchPos++
		for _, tpl := range tpl.Items {
			out.Items = append(out.Items, stringToNode(match, matchPos, tpl, out))
		}
		return out
	case *template.Template:
		out := &Template{tpl, parent, nil}

		*matchPos++
		for _, tpl := range tpl.Items {
			out.Items = append(out.Items, stringToNode(match, matchPos, tpl, out))
		}
		return out
	default:
		panic(fmt.Sprintf("source: stringToNode: unexpected template node type '%T'", tpl))
	}
}

package source

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/vologzhan/maker/template"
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

	// многострочный дочерний шаблон: строки шаблона по порядку
	// (entryLines[0].nodes == nodes) и число пустых строк в его конце;
	// строка с tplEntry — вложенный дочерний шаблон, повторяется 0..n раз
	entryLines []*templateLine
	entryTail  int

	// block — строка шаблона из одной блочной вставки
	block *template.Insert
	// cond — условная строка шаблона: одна вставка с условием, строка
	// исходника есть только при непустом значении
	cond *template.Insert
}

// entryState — разбор многострочного дочернего шаблона.
// Строки исходника, не совпавшие с очередной строкой шаблона, считаются
// произвольным телом и сохраняются внутри дочернего шаблона.
type entryState struct {
	src     *Template
	tplLine *templateLine
	next    int // индекс следующей ожидаемой строки шаблона
	tail    int // сколько ещё пустых строк забрать после последней строки
	child   *entryState
	// skipLF — предыдущая строка — вложенный дочерний шаблон или блочная
	// вставка: перевод строки после неё выводит она сама
	skipLF bool
	// stop — строка исходника, на которой заканчивается запись: следующая
	// запись или строка шаблона после дочернего шаблона (конец блока в последней строке)
	stop func(string) (bool, error)
	// inBlock — собираются строки блочной вставки block
	inBlock    bool
	block      *template.Insert
	blockLines []string
}

// newEntryState — состояние разбора дочернего шаблона, чья первая строка
// уже разобрана в src; nil, если шаблон однострочный.
func newEntryState(src *Template, tplLine *templateLine, stop func(string) (bool, error)) *entryState {
	if len(tplLine.entryLines) <= 1 && tplLine.entryTail == 0 {
		return nil
	}

	e := &entryState{src: src, tplLine: tplLine, next: 1, stop: stop}
	if len(tplLine.entryLines) == 1 {
		e.tail = tplLine.entryTail
	}

	return e
}

// handle обрабатывает строку исходника; false — строка не относится к шаблону.
func (e *entryState) handle(value string) (bool, error) {
	if e.inBlock {
		end, err := e.blockEnds(value)
		if err != nil {
			return false, err
		}
		if !end {
			e.blockLines = append(e.blockLines, value)
			return true, nil
		}
		e.flushBlock()
	}

	if e.child != nil {
		handled, err := e.child.handle(value)
		if err != nil {
			return false, err
		}
		if handled {
			if e.child.done() {
				e.child = nil
			}
			return true, nil
		}
		e.child = nil
	}

	if e.next < len(e.tplLine.entryLines) {
		if block := e.tplLine.entryLines[e.next].block; block != nil {
			e.inBlock, e.block, e.blockLines = true, block, nil
			e.advance()
			return e.handle(value)
		}
		if cond := e.tplLine.entryLines[e.next].cond; cond != nil && value != "" {
			return e.handleCond(value, cond)
		}
		handled, err := e.handleLine(value)
		if err != nil || handled {
			return handled, err
		}
	}

	if value == "" && e.tail > 0 {
		e.newLine()
		e.tail--
		return true, nil
	}

	return false, nil
}

// handleCond разбирает строку на месте условной строки шаблона: совпала —
// строка со значением, иначе условная строка пустая и value сверяется дальше.
func (e *entryState) handleCond(value string, cond *template.Insert) (bool, error) {
	line, matched, err := parse(value, e.tplLine.entryLines[e.next].nodes, e.src)
	if err != nil {
		return false, err
	}
	e.newLine()
	if !matched {
		line = []Stringer{emptyCond(cond, e.src)}
	}
	e.src.Items = append(e.src.Items, line...)
	e.skipLF = true
	e.advance()
	if matched {
		return true, nil
	}

	return e.handle(value)
}

// handleLine разбирает строку, пока не все строки шаблона найдены.
func (e *entryState) handleLine(value string) (bool, error) {
	if value == "" {
		e.newLine()
		return true, nil
	}

	tplLine := e.tplLine.entryLines[e.next]
	if tplLine.tplEntry != nil {
		return e.handleNested(value, tplLine)
	}

	line, matched, err := parse(value, tplLine.nodes, e.src)
	if err != nil {
		return false, err
	}
	e.appendLine(line, matched)

	return true, nil
}

// handleNested разбирает строку на месте вложенного дочернего шаблона:
// новая запись, строка шаблона после записей или тело между записями.
func (e *entryState) handleNested(value string, tplLine *templateLine) (bool, error) {
	line, matched, err := parse(value, tplLine.nodes, e.src)
	if err != nil {
		return false, err
	}
	if matched {
		e.newLine()
		inner := &Template{Template: tplLine.tplEntry, Parent: e.src, Items: line}
		e.src.Items = append(e.src.Items, inner)
		e.child = newEntryState(inner, tplLine, e.stopAfter(tplLine, e.next))
		e.skipLF = true
		return true, nil
	}

	// записи вложенного шаблона закончились: строка сверяется
	// со следующей строкой шаблона
	e.advance()
	if e.next == len(e.tplLine.entryLines) {
		return false, nil
	}
	if e.tplLine.entryLines[e.next].block != nil || e.tplLine.entryLines[e.next].cond != nil {
		return e.handle(value)
	}
	if e.tplLine.entryLines[e.next].tplEntry != nil {
		return e.handleLine(value)
	}

	line, matched, err = parse(value, e.tplLine.entryLines[e.next].nodes, e.src)
	if err != nil {
		return false, err
	}
	if !matched {
		// не следующая строка — тело между записями: остаёмся на вложенном шаблоне
		e.next--
	}
	e.appendLine(line, matched)

	return true, nil
}

// blockEnds — строка исходника заканчивает блочную вставку: совпала со
// следующей строкой шаблона или заканчивает запись. Пустая строка — часть блока.
func (e *entryState) blockEnds(value string) (bool, error) {
	if value == "" {
		return false, nil
	}
	if e.next < len(e.tplLine.entryLines) {
		matched, err := lineMatches(value, e.tplLine.entryLines[e.next])
		if err != nil || matched {
			return matched, err
		}
	}
	if e.stop == nil {
		return false, nil
	}
	return e.stop(value)
}

// flushBlock добавляет собранную блочную вставку в запись.
func (e *entryState) flushBlock() {
	e.inBlock = false
	e.newLine()
	nodes := blockNodes(e.block, e.src, e.blockLines)
	e.src.Items = append(e.src.Items, nodes...)
	if len(nodes) > 1 {
		e.tail = max(0, e.tail-nodes[1].(*LineFeed).Value)
	}
	e.skipLF = true
}

// flushBlocks добавляет недособранные блочные вставки: файл закончился.
func (e *entryState) flushBlocks() {
	if e.child != nil {
		e.child.flushBlocks()
	}
	if e.inBlock {
		e.flushBlock()
	}
}

// stopAfter — конец записи вложенного дочернего шаблона из строки idx:
// его следующая запись, следующая строка шаблона или конец текущей записи.
func (e *entryState) stopAfter(tplLine *templateLine, idx int) func(string) (bool, error) {
	if idx+1 < len(e.tplLine.entryLines) {
		return matcher(tplLine, e.tplLine.entryLines[idx+1])
	}
	m := matcher(tplLine)
	return func(value string) (bool, error) {
		matched, err := m(value)
		if err != nil || matched || e.stop == nil {
			return matched, err
		}
		return e.stop(value)
	}
}

func (e *entryState) appendLine(line []Stringer, matched bool) {
	e.newLine()
	e.src.Items = append(e.src.Items, line...)
	if matched {
		e.advance()
	}
}

func (e *entryState) advance() {
	e.next++
	if e.next == len(e.tplLine.entryLines) {
		e.tail = e.tplLine.entryTail
	}
}

func (e *entryState) newLine() {
	if e.skipLF {
		e.skipLF = false
		return
	}
	e.src.Items = append(e.src.Items, &LineFeed{nil, e.src, 1})
}

// finish достраивает пустые строки в конце дочернего шаблона, если файл
// закончился раньше них: иначе следующий добавленный элемент встанет вплотную.
func (e *entryState) finish() {
	e.flushBlocks()
	if e.child != nil {
		e.child.finish()
	}
	if e.next < len(e.tplLine.entryLines) {
		return
	}
	for ; e.tail > 0; e.tail-- {
		e.newLine()
	}
}

func (e *entryState) done() bool {
	return e.child == nil && !e.inBlock && e.next == len(e.tplLine.entryLines) && e.tail == 0
}

// matcher — строка исходника совпадает с одной из строк шаблона.
func matcher(lines ...*templateLine) func(string) (bool, error) {
	return func(value string) (bool, error) {
		for _, line := range lines {
			matched, err := lineMatches(value, line)
			if err != nil || matched {
				return matched, err
			}
		}
		return false, nil
	}
}

// emptyCond — условная строка без значения (в исходнике её нет).
func emptyCond(tpl *template.Insert, parent Node) Stringer {
	return createNodeRecursive(tpl, parent, true).(Stringer)
}

// lineMatches — строка исходника совпадает со строкой шаблона (nil и строка
// без узлов, например импорты, не совпадают ни с чем).
func lineMatches(value string, line *templateLine) (bool, error) {
	if line == nil || len(line.nodes) == 0 || line.block != nil {
		return false, nil
	}
	_, matched, err := parse(value, line.nodes, nil)
	return matched, err
}

// readBlock собирает строки блочной вставки, начиная с src, до строки, на
// которой stop возвращает true (пустая строка — всегда часть блока), или до
// конца файла; возвращает строки и первую строку после блока.
func readBlock(src *sourceLine, stop func(string) (bool, error)) ([]string, *sourceLine, error) {
	var lines []string
	for ; src != nil && !isFileEnd(src); src = src.next {
		if src.value != "" {
			end, err := stop(src.value)
			if err != nil {
				return nil, nil, err
			}
			if end {
				break
			}
		}
		lines = append(lines, src.value)
	}

	return lines, src, nil
}

// isFileEnd — пустая строка после завершающего "\n" файла.
func isFileEnd(src *sourceLine) bool {
	return src.next == nil && src.value == ""
}

// blockNodes — узлы исходника блочной вставки из её строк. Значение — строки
// через "\n" без пустых строк в конце: они — отдельный перевод строки после
// вставки, поэтому пустой блок (ноль строк) и блок из пустых строк различимы.
func blockNodes(tpl *template.Insert, parent Node, lines []string) []Stringer {
	n := len(lines)
	for n > 0 && lines[n-1] == "" {
		n--
	}

	out := []Stringer{&Insert{Template: tpl, Parent: parent, Value: strings.Join(lines[:n], "\n")}}
	if blank := len(lines) - n; blank > 0 {
		out = append(out, &LineFeed{nil, parent, blank})
	}

	return out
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
		if isFileEnd(srcLine) {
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
			for tplLine != nil && tplLine.tplEntry == nil && tplLine.imports == nil && tplLine.block == nil && len(tplLine.nodes) > 0 {
				if tplLine.cond != nil {
					matched, err := lineMatches(srcLine.value, tplLine)
					if err != nil {
						return err
					}
					if matched {
						break
					}
					// строки нет: значение пустое
					file.Content = append(file.Content, emptyCond(tplLine.cond, file))
					tplLine = tplLine.next
					continue
				}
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
		if tplLine.block != nil && state == stateBase {
			lines, rest, err := readBlock(srcLine, matcher(tplLine.next))
			if err != nil {
				return err
			}
			file.Content = append(file.Content, blockNodes(tplLine.block, file, lines)...)
			tplLine = tplLine.next
			if rest == nil || isFileEnd(rest) {
				break
			}
			srcLine = rest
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
			src := newFileEntry(file, tplLine.tplEntry, line)

			entry = newEntryState(src, tplLine, matcher(tplLine, tplLine.next))
			continue
		}
		if matched {
			file.Content = append(file.Content, withLineFeed(line, tplLine, file)...)
			tplLine = tplLine.next
			continue
		}
		if tplLine.tplEntry != nil && tplLine.next != nil {
			// после записей — условные строки, которых нет в исходнике
			next, absent, err := skipAbsentConds(srcLine.value, tplLine.next)
			if err != nil {
				return err
			}
			line, matched, err := parse(srcLine.value, next.nodes, file)
			if err != nil {
				return err
			}
			if matched {
				for _, cond := range absent {
					file.Content = append(file.Content, emptyCond(cond, file))
				}
			}
			if matched && next.tplEntry != nil {
				// записи закончились, начались записи следующего дочернего шаблона
				src := newFileEntry(file, next.tplEntry, line)
				entry = newEntryState(src, next, matcher(next, next.next))
				tplLine = next
				continue
			}
			if matched {
				file.Content = append(file.Content, withLineFeed(line, next, file)...)
				tplLine = next.next
				continue
			}
		}
		file.Content = append(file.Content, append(line, &LineFeed{nil, file, 1})...)
	}

	if entry != nil {
		entry.flushBlocks()
	}
	// файл закончился раньше условных строк: значения пустые
	for ; tplLine != nil && tplLine.cond != nil; tplLine = tplLine.next {
		file.Content = append(file.Content, emptyCond(tplLine.cond, file))
	}

	return nil
}

// withLineFeed — разобранная строка с переводом строки; у условной строки
// перевод строки выводит сама вставка.
func withLineFeed(line []Stringer, tplLine *templateLine, file *File) []Stringer {
	if tplLine.cond != nil {
		return line
	}
	return append(line, &LineFeed{nil, file, 1})
}

// skipAbsentConds пропускает условные строки шаблона, начиная с tplLine, с
// которыми value не совпадает (кроме последней строки шаблона); возвращает
// первую непропущенную строку и шаблоны пропущенных.
func skipAbsentConds(value string, tplLine *templateLine) (*templateLine, []*template.Insert, error) {
	var absent []*template.Insert
	for tplLine.cond != nil && tplLine.next != nil {
		matched, err := lineMatches(value, tplLine)
		if err != nil || matched {
			return tplLine, absent, err
		}
		absent = append(absent, tplLine.cond)
		tplLine = tplLine.next
	}

	return tplLine, absent, nil
}

// newFileEntry добавляет в файл запись дочернего шаблона. Перед первой
// записью группы с пустыми строками шаблона (`⏩↵`) они забираются из уже
// прочитанных пустых строк исходника: запись выводит их сама.
func newFileEntry(file *File, tpl *template.Template, items []Stringer) *Template {
	src := &Template{Template: tpl, Parent: file, Items: items, Gap: tpl.Gap}
	if tpl.Gap > 0 && isFirstEntry(file.Content, len(file.Content), tpl) {
		src.Gap = 0
		text := concat(file.Content)
		blank := len(text) - len(strings.TrimRight(text, "\n")) - 1
		for src.Gap < tpl.Gap && src.Gap < blank {
			lf, ok := file.Content[len(file.Content)-1].(*LineFeed)
			if !ok {
				break
			}
			src.Gap++
			if lf.Value--; lf.Value == 0 {
				file.Content = file.Content[:len(file.Content)-1]
			}
		}
	}
	file.Content = append(file.Content, src)

	return src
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
		case *template.Insert:
			if n.Block || n.Line {
				// блочная вставка и условная строка — отдельная строка
				// (перевод строки после неё убран из шаблона)
				prev.next = ownLine(n)
				prev = prev.next
				continue
			}
		case *template.Template:
			if n.Entry {
				prev.next = newEntryLine(n)
				prev = prev.next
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

// ownLine — строка шаблона из блочной вставки или условной строки.
func ownLine(ins *template.Insert) *templateLine {
	line := &templateLine{nodes: []template.Node{ins}}
	if ins.Block {
		line.block = ins
	} else {
		line.cond = ins
	}
	return line
}

// newEntryLine — строка шаблона для дочернего шаблона.
func newEntryLine(tpl *template.Template) *templateLine {
	lines, tail := splitEntryToLines(tpl.Items)
	return &templateLine{nodes: lines[0].nodes, tplEntry: tpl, entryLines: lines, entryTail: tail}
}

// splitEntryToLines делит дочерний шаблон на строки (непустые и вложенные
// дочерние шаблоны) и считает пустые строки в его конце.
func splitEntryToLines(items []template.Node) ([]*templateLine, int) {
	var lines []*templateLine
	var cur []template.Node
	tail := 0

	for _, item := range items {
		if inner, ok := item.(*template.Template); ok && inner.Entry {
			if len(cur) > 0 {
				lines = append(lines, &templateLine{nodes: cur})
				cur = nil
			}
			lines = append(lines, newEntryLine(inner))
			tail = 0
			continue
		}
		if ins, ok := item.(*template.Insert); ok && (ins.Block || ins.Line) {
			lines = append(lines, ownLine(ins))
			tail = 0
			continue
		}

		lf, ok := item.(*template.LineFeed)
		if !ok {
			cur = append(cur, item)
			tail = 0
			continue
		}

		// перевод строки после последней строки тоже считается пустой строкой:
		// Template.String сам добавляет "\n" в конец дочернего шаблона
		if len(cur) > 0 {
			lines = append(lines, &templateLine{nodes: cur})
			cur = nil
			tail = lf.Value
		} else {
			tail += lf.Value
		}
	}

	if len(cur) > 0 {
		lines = append(lines, &templateLine{nodes: cur})
		tail = 0
	}

	if len(lines) == 0 {
		lines = []*templateLine{{}}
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

		srcImp := &Import{Parent: srcImps}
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

	// импорты шаблона, которых нет в файле (удалены как неиспользуемые):
	// снова понадобятся, когда появится использующий их код (например,
	// условная строка); неиспользуемые убираются при записи
	for _, tplImp := range tplImps {
		if tplImp.Entry || srcImps.NameTaken(templateImportName(tplImp)) {
			continue
		}
		srcImp := createNodeRecursive(tplImp, srcImps, true).(*Import)
		srcImp.Restored = true
		srcImps.Items = append(srcImps.Items, srcImp)
	}

	return nil
}

// templateImportName — имя, которым импорт шаблона доступен в коде: псевдоним или последний сегмент пути.
func templateImportName(imp *template.Import) string {
	if len(imp.Alias) > 0 {
		return templateText(imp.Alias)
	}
	return importName("", templateText(imp.Name))
}

func templateText(nodes []template.Node) string {
	var buf strings.Builder
	for _, n := range nodes {
		switch n := n.(type) {
		case *template.Word:
			buf.WriteString(n.Value)
		case *template.Separator:
			buf.WriteString(n.Value)
		}
	}
	return buf.String()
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
			// вставка со значением по умолчанию (≔) — свободная: любые символы, в том числе "/", и пустое значение
			if tpl.HasDefault {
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
		out := &Template{Template: tpl, Parent: parent}

		*matchPos++
		for _, tpl := range tpl.Items {
			out.Items = append(out.Items, stringToNode(match, matchPos, tpl, out))
		}
		return out
	default:
		panic(fmt.Sprintf("source: stringToNode: unexpected template node type '%T'", tpl))
	}
}

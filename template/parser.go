package template

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/vologzhan/maker-common/strcase"
	"github.com/vologzhan/maker/template/lexer"
)

// maxDirDepth — глубже этого шаблон не читается: так цикл симлинков даёт ошибку, а не бесконечный обход.
const maxDirDepth = 64

func parseDir(fsys fs.FS, path string) (*Dir, error) {
	if strings.Count(path, "/") > maxDirDepth {
		return nil, fmt.Errorf("template: %s: вложенность директорий больше %d, возможно цикл симлинков", path, maxDirDepth)
	}

	dir := &Dir{
		Name: parseName(filepath.Base(path)),
	}

	entries, err := fs.ReadDir(fsys, path)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		entryPath := filepath.Join(path, entry.Name())

		// fs.Stat переходит по симлинку: тип берётся у цели, а не у ссылки
		info, err := fs.Stat(fsys, entryPath)
		if err != nil {
			return nil, err
		}

		var item Node
		if info.IsDir() {
			item, err = parseDir(fsys, entryPath)
		} else {
			item, err = parseFile(fsys, entryPath)
		}
		if err != nil {
			return nil, err
		}

		dir.Items = append(dir.Items, item)
	}

	return dir, nil
}

func parseFile(fsys fs.FS, path string) (*File, error) {
	pathPrepared := strings.TrimSuffix(path, ".t")
	name := filepath.Base(pathPrepared)

	file := &File{
		Name: parseName(name),
	}

	content, err := fs.ReadFile(fsys, path)
	if err != nil {
		return nil, err
	}

	switch filepath.Ext(name) {
	case ".go":
		file.Type = FileGo
		file.Content = parseContentGo(content)
	default:
		file.Type = FileUnknown
		file.Content = parseContent(content)
	}

	return file, nil
}

func parseName(name string) []Node {
	return parse(&strategyBase{
		lexer: lexer.NewPathLexer(name),
	})
}

func parseContent(content []byte) []Node {
	return ownBlockLineFeeds(parse(&strategyBase{
		lexer: lexer.NewContentLexer(string(content)),
	}), false)
}

func parseContentGo(content []byte) []Node {
	return ownBlockLineFeeds(parse(&strategyFileGo{
		strategyBase: strategyBase{
			lexer: lexer.NewContentLexer(string(content)),
		},
	}), false)
}

// ownBlockLineFeeds убирает из шаблона перевод строки после блочной вставки
// и условной строки (вставка с условием одна на строке, не первая строка
// дочернего шаблона): он принадлежит вставке и выводится только при непустом значении. Блочная
// вставка стоит одна на строке: перед ней начало файла или перевод строки,
// после — перевод строки (в дочернем шаблоне — может быть его конец).
func ownBlockLineFeeds(nodes []Node, inEntry bool) []Node {
	out := make([]Node, 0, len(nodes))
	for i := 0; i < len(nodes); i++ {
		switch n := nodes[i].(type) {
		case *Template:
			if n.Entry && n.Gap > 0 {
				out = takeBlankLines(out, n)
			}
			if n.Entry {
				n.Items = ownBlockLineFeeds(n.Items, true)
				markCondEntry(n)
			} else if hasBlock(n.Items) {
				panic("template: block insert (☰) must be alone on its line")
			}
		case *Insert:
			if len(n.Items) > 0 && isLineStart(out, inEntry) && endsLine(nodes, i, inEntry) {
				// условная строка: перевод строки после неё принадлежит вставке
				n.Line = true
				out = append(out, n)
				i += skipLineFeed(nodes, i, &out)
				continue
			}
			if !n.Block {
				break
			}
			if !isLineStart(out, inEntry) {
				panic("template: block insert (☰) must be alone on its line")
			}
			if !endsLine(nodes, i, inEntry) {
				panic("template: block insert (☰) must be followed by line feed")
			}
			out = append(out, n)
			i += skipLineFeed(nodes, i, &out)
			continue
		}
		out = append(out, nodes[i])
	}

	return out
}

// markCondEntry — дочерний шаблон из одной вставки с условием — условная запись: вставка
// выводит строку вместе с переводом строки, пустое значение — записи в файле нет.
func markCondEntry(tpl *Template) {
	if len(tpl.Items) != 1 {
		return
	}
	ins, ok := tpl.Items[0].(*Insert)
	if !ok || len(ins.Items) == 0 || ins.Block {
		return
	}
	ins.Line = true
	tpl.Cond = true
}

// takeBlankLines — пустые строки шаблона над `⏩↵` принадлежат группе: убираются из текста и
// становятся её Gap (пишутся, только если записи есть). Нет пустых строк — Gap равен числу `↵`.
// Перевод строки, которым кончается строка над группой, остаётся (после дочернего шаблона его
// уже забрал `⏪`).
func takeBlankLines(out []Node, tpl *Template) []Node {
	if len(out) == 0 {
		return out
	}
	lf, ok := out[len(out)-1].(*LineFeed)
	if !ok {
		return out
	}
	ownLine := 1
	if len(out) > 1 {
		if prev, ok := out[len(out)-2].(*Template); ok && prev.Entry {
			ownLine = 0
		}
	}
	blank := lf.Value - ownLine
	if blank <= 0 {
		return out
	}
	if tpl.Gap > 1 {
		panic("template: blank lines above the child template already set the gap, use a single ↵")
	}
	tpl.Gap = blank
	if ownLine == 0 {
		return out[:len(out)-1]
	}
	out[len(out)-1] = &LineFeed{Value: ownLine}

	return out
}

// endsLine — после узла i перевод строки или конец дочернего шаблона.
func endsLine(nodes []Node, i int, inEntry bool) bool {
	if i+1 == len(nodes) {
		return inEntry
	}
	_, ok := nodes[i+1].(*LineFeed)
	return ok
}

// skipLineFeed убирает перевод строки после узла i (лишние пустые строки
// остаются в out); возвращает, сколько узлов пропущено.
func skipLineFeed(nodes []Node, i int, out *[]Node) int {
	if i+1 == len(nodes) {
		return 0
	}
	if lf := nodes[i+1].(*LineFeed); lf.Value > 1 {
		*out = append(*out, &LineFeed{Value: lf.Value - 1})
	}
	return 1
}

// isLineStart — следующий узел шаблона начинает строку.
func isLineStart(prev []Node, inEntry bool) bool {
	if len(prev) == 0 {
		return !inEntry
	}
	_, ok := prev[len(prev)-1].(*LineFeed)
	return ok
}

func hasBlock(nodes []Node) bool {
	for _, n := range nodes {
		if ins, ok := n.(*Insert); ok && ins.Block {
			return true
		}
		if tpl, ok := n.(*Template); ok && hasBlock(tpl.Items) {
			return true
		}
	}
	return false
}

func parse(s strategy) []Node {
	var out interface{}
	for {
		tok := s.nextToken()
		out = s.handle(tok)
		if out != nil {
			break
		}
	}

	if out, ok := out.([]Node); ok {
		return out
	}

	panic(fmt.Sprintf("parse return value must be slice, actual: %T", out))
}

type strategy interface {
	handle(token lexer.Token) interface{}
	nextToken() lexer.Token
}

type strategyBase struct {
	buf   []Node
	child strategy
	lexer *lexer.Lexer
}

func (s *strategyBase) nextToken() lexer.Token { return s.lexer.NextToken() }

func (s *strategyBase) handle(tok lexer.Token) interface{} {
	if s.child != nil {
		item := s.child.handle(tok)
		if item != nil {
			s.buf = append(s.buf, item.(Node))
			s.child = nil
		}

		return nil
	}

	switch token := tok.(type) {
	case nil:
		return s.buf
	case lexer.Word:
		s.buf = append(s.buf, &Word{string(token), nil})
	case lexer.LineFeed:
		s.buf = append(s.buf, &LineFeed{int(token), nil})
	case lexer.Separator:
		s.buf = append(s.buf, &Separator{string(token), nil})
	case lexer.TemplateStart:
		s.child = &strategyTemplate{
			strategyBase: strategyBase{
				lexer: s.lexer,
			},
		}
	case lexer.TemplateChildStart:
		s.child = &strategyTemplateEntry{
			strategyBase: strategyBase{
				lexer: s.lexer,
			},
		}
	default:
		panic(fmt.Sprintf("strategy base, unexpected token type: '%T'", token))
	}

	return nil
}

type strategyTemplate struct {
	strategyBase
	state      stateTemplate
	hasKey     bool
	hasDefault bool
	isBlock    bool
}

type stateTemplate int

const (
	stateInsertWithFunc stateTemplate = iota
	stateInsert
	stateInsertWithCondition
	stateSimpleTemplate
)

func (s *strategyTemplate) handle(tok lexer.Token) interface{} {
	if s.child != nil {
		item := s.child.handle(tok)
		if item != nil {
			s.buf = append(s.buf, item.(Node))
			s.child = nil
		}

		// вставка внутри текста условия (↔) не превращает его в простой шаблон
		if _, ok := item.(*Insert); ok && s.state != stateInsertWithCondition {
			s.state = stateSimpleTemplate
		}

		return nil
	}

	switch token := tok.(type) {
	case lexer.Word, lexer.Separator, lexer.LineFeed, lexer.TemplateStart:
		s.strategyBase.handle(token)
	case lexer.TemplateKey:
		s.hasKey = true
	case lexer.TemplateSeparator:
		s.state = stateInsert
	case lexer.TemplateCondition:
		s.state = stateInsertWithCondition
	case lexer.TemplateDefault:
		s.hasDefault = true
	case lexer.TemplateBlock:
		if len(s.buf) > 0 || s.hasKey {
			panic("template: block marker (☰) must follow the insert start (▶) immediately")
		}
		s.isBlock = true
	case lexer.TemplateEnd:
		if s.isBlock && s.state != stateInsert {
			panic("template: block marker (☰) is allowed only in a simple insert")
		}
		switch s.state {
		case stateInsert:
			name := strcase.ToSnake(s.buf[1].(*Word).Value)
			ins := &Insert{
				Namespace: strcase.ToSnake(s.buf[0].(*Word).Value),
				Name:      name,
				IsKey:     s.hasKey,
				ForMerge:  isInsertForMerge(name),
				Block:     s.isBlock,
			}
			if s.hasDefault {
				ins.HasDefault = true
				ins.Default = textOf(s.buf[2:])
			}
			return ins
		case stateInsertWithCondition:
			if s.hasDefault {
				panic("template: default value (≔) is allowed only in a simple insert")
			}
			name := strcase.ToSnake(s.buf[1].(*Word).Value)
			return &Insert{
				Namespace: strcase.ToSnake(s.buf[0].(*Word).Value),
				Name:      name,
				IsKey:     s.hasKey,
				ForMerge:  isInsertForMerge(name),
				Items:     s.buf[2:],
			}
		case stateSimpleTemplate:
			return &Template{Items: s.buf}
		case stateInsertWithFunc:
			if s.hasDefault {
				panic("template: default value (≔) is allowed only in a simple insert")
			}
			if s.hasKey && len(s.buf) == 0 {
				return &key{}
			}

			insertBuf := strings.Builder{}
			for _, item := range s.buf {
				if w, ok := item.(*Word); ok {
					insertBuf.WriteString(w.Value)
				} else {
					panic("insert, unexpected token type")
				}
			}

			nspace, name, f := splitToNamespaceNameFunction(insertBuf.String())

			return &Insert{
				Namespace: nspace,
				Name:      name,
				IsKey:     s.hasKey,
				ForMerge:  isInsertForMerge(name),
				Func:      f,
			}
		}
	default:
		panic(fmt.Sprintf("state template, unexpected token type: '%T'", token))
	}

	return nil
}

type strategyTemplateEntry struct {
	strategyBase
	gap int
}

func (s *strategyTemplateEntry) handle(tok lexer.Token) interface{} {
	if s.child != nil {
		item := s.child.handle(tok)
		if item != nil {
			if inner, ok := item.(*Template); ok && inner.Gap > 0 {
				panic("template: gap (↵) is not allowed in a nested child template")
			}
			s.buf = append(s.buf, item.(Node))
			s.child = nil
		}

		return nil
	}

	switch token := tok.(type) {
	case lexer.Word, lexer.Separator, lexer.LineFeed, lexer.TemplateStart, lexer.TemplateChildStart:
		s.strategyBase.handle(token)
	case lexer.TemplateGap:
		if len(s.buf) > 0 {
			panic("template: gap (↵) must follow the child template start (⏩) immediately")
		}
		s.gap++
	case lexer.TemplateChildEnd:
		lf, ok := s.lexer.NextToken().(lexer.LineFeed)
		if !ok {
			panic("entry template must end with line feed")
		}
		s.lexer.GoBack(int(lf) - 1)

		return &Template{Items: s.buf, Entry: true, Gap: s.gap}
	default:
		panic(fmt.Sprintf("strategy template entry, unexpected token type: '%T'", token))
	}

	return nil
}

type strategyFileGo struct {
	strategyBase
	state stateFileGo
}

type stateFileGo int

const (
	statePackage stateFileGo = iota
	stateExpectedWordImport
	stateNormal
)

func (s *strategyFileGo) handle(tok lexer.Token) interface{} {
	if s.child != nil {
		item := s.child.handle(tok)
		if item != nil {
			s.buf = append(s.buf, item.(Node))

			s.child = nil

			if _, ok := item.(*Imports); ok {
				s.state = stateNormal
				// импорт одной строкой заканчивается переводом строки: он отделяет импорты от
				// следующей строки шаблона, как после закрывающей скобки
				if _, ok := tok.(lexer.LineFeed); ok {
					s.strategyBase.handle(tok)
				}
			}
		}

		return nil
	}

	switch token := tok.(type) {
	case lexer.Separator:
		return s.strategyBase.handle(tok)
	case lexer.TemplateStart, lexer.TemplateChildStart:
		// место для импортов — сразу после package, даже если дальше
		// идёт шаблон, а не слово
		s.addEmptyImports()
		return s.strategyBase.handle(tok)
	case lexer.Word:
		if s.state == stateExpectedWordImport {
			if token == "import" {
				s.child = &strategyImport{
					strategyBase: strategyBase{
						lexer: s.lexer,
					},
					imps: &Imports{},
				}
				break
			}

			s.addEmptyImports()
		}
		s.strategyBase.handle(tok)
	case lexer.LineFeed:
		if s.state == statePackage {
			s.state = stateExpectedWordImport
		}

		s.strategyBase.handle(tok)
	case nil:
		s.addEmptyImports()

		return s.strategyBase.handle(tok)
	default:
		panic(fmt.Sprintf("state file go, unexpected token type: '%T'", token))
	}

	return nil
}

// addEmptyImports добавляет пустой список импортов, если после package его нет.
func (s *strategyFileGo) addEmptyImports() {
	if s.state != stateExpectedWordImport {
		return
	}

	s.buf = append(s.buf, &Imports{})
	s.buf = append(s.buf, &LineFeed{1, nil})
	s.state = stateNormal
}

type strategyImport struct {
	strategyBase
	state stateImport
	imps  *Imports
	alias []Node
}

type stateImport int

const (
	stateSingleLineImport stateImport = iota
	stateMultilineImport
)

func (s *strategyImport) handle(tok lexer.Token) interface{} {
	if s.child != nil {
		item := s.child.handle(tok)
		if item != nil {
			if tpl, ok := item.(*Template); ok && tpl.Entry {
				s.appendEntry(tpl)
			} else {
				s.buf = append(s.buf, item.(Node))
			}

			s.child = nil
		}

		return nil
	}

	switch token := tok.(type) {
	case lexer.Word:
		if s.state == stateSingleLineImport && token == "(" {
			s.state = stateMultilineImport
			break
		}
		if s.state == stateMultilineImport && token == ")" {
			return s.imps
		}

		tokenStr := string(token)
		if strings.HasPrefix(tokenStr, `"`) {
			tokenStr = strings.TrimPrefix(tokenStr, `"`)
		}
		if strings.HasSuffix(tokenStr, `"`) {
			tokenStr = strings.TrimSuffix(tokenStr, `"`)
		}
		token = lexer.Word(tokenStr)

		s.strategyBase.handle(token)
	case lexer.Separator:
		if len(s.buf) > 0 {
			s.alias = s.buf
			s.buf = nil
		}
	case lexer.LineFeed:
		if s.state == stateSingleLineImport {
			return &Imports{
				[]*Import{
					{
						s.buf,
						s.alias,
						false,
						nil,
					},
				},
				nil,
			}
		}
		if len(s.buf) > 0 {
			s.imps.Items = append(s.imps.Items, &Import{
				Name:  s.buf,
				Alias: s.alias,
			})
			s.buf = nil
			s.alias = nil
		}
	case lexer.TemplateStart, lexer.TemplateChildStart:
		s.strategyBase.handle(token)
	default:
		panic(fmt.Sprintf("state import, unexpected token type: '%T'", token))
	}

	return nil
}

func (s *strategyImport) appendEntry(tpl *Template) {
	var name []Node
	var alias []Node

	for _, item := range tpl.Items {
		switch item := item.(type) {
		case *Separator:
			if len(name) > 0 {
				alias = name
				name = nil
			}
			continue
		case *Word:
			str := item.Value
			if strings.HasPrefix(str, `"`) {
				str = strings.TrimPrefix(str, `"`)
			}
			if strings.HasSuffix(str, `"`) {
				str = strings.TrimSuffix(str, `"`)
			}
			if len(str) > 0 {
				name = append(name, &Word{str, nil})
			}
		default:
			name = append(name, item)
		}
	}
	s.imps.Items = append(s.imps.Items, &Import{name, alias, true, nil})
}

// textOf — текст узлов Word и Separator подряд (значение по умолчанию).
func textOf(nodes []Node) string {
	var buf strings.Builder
	for _, item := range nodes {
		switch item := item.(type) {
		case *Word:
			buf.WriteString(item.Value)
		case *Separator:
			buf.WriteString(item.Value)
		default:
			panic(fmt.Sprintf("template: default value, unexpected node type '%T'", item))
		}
	}
	return buf.String()
}

func isInsertForMerge(name string) bool {
	return name == "name"
}

func splitToNamespaceNameFunction(s string) (string, string, func(string) string) {
	parts := strings.Split(strcase.ToSnake(s), "_")

	namespace := parts[0]
	name := strings.Join(parts[1:], "_")

	caseMap := map[string]func(string) string{
		strcase.ToCamel(s):         strcase.ToCamel,
		strcase.ToKebab(s):         strcase.ToKebab,
		strcase.ToPascal(s):        strcase.ToPascal,
		strcase.ToSnake(s):         strcase.ToSnake,
		strcase.ToScreamerSnake(s): strcase.ToScreamerSnake,
		strcase.ToSentence(s):      strcase.ToSentence,
	}

	f, ok := caseMap[s]
	if !ok {
		panic(fmt.Sprintf("unexpected case of '%s'", s))
	}

	return namespace, name, f
}

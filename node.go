package maker

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	slicesHelper "github.com/vologzhan/maker-common/slices"
	"github.com/vologzhan/maker-common/strcase"
	"github.com/vologzhan/maker/source"
	"github.com/vologzhan/maker/template"
)

type Node struct {
	id          uuid.UUID
	template    *template.Namespace
	parent      *Node
	children    map[string][]*Node
	entrypoints []source.Node
	inserts     map[string][]*source.Insert
	values      map[string]string
	keysRead    map[string]bool
	// keyed — значения узла прочитаны из ключа или заданы при создании;
	// узлы без ключа (найденные только по не ключевым точкам входа) — фантомы
	keyed bool
}

func New(tpl *template.Namespace, srcPath string) (*Node, error) {
	n := newNode(uuid.New(), tpl, nil, nil)

	tplEntry := tpl.Entrypoints[0].(*template.Dir)
	srcEntry := source.New(tplEntry, srcPath)

	n.entrypoints = append(n.entrypoints, srcEntry)
	n.values["path"] = srcPath

	return n, nil
}

func (n *Node) Id() uuid.UUID                  { return n.id }
func (n *Node) Parent() *Node                  { return n.parent }
func (n *Node) Values() map[string]string      { return n.values }
func (n *Node) ValueString(name string) string { return n.values[name] }
func (n *Node) ValueBool(name string) bool     { return n.values[name] != "" }

func (n *Node) SetValues(values map[string]string) error {
	if err := n.readPaths(); err != nil {
		return err
	}
	if err := n.ensureCondEntries(); err != nil {
		return err
	}

	for name, value := range values {
		n.values[name] = value

		for _, ins := range n.inserts[name] {
			if ins.Detached {
				continue
			}
			if err := ins.SetValue(value); err != nil {
				return err
			}
		}
	}

	return nil
}

func (n *Node) CreateChild(nspace string, id uuid.UUID, values map[string]string) (*Node, error) {
	return n.createChild(nspace, id, values, nil)
}

// CreateChildAt создаёт дочерний узел на позиции index среди Children(nspace):
// 0 — перед первым, index ≥ числа детей — в конец, как CreateChild. Во всех
// файлах, где у детей есть записи, запись нового узла встаёт перед записью
// узла, который стоял на этой позиции.
func (n *Node) CreateChildAt(nspace string, id uuid.UUID, values map[string]string, index int) (*Node, error) {
	siblings, err := n.Children(nspace)
	if err != nil {
		return nil, err
	}

	var before *Node
	if index < len(siblings) {
		// записи соседа в файлах читает entryParent вместе с файлом
		before = siblings[max(index, 0)]
	}

	return n.createChild(nspace, id, values, before)
}

// createChild создаёт дочерний узел перед узлом before (nil — в конец).
func (n *Node) createChild(nspace string, id uuid.UUID, values map[string]string, before *Node) (*Node, error) {
	tpl, ok := n.template.Children[nspace]
	if !ok {
		return nil, fmt.Errorf("maker: Node.CreateChild: child namespace '%s' does not exist", nspace)
	}

	if err := n.readKeys(tpl); err != nil {
		return nil, err
	}

	child := newNode(id, tpl, n, values)
	child.keyed = true
	pos := len(n.children[tpl.Name])
	if i := slices.Index(n.children[tpl.Name], before); before != nil && i >= 0 {
		pos = i
	}
	n.children[tpl.Name] = slices.Insert(n.children[tpl.Name], pos, child)

	for _, tplEntry := range tpl.Entrypoints {
		srcParent, err := n.entryParent(tplEntry.Parent())
		if err != nil {
			return nil, err
		}

		var srcBefore source.Node
		if before != nil {
			srcBefore = before.getEntryByTemplate(tplEntry)
		}
		srcEntry, err := source.CreateEntryBefore(tplEntry, srcParent, srcBefore)
		if err != nil {
			return nil, err
		}
		child.entrypoints = append(child.entrypoints, srcEntry)

		if err := setInserts(child, srcEntry); err != nil {
			return nil, err
		}
	}

	return child, nil
}

// ImportPath — путь импорта, который занимает имя name в файлах самого узла (псевдоним или
// последний сегмент пути), в том числе импорта из шаблона, которого в файле нет, потому что он не
// используется; пусто — имя свободно.
func (n *Node) ImportPath(name string) (string, error) {
	if err := n.readPaths(); err != nil {
		return "", err
	}
	for _, entry := range n.entrypoints {
		file, ok := entry.(*source.File)
		if !ok {
			continue
		}
		if path := source.ImportPath(file, name); path != "" {
			return path, nil
		}
	}

	return "", nil
}

// HasValue — значение с таким именем есть в шаблоне namespace узла.
func (n *Node) HasValue(name string) bool {
	return n.template.Values[name]
}

// HasNamespace — в шаблоне есть дочерний namespace с таким именем.
func (n *Node) HasNamespace(nspace string) bool {
	_, ok := n.template.Children[nspace]
	return ok
}

func (n *Node) Children(nspace string) ([]*Node, error) {
	tpl, ok := n.template.Children[nspace]
	if !ok {
		return nil, fmt.Errorf("maker: Node.Children: child namespace '%s' does not exist", nspace)
	}

	if err := n.readKeys(tpl); err != nil {
		return nil, err
	}

	if len(tpl.Keys) == 0 {
		return n.children[nspace], nil
	}

	// фантомы: файл совпал с шаблоном точки входа (например, лишний файл
	// в директории), но ключа у узла нет
	var out []*Node
	for _, child := range n.children[nspace] {
		if child.keyed {
			out = append(out, child)
		}
	}

	return out, nil
}

func (n *Node) Delete() error {
	if n.template.Name == "" {
		return errors.New("maker: Node.Delete: unable to delete root node")
	}

	if err := n.readPaths(); err != nil {
		return err
	}

	for _, entry := range n.entrypoints {
		if err := source.DeleteNode(entry); err != nil {
			return err
		}
	}

	n.parent.children[n.template.Name] = slicesHelper.Delete(n.parent.children[n.template.Name], n)

	return nil
}

// Move переносит узел к другому родителю того же namespace последним среди
// Children. Записи узла переезжают из файлов старого родителя в файлы нового без
// изменений, кроме вставок старого родителя: они получают значения нового. Id узла и
// детей сохраняются. Ошибка — до любых изменений. Узел, точка входа которого — файл или
// папка, не переносится.
func (n *Node) Move(parent *Node) error {
	if parent == nil || n.parent == nil || parent.template.Children[n.template.Name] != n.template {
		return fmt.Errorf("maker: Node.Move: parent does not have child namespace '%s'", n.template.Name)
	}
	if parent == n.parent {
		return nil
	}

	srcParents, err := n.moveTargets(parent)
	if err != nil {
		return err
	}

	for i, entry := range n.entrypoints {
		if err := source.Move(entry, srcParents[i]); err != nil {
			return err
		}
		if err := rebindInserts(entry, n.parent, parent); err != nil {
			return err
		}
	}

	nspace := n.template.Name
	n.parent.children[nspace] = slicesHelper.Delete(n.parent.children[nspace], n)
	parent.children[nspace] = append(parent.children[nspace], n)
	n.parent = parent

	return nil
}

// moveTargets читает файлы узла и нового родителя и возвращает узлы исходника, в которые
// переедут точки входа n, по порядку entrypoints.
func (n *Node) moveTargets(parent *Node) ([]source.Node, error) {
	if err := n.readPaths(); err != nil {
		return nil, err
	}

	out := make([]source.Node, len(n.entrypoints))
	for i, entry := range n.entrypoints {
		srcParent, err := parent.entryParent(entry.GetTemplate().Parent())
		if err != nil {
			return nil, fmt.Errorf("maker: Node.Move: %w", err)
		}
		if err := source.CheckMove(entry, srcParent); err != nil {
			return nil, err
		}
		out[i] = srcParent
	}

	return out, nil
}

// rebindInserts передаёт вставки предков from внутри src таким же предкам to вместе с их
// значениями. Вставки самого узла и его детей не меняются.
func rebindInserts(src source.Node, from, to *Node) error {
	if ins, ok := src.(*source.Insert); ok && !ins.Detached {
		name := ins.Template.Name
		oldOwner, newOwner := from.getCurrentOrParent(ins.Template.Namespace), to.getCurrentOrParent(ins.Template.Namespace)
		if oldOwner != newOwner {
			oldOwner.inserts[name] = slicesHelper.Delete(oldOwner.inserts[name], ins)
			newOwner.inserts[name] = append(newOwner.inserts[name], ins)
			if err := ins.SetValue(newOwner.values[name]); err != nil {
				return err
			}
		}
	}

	for _, child := range source.GetChildren(src) {
		if err := rebindInserts(child, from, to); err != nil {
			return err
		}
	}

	return nil
}

// Flush apply changes to file system.
// Nodes cannot be rolled back.
func (n *Node) Flush() error {
	for _, src := range n.entrypoints {
		if err := source.SaveRecursive(src); err != nil {
			return err
		}
	}

	return nil
}

func (n *Node) getCurrentOrParent(nspace string) *Node {
	for ; n != nil; n = n.parent {
		if n.template.Name == nspace {
			return n
		}
	}
	return nil
}

func (n *Node) readKeys(tpl *template.Namespace) error {
	// дети могут появиться раньше чтения ключей: из точек входа, которые
	// прочитались вместе с родительской директорией (например, файлы с не
	// ключевой вставкой в имени), поэтому прочитанность ключей учитывается отдельно
	if n.keysRead[tpl.Name] {
		return nil
	}

	n.keysRead[tpl.Name] = true
	if _, ok := n.children[tpl.Name]; !ok {
		n.children[tpl.Name] = []*Node{}
	}

	// ключ вложенного дочернего шаблона лежит в файле, который является
	// точкой входа не текущего узла, а одного из родителей
	for _, tplKey := range tpl.Keys {
		if err := n.readUp(tplKey); err != nil {
			return err
		}
	}

	// ключ в файле самого ребёнка: через родителя читается только первый такой файл
	for _, child := range slices.Clone(n.children[tpl.Name]) {
		for _, tplKey := range tpl.Keys {
			if _, err := readSourceByTemplate(child, tplKey); err != nil {
				return err
			}
		}
	}

	return nil
}

func (n *Node) readPaths() error {
	for _, tpl := range n.template.Paths {
		if err := n.readUp(tpl); err != nil {
			return err
		}
	}

	return nil
}

// readUp читает исходник шаблона через ближайший узел (текущий или родительский),
// в точках входа которого этот шаблон есть.
func (n *Node) readUp(tpl template.Fs) error {
	for node := n; node != nil; node = node.parent {
		isFound, err := readSourceByTemplate(node, tpl)
		if err != nil || isFound {
			return err
		}
	}

	return nil
}

// ensureCondEntries заводит пустые условные записи (`⏩▶⬇Ns➡Flag↔…◀⏪`), которых у
// узла нет: в файле запись есть только при непустом значении, поэтому у прочитанного
// узла без значения её нет, и без неё значение нельзя было бы поставить. Запись
// встаёт перед записью следующего по порядку узла, у которого она есть.
func (n *Node) ensureCondEntries() error {
	if n.parent == nil {
		return nil
	}
	for _, tplEntry := range n.template.Entrypoints {
		if !template.IsCondEntry(tplEntry) || n.getEntryByTemplate(tplEntry) != nil {
			continue
		}

		// чтение файла может найти запись узла
		srcParent, err := n.parent.entryParent(tplEntry.Parent())
		if errors.Is(err, errParentNotFound) {
			continue // файла нет: записывать некуда
		}
		if err != nil {
			return err
		}
		if n.getEntryByTemplate(tplEntry) != nil {
			continue
		}

		var srcBefore source.Node
		siblings := n.parent.children[n.template.Name]
		for _, sib := range siblings[slices.Index(siblings, n)+1:] {
			if srcBefore = sib.getEntryByTemplate(tplEntry); srcBefore != nil {
				break
			}
		}

		srcEntry, err := source.CreateEntryBefore(tplEntry, srcParent, srcBefore)
		if err != nil {
			return err
		}
		n.entrypoints = append(n.entrypoints, srcEntry)
		if err := setInserts(n, srcEntry); err != nil {
			return err
		}
	}

	return nil
}

func (n *Node) getEntryByTemplate(tpl template.Node) source.Node {
	for _, entry := range n.entrypoints {
		if tpl == entry.GetTemplate() {
			return entry
		}
	}
	return nil
}

// entryParent — узел исходника, в который вставляется точка входа нового дочернего
// узла. Недостающие статические директории на пути к нему создаются.
func (n *Node) entryParent(tpl template.Node) (source.Node, error) {
	if src := findSourceByTemplate(n, tpl); src != nil {
		return src, nil
	}

	if _, err := readSourceRecursive(n, tpl); err != nil && !errors.Is(err, errSourceNotFound) {
		return nil, err
	}
	if src := findSourceByTemplate(n, tpl); src != nil {
		return src, nil
	}

	dirTpl, ok := tpl.(*template.Dir)
	if !ok {
		return nil, errParentNotFound
	}
	for _, entry := range n.entrypoints {
		entryFs, ok := entry.(source.Fs)
		if ok && template.IsChildOrCurrent(entry.GetTemplate(), tpl) {
			return source.CreatePath(entryFs, dirTpl)
		}
	}

	return nil, errParentNotFound
}

var errParentNotFound = errors.New("maker: parent source node not found")

var errSourceNotFound = errors.New("maker: findSourceByTemplate: node not found")

func findSourceByTemplate(node *Node, tpl template.Node) source.Node {
	for _, src := range node.entrypoints {
		if template.IsChildOrCurrent(src.GetTemplate(), tpl) {
			return source.FindChildByTemplate(src, tpl)
		}
	}
	return nil
}

func readSourceRecursive(node *Node, tpl template.Node) (source.Node, error) {
	for _, parentTpl := range node.template.Entrypoints {
		if !template.IsChildOrCurrent(parentTpl, tpl) {
			continue
		}

		src := node.getEntryByTemplate(parentTpl)
		if src == nil {
			var err error
			src, err = readSourceRecursive(node.parent, parentTpl)
			if err != nil {
				return nil, err
			}
			if src == nil {
				break
			}
		}

		foundNode := source.FindChildByTemplate(src, tpl)
		if foundNode != nil {
			return foundNode, nil
		}

		tplFs, err := template.UpToFsNode(tpl)
		if err != nil {
			return nil, err
		}

		isFound, err := readSourceByTemplate(node, tplFs)
		if err != nil {
			return nil, err
		}

		if !isFound {
			break
		}

		foundNode = source.FindChildByTemplate(src, tpl)
		if foundNode == nil {
			break
		}

		return foundNode, nil
	}

	return nil, errSourceNotFound
}

func readSourceByTemplate(node *Node, tpl template.Fs) (bool, error) {
	var isFound bool

	for _, entry := range node.entrypoints {
		if !template.IsChildOrCurrent(entry.GetTemplate(), tpl) {
			continue
		}

		sources, err := source.Read(entry.(source.Fs), tpl)
		if err != nil {
			return false, err
		}

		processed := make(map[source.Node]bool)
		for _, src := range sources {
			// исходник внутри точки входа дочернего namespace (файл или папка, в том
			// числе на несколько уровней выше) разбирается с самой внешней такой точки:
			// иначе вставки дочерних namespace окажутся на уровне текущего узла
			if outer := outerChildEntry(node, entry, src); outer != nil {
				src = outer
			}
			if processed[src] {
				continue
			}
			processed[src] = true

			if err := getInserts(node, src); err != nil {
				return false, err
			}
		}

		isFound = true
		break
	}

	return isFound, nil
}

// hasDetachedMerge — у точки входа есть отсоединённая вставка имени дочернего
// namespace или вставка имени с пустым значением.
func hasDetachedMerge(node *Node, src source.Node) bool {
	for _, child := range mergeCandidates(src) {
		i, ok := child.(*source.Insert)
		if !ok || !i.Template.ForMerge || node.getCurrentOrParent(i.Template.Namespace) != nil {
			continue
		}
		if i.Detached || i.Value == "" {
			return true
		}
	}

	return false
}

// mergeCandidates — узлы записи, среди которых ищется вставка имени узла: дети записи, а у
// условной записи (`⏩▶⬇Ns➡Flag↔…◀⏪`) — и вставки внутри её условия.
func mergeCandidates(src source.Node) []source.Node {
	children := source.GetChildren(src)
	if !template.IsCondEntry(src.GetTemplate()) {
		return children
	}
	out := slices.Clone(children)
	for _, child := range children {
		out = append(out, source.GetChildren(child)...)
	}

	return out
}

// resolveAdjacentInserts делит текст двух вставок подряд (▶ControllerName◀▶EndpointName◀):
// регулярное выражение делит его произвольно, поэтому граница берётся по уже
// известному значению одной из вставок. Если граница не находится, обе вставки
// помечаются Detached и не обновляются, чтобы не испортить код.
func resolveAdjacentInserts(node *Node, children []source.Node) {
	for i := 0; i+1 < len(children); i++ {
		a, okA := children[i].(*source.Insert)
		b, okB := children[i+1].(*source.Insert)
		if !okA || !okB || len(a.Template.Items) > 0 || len(b.Template.Items) > 0 {
			continue
		}
		if !adjacentInTemplate(a.Template, b.Template) {
			continue
		}

		text := a.Value + b.Value

		if known, ok := knownInsertText(node, a); ok && strings.HasPrefix(text, known) {
			a.Value, b.Value = known, text[len(known):]
			continue
		}
		if known, ok := knownInsertText(node, b); ok && strings.HasSuffix(text, known) {
			a.Value, b.Value = text[:len(text)-len(known)], known
			continue
		}

		a.Detached = true
		b.Detached = true
	}
}

// adjacentInTemplate — вставки идут подряд в одном списке узлов шаблона
// (а не, например, последняя вставка имени файла и первая вставка содержимого).
func adjacentInTemplate(a, b *template.Insert) bool {
	if a.Parent() != b.Parent() {
		return false
	}

	var siblings [][]template.Node
	switch p := a.Parent().(type) {
	case *template.File:
		siblings = [][]template.Node{p.Name, p.Content}
	case *template.Dir:
		siblings = [][]template.Node{p.Name}
	case *template.Template:
		siblings = [][]template.Node{p.Items}
	case *template.Insert:
		siblings = [][]template.Node{p.Items}
	case *template.Import:
		siblings = [][]template.Node{p.Name, p.Alias}
	}

	for _, list := range siblings {
		for i := 0; i+1 < len(list); i++ {
			if list[i] == template.Node(a) && list[i+1] == template.Node(b) {
				return true
			}
		}
	}

	return false
}

// knownInsertText — текст вставки по уже известному значению её namespace.
func knownInsertText(node *Node, ins *source.Insert) (string, bool) {
	owner := node.getCurrentOrParent(ins.Template.Namespace)
	if owner == nil {
		return "", false
	}

	value := owner.values[ins.Template.Name]
	if value == "" {
		return "", false
	}
	if ins.Template.Func != nil {
		value = ins.Template.Func(value)
	}

	return value, true
}

// outerChildEntry — самая внешняя точка входа дочернего namespace среди src и его
// предков ниже entry; nil — такой нет.
func outerChildEntry(node *Node, entry, src source.Node) source.Node {
	var outer source.Node
	for current := src; current != nil && current != entry; current = current.GetParent() {
		if isChildEntry(node, current) {
			outer = current
		}
	}

	return outer
}

// isChildEntry — файл или папка является точкой входа дочернего (не текущего и не
// родительского) namespace.
func isChildEntry(node *Node, src source.Node) bool {
	var name []source.Stringer
	switch fs := src.(type) {
	case *source.File:
		name = fs.Name
	case *source.Dir:
		name = fs.Name
	default:
		return false
	}
	if !template.IsEntry(src.GetTemplate()) {
		return false
	}

	for _, child := range name {
		ins, ok := child.(*source.Insert)
		if !ok || !ins.Template.ForMerge {
			continue
		}
		if node.getCurrentOrParent(ins.Template.Namespace) == nil {
			return true
		}
	}

	return false
}

func setInserts(node *Node, src source.Node) error {
	if ins, ok := src.(*source.Insert); ok {
		node = node.getCurrentOrParent(ins.Template.Namespace)
		if node == nil {
			return fmt.Errorf("maker: Node.setInserts: namespace '%s' does not exist", ins.Template.Namespace)
		}

		node.inserts[ins.Template.Name] = append(node.inserts[ins.Template.Name], ins)

		// значение по умолчанию пишется, если значения при создании нет; становится значением узла
		if _, ok := node.values[ins.Template.Name]; !ok && ins.Template.HasDefault {
			node.values[ins.Template.Name] = ins.Template.Default
		}

		if err := ins.SetValue(node.values[ins.Template.Name]); err != nil {
			return err
		}
	}

	for _, child := range source.GetChildren(src) {
		if err := setInserts(node, child); err != nil {
			return err
		}
	}

	return nil
}

func getInserts(node *Node, src source.Node) error {
	if ins, ok := src.(*source.Insert); ok && ins.Parent != nil {
		resolveAdjacentInserts(node, source.GetChildren(ins.Parent))
	}
	resolveAdjacentInserts(node, source.GetChildren(src))

	if ins, ok := src.(*source.Insert); ok && !ins.Detached {
		nodeForInsert := node.getCurrentOrParent(ins.Template.Namespace)
		if nodeForInsert == nil {
			return fmt.Errorf("maker: Node.getInserts: namespace '%s' does not exist", ins.Template.Namespace)
		}
		if !slices.Contains(nodeForInsert.inserts[ins.Template.Name], ins) {
			nodeForInsert.inserts[ins.Template.Name] = append(nodeForInsert.inserts[ins.Template.Name], ins)
		}
		if ins.Template.IsKey {
			nodeForInsert.values[ins.Template.Name] = ins.Value
			nodeForInsert.keyed = true
		}
		if !ins.Template.IsKey && ins.Value == "" && source.NotInFile(ins) {
			// текста в файле нет — значение берётся из узла, чтобы строка
			// появилась с ним, когда будет написана
			ins.Value = nodeForInsert.values[ins.Template.Name]
		}
	}

	if template.IsEntry(src.GetTemplate()) {
		var ins *source.Insert
		for _, child := range mergeCandidates(src) {
			i, ok := child.(*source.Insert)
			if !ok || !i.Template.ForMerge || i.Detached {
				continue
			}
			if parent := node.getCurrentOrParent(i.Template.Namespace); parent != nil {
				continue
			}

			ins = i
			break
		}

		if ins == nil || ins.Value == "" {
			// имя дочернего узла не определилось (вставки отсоединены или
			// значение пустое): строка остаётся обычным кодом
			if hasDetachedMerge(node, src) {
				return nil
			}
			if ins == nil {
				return errors.New("engine: getInserts: namespace name not found")
			}
		}

		var child *Node
		for _, ch := range node.children[ins.Template.Namespace] {
			if strcase.ToSnake(ch.values[ins.Template.Name]) == strcase.ToSnake(ins.Value) {
				child = ch
				break
			}
		}

		if child == nil {
			childTpl, ok := node.template.Children[ins.Template.Namespace]
			if !ok {
				return fmt.Errorf("engine: getInserts: child namespace '%s' does not exist", strcase.ToSnake(ins.Template.Namespace))
			}

			// значение для слияния: если ключ прочитается позже, он его перезапишет,
			// а узел из другой точки входа найдёт этот узел по имени
			child = newNode(uuid.New(), childTpl, node, map[string]string{
				ins.Template.Name: ins.Value,
			})
			node.children[ins.Template.Namespace] = append(node.children[ins.Template.Namespace], child)
		}

		if !slices.Contains(child.entrypoints, src) {
			child.entrypoints = append(child.entrypoints, src)
		}
		node = child
	}

	for _, child := range source.GetChildren(src) {
		if err := getInserts(node, child); err != nil {
			return err
		}
	}

	return nil
}

func newNode(id uuid.UUID, tpl *template.Namespace, parent *Node, values map[string]string) *Node {
	if values == nil {
		values = make(map[string]string)
	}

	return &Node{
		id,
		tpl,
		parent,
		make(map[string][]*Node),
		nil,
		make(map[string][]*source.Insert),
		values,
		make(map[string]bool),
		false,
	}
}

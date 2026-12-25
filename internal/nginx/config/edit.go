package config

import (
	"fmt"
	"sort"
	"strings"
)

// Edit replaces source[Start:End] with Text. Start and End are byte offsets
// into the original source.
type Edit struct {
	Start int
	End   int
	Text  string
}

// ApplyEdits applies a set of non-overlapping edits to source. Edits are
// sorted and applied from the end so earlier offsets remain valid.
func ApplyEdits(source string, edits []Edit) (string, error) {
	if len(edits) == 0 {
		return source, nil
	}
	sorted := make([]Edit, len(edits))
	copy(sorted, edits)
	for _, e := range sorted {
		if e.Start < 0 || e.End < e.Start || e.End > len(source) {
			return "", fmt.Errorf("编辑范围无效：[%d,%d)", e.Start, e.End)
		}
		if strings.ContainsAny(e.Text, "\x00") {
			return "", fmt.Errorf("编辑内容包含非法字符")
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})
	for i := 1; i < len(sorted); i++ {
		prev, cur := sorted[i-1], sorted[i]
		if cur.Start < prev.End || (cur.Start == prev.Start && cur.Start == cur.End && prev.Start == prev.End) {
			return "", fmt.Errorf("编辑区域冲突：[%d,%d) 与 [%d,%d)", prev.Start, prev.End, cur.Start, cur.End)
		}
	}
	out := source
	for i := len(sorted) - 1; i >= 0; i-- {
		e := sorted[i]
		out = out[:e.Start] + e.Text + out[e.End:]
	}
	return out, nil
}

// FormatArg formats a directive argument, quoting it when needed.
func FormatArg(value string) string {
	if value == "" {
		return `""`
	}
	needsQuote := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if isSpace(ch) || ch == ';' || ch == '{' || ch == '}' || ch == '#' || ch == '"' || ch == '\'' {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return value
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(value[i])
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(value[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

func formatDirective(name string, args ...string) string {
	var b strings.Builder
	b.WriteString(name)
	for _, arg := range args {
		b.WriteByte(' ')
		b.WriteString(FormatArg(arg))
	}
	b.WriteByte(';')
	return b.String()
}

func validateValue(value string) error {
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("参数不能包含换行或控制字符")
	}
	return nil
}

// ReplaceArgument replaces argument index (0-based) of d.
func ReplaceArgument(source string, d *Directive, index int, value string) (Edit, error) {
	if d == nil {
		return Edit{}, fmt.Errorf("找不到目标指令")
	}
	if index < 0 || index >= len(d.Args) {
		return Edit{}, fmt.Errorf("%s 缺少第 %d 个参数", d.Name, index+1)
	}
	if err := validateValue(value); err != nil {
		return Edit{}, err
	}
	tok := d.Args[index]
	return Edit{Start: tok.Start, End: tok.End, Text: FormatArg(value)}, nil
}

// ReplaceArgumentValue applies ReplaceArgument directly to source.
func ReplaceArgumentValue(source string, d *Directive, index int, value string) (string, error) {
	edit, err := ReplaceArgument(source, d, index, value)
	if err != nil {
		return "", err
	}
	return ApplyEdits(source, []Edit{edit})
}

// SetDirective replaces a simple directive with name and args, preserving the
// original indentation and surrounding layout.
func SetDirective(source string, d *Directive, name string, args ...string) (Edit, error) {
	if d == nil {
		return Edit{}, fmt.Errorf("找不到目标指令")
	}
	if d.Block {
		return Edit{}, fmt.Errorf("%s 是配置块，不能按单条指令替换", d.Name)
	}
	for _, arg := range args {
		if err := validateValue(arg); err != nil {
			return Edit{}, err
		}
	}
	return Edit{Start: d.NameToken.Start, End: d.End, Text: formatDirective(name, args...)}, nil
}

// AppendArgument adds an argument to the end of a simple directive.
func AppendArgument(source string, d *Directive, value string) (Edit, error) {
	if d == nil {
		return Edit{}, fmt.Errorf("找不到目标指令")
	}
	if d.Block || d.Semicolon < 0 {
		return Edit{}, fmt.Errorf("%s 不是单条指令", d.Name)
	}
	if err := validateValue(value); err != nil {
		return Edit{}, err
	}
	return Edit{Start: d.Semicolon, End: d.Semicolon, Text: " " + FormatArg(value)}, nil
}

func lineStart(source string, pos int) int {
	if pos > len(source) {
		pos = len(source)
	}
	i := pos
	for i > 0 && source[i-1] != '\n' {
		i--
	}
	return i
}

func lineEnd(source string, pos int) int {
	if pos > len(source) {
		pos = len(source)
	}
	i := pos
	for i < len(source) && source[i] != '\n' {
		i++
	}
	if i < len(source) {
		i++
	}
	return i
}

func lineIndent(source string, pos int) string {
	start := lineStart(source, pos)
	i := start
	for i < len(source) && (source[i] == ' ' || source[i] == '\t') {
		i++
	}
	return source[start:i]
}

// RemoveDirective removes a directive. If the directive occupies its own line
// (possibly with an inline comment), the complete line is removed.
func RemoveDirective(source string, d *Directive) Edit {
	if d == nil {
		return Edit{}
	}
	ls := lineStart(source, d.Start)
	le := lineEnd(source, d.End)
	before := source[ls:d.Start]
	afterEnd := d.End
	if le > 0 && le <= len(source) && source[le-1] == '\n' {
		afterEnd = le - 1
	}
	after := source[d.End:afterEnd]
	trimmedAfter := strings.TrimSpace(strings.TrimSuffix(after, "\r"))
	if strings.TrimSpace(strings.TrimSuffix(before, "\r")) == "" &&
		(trimmedAfter == "" || strings.HasPrefix(trimmedAfter, "#")) {
		return Edit{Start: ls, End: le}
	}
	start, end := d.Start, d.End
	// Remove one adjacent space when deleting inline content.
	for end < len(source) && (source[end] == ' ' || source[end] == '\t') {
		end++
	}
	if start == end {
		for start > 0 && (source[start-1] == ' ' || source[start-1] == '\t') {
			start--
		}
	}
	return Edit{Start: start, End: end}
}

// RemoveBlock removes a block directive and its complete line when isolated.
func RemoveBlock(source string, d *Directive) Edit {
	return RemoveDirective(source, d)
}

// childIndent determines the indentation to use for a new child of parent.
func childIndent(source string, parent *Directive) string {
	if len(parent.Children) > 0 {
		return lineIndent(source, parent.Children[0].Start)
	}
	return lineIndent(source, parent.Start) + "    "
}

// insertionEdit builds an edit that inserts text as the last child of parent.
func insertionEdit(source string, parent *Directive, text string) (Edit, error) {
	if parent == nil || !parent.Block || parent.Close < 0 {
		return Edit{}, fmt.Errorf("目标不是可插入的配置块")
	}
	closeLine := lineStart(source, parent.Close)
	if closeLine >= len(source) {
		return Edit{}, fmt.Errorf("配置块位置无效")
	}
	between := source[closeLine:parent.Close]
	if strings.TrimSpace(strings.TrimSuffix(between, "\r")) == "" && closeLine > 0 && source[closeLine-1] == '\n' {
		// Typical multi-line block: insert before the line containing '}'.
		return Edit{Start: closeLine, End: closeLine, Text: text}, nil
	}
	// Single-line block such as "server {}" or "server { foo; }".
	indent := lineIndent(source, parent.Start)
	return Edit{Start: parent.Close, End: parent.Close, Text: "\n" + text + indent}, nil
}

// InsertDirective inserts a simple directive as the last child of parent.
func InsertDirective(source string, parent *Directive, name string, args ...string) (Edit, error) {
	if parent == nil || !parent.Block {
		return Edit{}, fmt.Errorf("目标不是配置块")
	}
	for _, arg := range args {
		if err := validateValue(arg); err != nil {
			return Edit{}, err
		}
	}
	indent := childIndent(source, parent)
	text := indent + formatDirective(name, args...) + "\n"
	return insertionEdit(source, parent, text)
}

// InsertBlock inserts a new block directive as the last child of parent.
// body is the raw content inside the block; each non-empty line is indented
// automatically.
func InsertBlock(source string, parent *Directive, name string, args []string, body string) (Edit, error) {
	if parent == nil || !parent.Block {
		return Edit{}, fmt.Errorf("目标不是配置块")
	}
	for _, arg := range args {
		if err := validateValue(arg); err != nil {
			return Edit{}, err
		}
	}
	indent := childIndent(source, parent)
	inner := indent + "    "
	var b strings.Builder
	b.WriteString(indent)
	b.WriteString(name)
	for _, arg := range args {
		b.WriteByte(' ')
		b.WriteString(FormatArg(arg))
	}
	b.WriteString(" {\n")
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if line == "" {
			b.WriteByte('\n')
			continue
		}
		b.WriteString(inner)
		b.WriteString(strings.TrimLeft(line, " \t"))
		b.WriteByte('\n')
	}
	b.WriteString(indent)
	b.WriteString("}\n")
	return insertionEdit(source, parent, b.String())
}

// InsertDirectiveText inserts a preformatted directive line (without leading
// indentation) as the last child of parent. Useful for multi-line text.
func InsertDirectiveText(source string, parent *Directive, lines ...string) (Edit, error) {
	if parent == nil || !parent.Block {
		return Edit{}, fmt.Errorf("目标不是配置块")
	}
	indent := childIndent(source, parent)
	var b strings.Builder
	for _, line := range lines {
		for _, part := range strings.Split(line, "\n") {
			if part != "" {
				b.WriteString(indent)
				b.WriteString(part)
			}
			b.WriteByte('\n')
		}
	}
	return insertionEdit(source, parent, b.String())
}

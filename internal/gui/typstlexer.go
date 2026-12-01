package gui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
)

// 前瞻沿用词法状态，避免在代码、原始文本或注释里闭合强调，
// 也避免把内容块外的分隔符认作结尾。
func (l *typstLine) span(i int) bool {
	line, n := l.line, len(l.line)
	c := line[i]
	// 将结尾放在行末，避免前瞻再次启动前瞻。
	probe := typstLine{typstState: l.typstState, embed: l.embed, line: line,
		markerAt: -1, spanEnd: n, lookahead: true}
	for j := i + 1; j < n; {
		if probe.raw == 0 && probe.comment == 0 && !probe.str && probe.embed == typstNone && probe.context() == typstContent && probe.depth == l.depth {
			if line[j] == ']' && probe.depth > 0 {
				return false
			}
			if line[j] == c && !typstInWord(line, j) {
				l.spanEnd = j
				l.spanKind = editor.TokenStrong
				if c == '_' {
					l.spanKind = editor.TokenEmphasis
				}
				l.add(i+1, l.spanKind)
				return true
			}
		}
		j = probe.next(j)
	}
	return false
}

func (l *typstLine) lineStart(i int) int {
	line, n := l.line, len(l.line)
	c := line[i]
	end := func(j int) bool { return j >= n || line[j] == ' ' || line[j] == '\t' }
	switch {
	case c == '=':
		j := i
		for j < n && line[j] == '=' {
			j++
		}
		if end(j) {
			l.headings |= 1 << l.depth
			l.add(j, editor.TokenHeading)
			return j
		}
	case (c == '-' || c == '+') && end(i+1):
		l.add(i+1, editor.TokenPunctuation)
		return i + 1
	case c >= '0' && c <= '9':
		j := i
		for j < n && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j < n && line[j] == '.' && end(j+1) {
			l.add(j+1, editor.TokenPunctuation)
			return j + 1
		}
	case c == '/' && i+1 < n && line[i+1] == ' ':
		// 术语列表的描述从冒号后开始。
		if colon := strings.IndexByte(line[i:], ':'); colon > 0 {
			l.add(i+1, editor.TokenPunctuation)
			l.add(i+colon, editor.TokenStrong)
			l.add(i+colon+1, editor.TokenPunctuation)
			return i + colon + 1
		}
	}
	return i
}

func (l *typstLine) markup(i int) int {
	line, n := l.line, len(l.line)
	if l.spanEnd >= 0 && i >= l.spanEnd {
		if i == l.spanEnd {
			l.add(i+1, l.spanKind)
			l.spanEnd = -1
			return i + 1
		}
		l.spanEnd = -1
	}
	if i < l.markerAt {
		l.add(l.markerAt, l.textKind())
		return l.markerAt
	}
	if i == l.markerAt && l.spanEnd < 0 {
		if j := l.lineStart(i); j > i {
			return j
		}
	}
	if end := l.commentStart(i); end > i {
		return end
	}
	c := line[i]
	var next byte
	if i+1 < n {
		next = line[i+1]
	}
	switch {
	case c == '\\':
		e := typstEscapeEnd(line, i)
		l.add(e, editor.TokenEscape)
		return e
	case c == '#':
		return l.hash(i)
	case c == '$':
		l.add(i+1, editor.TokenPunctuation)
		l.push(typstMath)
		return i + 1
	case c == '`':
		return l.rawStart(i)
	case c == '[' && l.depth > 0:
		l.add(i+1, editor.TokenPunctuation)
		l.push(typstContent)
		return i + 1
	case c == ']' && l.depth > 0:
		l.add(i+1, editor.TokenPunctuation)
		l.close(typstContent, i+1)
		return i + 1
	case c == '@':
		if j := typstRefEnd(line, i+1); j > i+1 {
			l.add(j, editor.TokenLink)
			return j
		}
	case c == '<':
		if j := typstLabelEnd(line, i+1); j > i+1 && j < n && line[j] == '>' {
			l.add(j+1, editor.TokenTag)
			return j + 1
		}
	case (c == '*' || c == '_') && l.spanEnd < 0 && !typstInWord(line, i):
		if l.span(i) {
			return i + 1
		}
	case c == 'h' && (strings.HasPrefix(line[i:], "http://") || strings.HasPrefix(line[i:], "https://")):
		j := i
		for j < n && !typstSpace(line[j]) && line[j] != '<' && line[j] != '>' && line[j] != '"' {
			j++
		}
		for j > i && strings.IndexByte(".,;:!?)]", line[j-1]) >= 0 {
			j--
		}
		l.add(j, editor.TokenLink)
		return j
	case c == '~':
		l.add(i+1, editor.TokenEscape)
		return i + 1
	case c == '-' && next == '-':
		j := i + 2
		if j < n && line[j] == '-' {
			j++
		}
		l.add(j, editor.TokenEscape)
		return j
	case c == '.' && strings.HasPrefix(line[i:], "..."):
		l.add(i+3, editor.TokenEscape)
		return i + 3
	}
	j := i + 1
	if c >= utf8.RuneSelf {
		_, w := utf8.DecodeRuneInString(line[i:])
		j = i + w
	}
	for j < n && !typstMarkupStop(line[j]) {
		j++
	}
	l.add(j, l.textKind())
	return j
}

func (l *typstLine) hash(i int) int {
	if typstPrimaryStart(l.line[i+1:]) {
		l.add(i+1, editor.TokenMeta)
		l.embed = typstPrimary
		return i + 1
	}
	l.add(i+1, l.textKind())
	return i + 1
}

func (l *typstLine) ident(i int) int {
	line, n := l.line, len(l.line)
	j := i
	for j < n && typstIdentPart(line[j:]) {
		_, w := utf8.DecodeRuneInString(line[j:])
		j += w
	}
	for j > i+1 && line[j-1] == '-' {
		j--
	}
	var kind editor.TokenKind
	switch line[i:j] {
	case "let", "set", "show", "import", "include", "return", "break", "continue":
		kind = editor.TokenKeyword
		if l.embed == typstPrimary {
			l.embed = typstStatement
		}
	case "if", "for", "while", "context":
		kind = editor.TokenKeyword
		if l.embed == typstPrimary {
			l.embed = typstFlow
		}
	case "else", "as", "in", "not", "and", "or":
		kind = editor.TokenKeyword
		l.afterPrimary()
	case "none", "auto", "true", "false":
		kind = editor.TokenConstant
		l.afterPrimary()
	default:
		var after byte
		if j < n {
			after = line[j]
		}
		kind = editor.TokenVariable
		switch {
		case after == '(' || after == '[':
			kind = editor.TokenFunction
		case i > 0 && line[i-1] == '.' && (i < 2 || line[i-2] != '.'):
			kind = editor.TokenProperty
		case l.context() == typstParen || l.context() == typstBlock || l.embed == typstStatement:
			// 例如 size: 11pt 中的具名参数。
			k := j
			for k < n && typstSpace(line[k]) {
				k++
			}
			if k < n && line[k] == ':' && (k+1 >= n || line[k+1] != ':') {
				kind = editor.TokenProperty
			}
		}
		l.afterPrimary()
	}
	l.add(j, kind)
	return j
}

func (l *typstLine) code(i int) int {
	line, n := l.line, len(l.line)
	c := line[i]
	if !l.continuesCode(i) {
		l.embed = typstNone
		return i
	}
	if end := l.commentStart(i); end > i {
		return end
	}
	var next byte
	if i+1 < n {
		next = line[i+1]
	}
	switch {
	case typstSpace(c):
		return l.whitespace(i)
	case c == '"':
		l.afterPrimary()
		return l.stringBody(i + 1)
	case c == '`':
		l.afterPrimary()
		return l.rawStart(i)
	case typstNumberStart(line[i:]):
		j := typstNumberEnd(line, i)
		l.add(j, editor.TokenNumber)
		l.afterPrimary()
		return j
	case typstIdentStart(line[i:]):
		return l.ident(i)
	case c == '(':
		l.add(i+1, editor.TokenPunctuation)
		l.push(typstParen)
		return i + 1
	case c == '{':
		l.add(i+1, editor.TokenPunctuation)
		l.push(typstBlock)
		return i + 1
	case c == '[':
		l.add(i+1, editor.TokenPunctuation)
		depth := l.depth
		l.push(typstContent)
		if l.depth > depth {
			// 内容块开头也允许标题和列表标记。
			l.markerAt = n - len(strings.TrimLeft(line[i+1:], " \t"))
		}
		return i + 1
	case c == '$':
		l.add(i+1, editor.TokenPunctuation)
		l.push(typstMath)
		return i + 1
	case c == ')' || c == '}' || c == ']':
		l.add(i+1, editor.TokenPunctuation)
		kind := typstParen
		switch c {
		case '}':
			kind = typstBlock
		case ']':
			kind = typstContent
		}
		l.close(kind, i+1)
		return i + 1
	case c == '<':
		if j := typstLabelEnd(line, i+1); j > i+1 && j < n && line[j] == '>' {
			l.add(j+1, editor.TokenTag)
			return j + 1
		}
	case c == '.':
		if i+1 < n && typstIdentStart(line[i+1:]) {
			l.add(i+1, editor.TokenPunctuation)
			return l.ident(i + 1)
		}
		if next == '.' {
			l.add(i+2, editor.TokenOperator)
			return i + 2
		}
		l.add(i+1, editor.TokenPunctuation)
		return i + 1
	case c == ';':
		l.embed = typstNone
		l.add(i+1, editor.TokenPunctuation)
		return i + 1
	case c == ',' || c == ':':
		l.add(i+1, editor.TokenPunctuation)
		return i + 1
	}
	if strings.IndexByte("+-*/=!<>%&|^~?", c) >= 0 {
		j := i + 1
		for j < n && strings.IndexByte("+-*/=!<>%&|^~?", line[j]) >= 0 && !(line[j] == '/' && j+1 < n && (line[j+1] == '/' || line[j+1] == '*')) {
			j++
		}
		l.add(j, editor.TokenOperator)
		return j
	}
	_, w := utf8.DecodeRuneInString(line[i:])
	l.add(i+w, editor.TokenText)
	return i + w
}

func (l *typstLine) math(i int) int {
	line, n := l.line, len(l.line)
	if end := l.commentStart(i); end > i {
		return end
	}
	c := line[i]
	switch {
	case c == '$':
		l.add(i+1, editor.TokenPunctuation)
		l.pop(typstMath)
		return i + 1
	case typstSpace(c):
		return l.whitespace(i)
	case c == '\\':
		e := typstEscapeEnd(line, i)
		l.add(e, editor.TokenEscape)
		return e
	case c == '"':
		return l.stringBody(i + 1)
	case c == '#':
		return l.hash(i)
	case c >= '0' && c <= '9':
		j := i
		for j < n && (line[j] >= '0' && line[j] <= '9' || line[j] == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9') {
			j++
		}
		l.add(j, editor.TokenNumber)
		return j
	case c >= utf8.RuneSelf || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		// 数学模式按名称长度区分变量与符号，并识别函数调用。
		j, letters := i, 0
		for j < n {
			r, w := utf8.DecodeRuneInString(line[j:])
			if !unicode.IsLetter(r) && (j == i || !unicode.IsDigit(r) && !unicode.IsMark(r)) {
				break
			}
			j += w
			letters++
		}
		if j == i {
			_, w := utf8.DecodeRuneInString(line[i:])
			l.add(i+w, editor.TokenText)
			return i + w
		}
		kind := editor.TokenVariable
		switch {
		case j < n && line[j] == '(':
			kind = editor.TokenFunction
		case letters > 1:
			kind = editor.TokenConstant
		}
		l.add(j, kind)
		return j
	case strings.IndexByte("+-*/=<>!?|&'^_~:,;.@%", c) >= 0:
		j := i + 1
		for j < n && strings.IndexByte("+-*/=<>!?|&'^_~:,;.@%", line[j]) >= 0 && !(line[j] == '/' && j+1 < n && (line[j+1] == '/' || line[j+1] == '*')) {
			j++
		}
		l.add(j, editor.TokenOperator)
		return j
	case strings.IndexByte("()[]{}", c) >= 0:
		l.add(i+1, editor.TokenPunctuation)
		return i + 1
	}
	l.add(i+1, editor.TokenText)
	return i + 1
}

// 嵌入表达式结束时，让外层重新处理当前位置的字符。
func (l *typstLine) continuesCode(i int) bool {
	rest := l.line[i:]
	switch l.embed {
	case typstPrimary:
		return typstPrimaryStart(rest)
	case typstPostfix:
		return rest[0] == '(' || rest[0] == '[' || rest[0] == '.' && typstIdentStart(rest[1:])
	case typstStatement, typstFlow:
		return rest[0] != ']' || l.context() != typstContent
	default:
		return true
	}
}

func typstPrimaryStart(rest string) bool {
	return rest != "" && (strings.IndexByte("({[\"`", rest[0]) >= 0 ||
		typstNumberStart(rest) || typstIdentStart(rest))
}

func typstNumberStart(rest string) bool {
	c := rest[0]
	return c >= '0' && c <= '9' || c == '.' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9'
}

func (l *typstLine) whitespace(i int) int {
	j := i + 1
	for j < len(l.line) && typstSpace(l.line[j]) {
		j++
	}
	l.add(j, editor.TokenText)
	return j
}

func (l *typstLine) commentStart(i int) int {
	switch rest := l.line[i:]; {
	case strings.HasPrefix(rest, "//"):
		l.add(len(l.line), editor.TokenComment)
		return len(l.line)
	case strings.HasPrefix(rest, "/*"):
		l.comment = 1
		l.add(i+2, editor.TokenComment)
		return i + 2
	default:
		return i
	}
}

func typstSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\f' }

func typstMarkupStop(c byte) bool {
	switch c {
	case '/', '\\', '#', '$', '`', '@', '<', '*', '_', '[', ']', '~', '-', '.', 'h':
		return true
	}
	return false
}

func typstEscapeEnd(line string, i int) int {
	n := len(line)
	if i+1 >= n {
		return n
	}
	if line[i+1] == 'u' && i+2 < n && line[i+2] == '{' {
		if e := strings.IndexByte(line[i+3:], '}'); e >= 0 {
			return i + 4 + e
		}
	}
	_, w := utf8.DecodeRuneInString(line[i+1:])
	return i + 1 + w
}

func typstLabelEnd(line string, i int) int {
	if i >= len(line) || line[i] == '.' || line[i] == ':' {
		return i
	}
	for i < len(line) {
		if c := line[i]; c < utf8.RuneSelf {
			if !typstIdentByte(c) && c != '-' && c != ':' && c != '.' {
				break
			}
			i++
			continue
		}
		r, w := utf8.DecodeRuneInString(line[i:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			break
		}
		i += w
	}
	return i
}

func typstRefEnd(line string, i int) int {
	j := typstLabelEnd(line, i)
	for j > i && (line[j-1] == '.' || line[j-1] == ':') {
		j--
	}
	return j
}

// 中日文和韩文的字符之间允许强调分隔符。
func typstWordy(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsNumber(r)) && r != 'ー' && r != 'ｰ' &&
		!unicode.Is(unicode.Han, r) && !unicode.Is(unicode.Hiragana, r) &&
		!unicode.Is(unicode.Katakana, r) && !unicode.Is(unicode.Hangul, r)
}

func typstInWord(line string, i int) bool {
	if i == 0 || i+1 >= len(line) {
		return false
	}
	a, _ := utf8.DecodeLastRuneInString(line[:i])
	b, _ := utf8.DecodeRuneInString(line[i+1:])
	return typstWordy(a) && typstWordy(b)
}

func typstFenceAt(s string, fence int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == fence {
			return i
		}
		i = j
	}
	return -1
}

func typstNumberEnd(line string, i int) int {
	n := len(line)
	j := i
	for j < n {
		d := line[j]
		switch {
		case d >= '0' && d <= '9', d >= 'a' && d <= 'z', d >= 'A' && d <= 'Z', d == '_', d == '%':
			j++
			continue
		case d == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9':
			j++
			continue
		case (d == '+' || d == '-') && j > i && (line[j-1] == 'e' || line[j-1] == 'E') && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9':
			j++
			continue
		}
		break
	}
	return j
}

func (l *typstLine) inComment(i int) int {
	line := l.line
	j := i
	for j < len(line) {
		switch {
		case strings.HasPrefix(line[j:], "/*"):
			if l.comment < typstMaxComments {
				l.comment++
			}
			j += 2
		case strings.HasPrefix(line[j:], "*/"):
			j += 2
			l.comment--
			if l.comment == 0 {
				l.add(j, editor.TokenComment)
				return j
			}
		default:
			j++
		}
	}
	l.add(j, editor.TokenComment)
	return j
}

func (l *typstLine) stringBody(i int) int {
	line, n := l.line, len(l.line)
	l.str = true
	j := i
	for j < n {
		switch line[j] {
		case '\\':
			e := typstEscapeEnd(line, j)
			l.add(j, editor.TokenString)
			l.add(e, editor.TokenEscape)
			j = e
		case '"':
			l.add(j+1, editor.TokenString)
			l.str = false
			return j + 1
		default:
			j++
		}
	}
	l.add(n, editor.TokenString)
	return n
}

func (l *typstLine) rawBody(i, fence int) int {
	line := l.line
	if e := typstFenceAt(line[i:], fence); e >= 0 {
		l.add(i+e, editor.TokenCode)
		// 行内原始文本的反引号与内容同色，块围栏单独着色。
		kind := editor.TokenCode
		if fence >= 3 {
			kind = editor.TokenPunctuation
		}
		l.add(i+e+fence, kind)
		l.raw = 0
		return i + e + fence
	}
	l.add(len(line), editor.TokenCode)
	l.raw = fence
	return len(line)
}

// 原始文本只在遇到相同长度的反引号围栏时结束。
func (l *typstLine) rawStart(i int) int {
	line, n := l.line, len(l.line)
	run := 1
	for i+run < n && line[i+run] == '`' {
		run++
	}
	switch {
	case run == 2:
		// 两个连续反引号是空的行内原始文本。
		l.add(i+2, editor.TokenCode)
		return i + 2
	case run >= typstStringState:
		l.add(i+run, l.textKind())
		return i + run
	case run < 3:
		l.add(i+run, editor.TokenCode)
		return l.rawBody(i+run, run)
	}
	l.add(i+run, editor.TokenPunctuation)
	j := i + run
	if j < n && typstIdentStart(line[j:]) {
		for j < n && typstIdentPart(line[j:]) {
			_, w := utf8.DecodeRuneInString(line[j:])
			j += w
		}
	}
	l.add(j, editor.TokenType)
	return l.rawBody(j, run)
}

// close 只推断可直接结束的控制流表达式。let、set 等语句由分号或行末结束，
// 括号闭合后仍可能有 and、or、in 等代码。
func (l *typstLine) close(kind, next int) {
	if !l.pop(kind) || l.embed != typstFlow {
		return
	}
	rest := strings.TrimLeft(l.line[next:], " \t")
	if strings.HasPrefix(rest, "else") && (len(rest) == 4 || !typstIdentPart(rest[4:])) {
		return
	}
	if kind == typstParen && typstFlowContinues(rest) {
		return
	}
	l.embed = typstNone
}

func typstFlowContinues(rest string) bool {
	if rest == "" {
		return false
	}
	if strings.IndexByte("+-*/=<>!&|%^.([{", rest[0]) >= 0 {
		return true
	}
	for _, word := range [...]string{"and", "or", "in", "not"} {
		if tail, ok := strings.CutPrefix(rest, word); ok && !typstIdentPart(tail) {
			return true
		}
	}
	return false
}

func (l *typstLine) afterPrimary() {
	if l.embed == typstPrimary {
		l.embed = typstPostfix
	}
}

func (l *typstLine) textKind() editor.TokenKind {
	switch {
	case l.spanEnd >= 0:
		return l.spanKind
	case l.headings != 0:
		return editor.TokenHeading
	default:
		return editor.TokenText
	}
}

func typstIdentStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || unicode.IsLetter(r)
}

func typstIdentPart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

func typstIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

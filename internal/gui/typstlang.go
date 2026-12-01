package gui

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// Typst 分词器移植自 https://github.com/egoist/mygo/pull/832。
var typstLanguage = &editor.Language{
	Name: "Typst", Extensions: []string{".typ"},
	LineComment: "//", BlockComment: [2]string{"/*", "*/"},
	Brackets: []editor.BracketPair{
		{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"},
	},
	AutoClose: []editor.BracketPair{
		{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"}, {Open: `"`, Close: `"`},
	},
	Imports: regexp.MustCompile(`^#import\b`), TabSize: 2, WordChars: "-",
	Tokenizer: editor.TokenizerFunc(tokenizeTypst),
}

const (
	typstContent = iota // [ ]
	typstBlock          // { }
	typstParen          // ( )
	typstMath           // $ $
)

const (
	typstNone      = iota
	typstPostfix   // 可接字段、参数或内容块
	typstStatement // 以分号、换行或外层内容块结束
	typstFlow      // 条件、循环或上下文表达式
	typstPrimary   // 紧跟 #，入栈时转换为 typstPostfix
)

const (
	typstStringState = 127
	typstCommentBase = 128
	typstMaxComments = 256 - typstCommentBase
	typstStackShift  = 12
	typstMaxDepth    = (64 - typstStackShift) / 4
)

// 原始文本、字符串和注释互斥，共用最低 8 位。接下来的 4 位记录栈深度，
// 剩余位记录每层括号的种类和闭合后恢复的嵌入表达式状态。
type typstState struct {
	raw     int
	str     bool
	comment int
	depth   int
	stack   uint64
}

func unpackTypst(state uint64) typstState {
	s := typstState{depth: int(state >> 8 & 15), stack: state >> typstStackShift}
	mode := int(state & 255)
	switch {
	case mode >= typstCommentBase:
		s.comment = mode - typstCommentBase + 1
	case mode == typstStringState:
		s.str = true
	default:
		s.raw = mode
	}
	return s
}

func (s typstState) pack() uint64 {
	mode := s.raw
	if s.comment > 0 {
		mode = typstCommentBase + s.comment - 1
	} else if s.str {
		mode = typstStringState
	}
	return uint64(mode) | uint64(s.depth)<<8 | s.stack<<typstStackShift
}

type typstLine struct {
	typstState
	line   string
	tokens []editor.Token
	base   int
	embed  int

	markerAt  int // 标题或列表标记可以开始的位置
	headings  uint16
	spanEnd   int
	spanKind  editor.TokenKind
	lookahead bool
}

func tokenizeTypst(line string, state uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	l := typstLine{typstState: unpackTypst(state), line: line, tokens: tokens, base: len(tokens), markerAt: -1, spanEnd: -1}
	if l.raw == 0 && l.comment == 0 && !l.str && l.context() == typstContent {
		l.markerAt = len(line) - len(strings.TrimLeft(line, " \t"))
	}
	for i := 0; i < len(line); {
		i = l.next(i)
	}
	l.add(len(line), editor.TokenText)
	return l.tokens, l.pack()
}

func (l *typstLine) add(end int, kind editor.TokenKind) {
	if end <= 0 || l.lookahead {
		return
	}
	if len(l.tokens) > l.base {
		last := &l.tokens[len(l.tokens)-1]
		if end <= last.End {
			return
		}
		if last.Kind == kind {
			last.End = end
			return
		}
	}
	l.tokens = append(l.tokens, editor.Token{End: end, Kind: kind})
}

func (l *typstLine) next(i int) int {
	context := l.context()
	switch {
	case l.raw != 0:
		return l.rawBody(i, l.raw)
	case l.comment > 0:
		return l.inComment(i)
	case l.str:
		return l.stringBody(i)
	case l.embed != typstNone || context == typstBlock || context == typstParen:
		return l.code(i)
	case context == typstMath:
		return l.math(i)
	default:
		return l.markup(i)
	}
}

func (l *typstLine) context() int {
	if l.depth == 0 {
		return typstContent
	}
	return int(l.stack>>(4*(l.depth-1))) & 3
}

func (l *typstLine) push(kind int) {
	if l.depth == typstMaxDepth {
		if l.embed == typstPrimary || l.embed == typstPostfix {
			l.embed = typstNone
		}
		return
	}
	resume := l.embed
	if resume == typstPrimary {
		resume = typstPostfix
	}
	l.stack |= uint64(kind|resume<<2) << (4 * l.depth)
	l.depth++
	l.embed = typstNone
}

func (l *typstLine) pop(kind int) bool {
	if l.depth == 0 || l.context() != kind {
		return false
	}
	shift := 4 * (l.depth - 1)
	entry := int(l.stack>>shift) & 15
	l.stack &^= 15 << shift
	l.headings &^= 1 << l.depth
	l.depth--
	l.embed = entry >> 2
	return true
}

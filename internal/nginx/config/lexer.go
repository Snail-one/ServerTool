package config

import (
	"fmt"
	"strings"
)

// TokenKind identifies the lexical category of a token.
type TokenKind int

const (
	TokenWord TokenKind = iota
	TokenString
	TokenLBrace
	TokenRBrace
	TokenSemicolon
)

// TokenEOF is returned by Lexer.Next at the end of input.
const TokenEOF TokenKind = -1

// Short aliases for callers that prefer the concise names.
const (
	Word      = TokenWord
	String    = TokenString
	LBrace    = TokenLBrace
	RBrace    = TokenRBrace
	Semicolon = TokenSemicolon
)

func (k TokenKind) String() string {
	switch k {
	case TokenWord:
		return "word"
	case TokenString:
		return "string"
	case TokenLBrace:
		return "{"
	case TokenRBrace:
		return "}"
	case TokenSemicolon:
		return ";"
	default:
		return "unknown"
	}
}

// Token is a single lexical element in an nginx configuration file.
// Start and End are byte offsets into the original source; End is exclusive.
// Value is the logical value (quotes removed and escapes decoded for strings).
// The exact source text is always available as source[Start:End].
type Token struct {
	Kind  TokenKind
	Value string
	Start int
	End   int
	Line  int
}

// Lexer tokenizes nginx configuration text.
type Lexer struct {
	Source string
	pos    int
	line   int
}

func NewLexer(source string) *Lexer {
	return &Lexer{Source: source, line: 1}
}

// Lex tokenizes the entire source and returns all tokens. Comments and
// whitespace are skipped, but every token keeps its byte range and line.
func Lex(source string) ([]Token, error) {
	l := NewLexer(source)
	var tokens []Token
	for {
		tok, err := l.Next()
		if err != nil {
			return nil, err
		}
		if tok.Kind == TokenEOF {
			return tokens, nil
		}
		tokens = append(tokens, tok)
	}
}

func isSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n'
}

func (l *Lexer) advance(n int) {
	for i := 0; i < n && l.pos < len(l.Source); i++ {
		if l.Source[l.pos] == '\n' {
			l.line++
		}
		l.pos++
	}
}

// Next returns the next token. A token with Kind == -1 signals EOF.
func (l *Lexer) Next() (Token, error) {
	src := l.Source
	for l.pos < len(src) {
		ch := src[l.pos]
		if isSpace(ch) {
			l.advance(1)
			continue
		}
		if ch == '#' {
			for l.pos < len(src) && src[l.pos] != '\n' {
				l.advance(1)
			}
			continue
		}
		break
	}
	if l.pos >= len(src) {
		return Token{Kind: TokenEOF}, nil
	}
	start, line := l.pos, l.line
	ch := src[l.pos]
	switch ch {
	case '{':
		l.advance(1)
		return Token{Kind: TokenLBrace, Value: "{", Start: start, End: l.pos, Line: line}, nil
	case '}':
		l.advance(1)
		return Token{Kind: TokenRBrace, Value: "}", Start: start, End: l.pos, Line: line}, nil
	case ';':
		l.advance(1)
		return Token{Kind: TokenSemicolon, Value: ";", Start: start, End: l.pos, Line: line}, nil
	case '"', '\'':
		quote := ch
		l.advance(1)
		var b strings.Builder
		for l.pos < len(src) {
			c := src[l.pos]
			if c == '\\' {
				if l.pos+1 >= len(src) {
					return Token{}, fmt.Errorf("第 %d 行：转义字符不完整", l.line)
				}
				next := src[l.pos+1]
				// Nginx accepts escaping any character. Decode the common
				// whitespace escapes, otherwise keep the escaped character.
				switch next {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				default:
					b.WriteByte(next)
				}
				l.advance(2)
				continue
			}
			if c == quote {
				l.advance(1)
				end := l.pos
				// A quoted token must end at a delimiter. Reject concatenated
				// garbage early so malformed files are not edited blindly.
				if l.pos < len(src) && !isSpace(src[l.pos]) && src[l.pos] != ';' && src[l.pos] != '{' && src[l.pos] != '}' && src[l.pos] != '#' {
					return Token{}, fmt.Errorf("第 %d 行：引号后存在无法识别的内容", l.line)
				}
				return Token{Kind: TokenString, Value: b.String(), Start: start, End: end, Line: line}, nil
			}
			b.WriteByte(c)
			l.advance(1)
		}
		return Token{}, fmt.Errorf("第 %d 行：引号未闭合", line)
	}

	// Unquoted word. Delimiters are whitespace, ';', '{' and '}'. A '#' only
	// starts a comment at token boundary (handled above), so '#' inside a word
	// is kept as part of the word. ${var} is kept intact, and regex quantifiers
	// like {1,3} are treated as part of the word.
	for l.pos < len(src) {
		c := src[l.pos]
		if isSpace(c) || c == ';' || c == '}' {
			break
		}
		if c == '{' {
			if end, ok := regexQuantifierEnd(src, l.pos); ok {
				l.advance(end - l.pos)
				continue
			}
			break
		}
		if c == '\\' {
			if l.pos+1 >= len(src) {
				return Token{}, fmt.Errorf("第 %d 行：转义字符不完整", l.line)
			}
			l.advance(2)
			continue
		}
		if c == '$' && l.pos+1 < len(src) && src[l.pos+1] == '{' {
			// Consume ${variable} without interpreting the braces as blocks.
			l.advance(2)
			for l.pos < len(src) && src[l.pos] != '}' {
				if src[l.pos] == '\\' && l.pos+1 < len(src) {
					l.advance(2)
					continue
				}
				l.advance(1)
			}
			if l.pos < len(src) {
				l.advance(1)
			}
			continue
		}
		l.advance(1)
	}
	end := l.pos
	raw := src[start:end]
	value := unescapeWord(raw)
	return Token{Kind: TokenWord, Value: value, Start: start, End: end, Line: line}, nil
}

// regexQuantifierEnd recognizes {n}, {n,} and {n,m} so regexes can be written
// without quotes in common nginx location expressions.
func regexQuantifierEnd(src string, pos int) (int, bool) {
	if pos >= len(src) || src[pos] != '{' {
		return 0, false
	}
	i := pos + 1
	if i >= len(src) || src[i] < '0' || src[i] > '9' {
		return 0, false
	}
	for i < len(src) && src[i] >= '0' && src[i] <= '9' {
		i++
	}
	if i < len(src) && src[i] == ',' {
		i++
		for i < len(src) && src[i] >= '0' && src[i] <= '9' {
			i++
		}
	}
	if i < len(src) && src[i] == '}' {
		return i + 1, true
	}
	return 0, false
}

func unescapeWord(raw string) string {
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			b.WriteByte(raw[i])
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

package config

import (
	"fmt"
	"os"
)

// Directive is a single nginx directive or block in the syntax tree.
// Start and End delimit the complete directive in the original source,
// including its terminating ';' or closing '}'.
type Directive struct {
	Name     string
	Args     []Token
	Children []*Directive

	Start int
	End   int
	Line  int

	NameToken Token
	Block     bool
	Open      int // byte offset of '{' for blocks, otherwise -1
	Close     int // byte offset of '}' for blocks, otherwise -1
	Semicolon int // byte offset of ';' for simple directives, otherwise -1
	Parent    *Directive
}

// Config is a parsed nginx configuration file.
type Config struct {
	Source     string
	Directives []*Directive
	Tokens     []Token
}

// Parse parses nginx configuration source into a syntax tree.
func Parse(source string) (*Config, error) {
	tokens, err := Lex(source)
	if err != nil {
		return nil, err
	}
	p := &parser{source: source, tokens: tokens}
	dirs, err := p.parseBlock(nil, false)
	if err != nil {
		return nil, err
	}
	return &Config{Source: source, Directives: dirs, Tokens: tokens}, nil
}

// ParseFile reads and parses a configuration file.
func ParseFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s：%w", path, err)
	}
	return cfg, nil
}

type parser struct {
	source string
	tokens []Token
	index  int
}

func (p *parser) parseBlock(parent *Directive, expectClose bool) ([]*Directive, error) {
	var dirs []*Directive
	for {
		if p.index >= len(p.tokens) {
			if expectClose {
				return nil, fmt.Errorf("配置块缺少右花括号")
			}
			return dirs, nil
		}
		tok := p.tokens[p.index]
		if tok.Kind == TokenRBrace {
			if !expectClose {
				return nil, fmt.Errorf("第 %d 行：多余的右花括号", tok.Line)
			}
			return dirs, nil
		}
		if tok.Kind == TokenSemicolon {
			return nil, fmt.Errorf("第 %d 行：多余的分号", tok.Line)
		}
		if tok.Kind == TokenLBrace {
			return nil, fmt.Errorf("第 %d 行：缺少指令名称", tok.Line)
		}
		dir, err := p.parseDirective(parent)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, dir)
	}
}

func (p *parser) parseDirective(parent *Directive) (*Directive, error) {
	nameTok := p.tokens[p.index]
	p.index++
	dir := &Directive{
		Name:      nameTok.Value,
		NameToken: nameTok,
		Start:     nameTok.Start,
		Line:      nameTok.Line,
		Parent:    parent,
		Open:      -1,
		Close:     -1,
		Semicolon: -1,
	}
	for p.index < len(p.tokens) {
		tok := p.tokens[p.index]
		switch tok.Kind {
		case TokenSemicolon:
			p.index++
			dir.Semicolon = tok.Start
			dir.End = tok.End
			return dir, nil
		case TokenLBrace:
			p.index++
			dir.Block = true
			dir.Open = tok.Start
			children, err := p.parseBlock(dir, true)
			if err != nil {
				return nil, err
			}
			dir.Children = children
			if p.index >= len(p.tokens) || p.tokens[p.index].Kind != TokenRBrace {
				return nil, fmt.Errorf("第 %d 行：%s 配置块未闭合", dir.Line, dir.Name)
			}
			closeTok := p.tokens[p.index]
			p.index++
			dir.Close = closeTok.Start
			dir.End = closeTok.End
			return dir, nil
		case TokenRBrace:
			return nil, fmt.Errorf("第 %d 行：%s 指令缺少分号", dir.Line, dir.Name)
		default:
			dir.Args = append(dir.Args, tok)
			p.index++
		}
	}
	return nil, fmt.Errorf("第 %d 行：%s 指令缺少结束符", dir.Line, dir.Name)
}

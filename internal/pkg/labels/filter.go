package labels

import (
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	// ErrInvalidFilter is what every [SyntaxError] is.
	ErrInvalidFilter = errors.New("invalid label filter")
	// ErrFilterTooLong is a filter longer than [MaxFilterLength]
	// characters.
	ErrFilterTooLong = errors.New("label filter too long")
	// ErrFilterTooComplex is a filter with more than [MaxFilterTerms]
	// terms, each listed value counting as one.
	ErrFilterTooComplex = errors.New("label filter too complex")
	// ErrFilterTooDeep is a filter nesting parentheses more than
	// [MaxFilterDepth] levels deep.
	ErrFilterTooDeep = errors.New("label filter nested too deep")
	// ErrFilterList is an empty list, or one of more than
	// [MaxFilterValues] values.
	ErrFilterList = errors.New("invalid label filter list")
	// ErrFilterName is a name breaking the name rules.
	ErrFilterName = errors.New("invalid name in label filter")
	// ErrFilterUnexpected is a character or word where it cannot be.
	ErrFilterUnexpected = errors.New("unexpected text in label filter")
	// ErrFilterEnd is a filter ending too early.
	ErrFilterEnd = errors.New("unexpected end of label filter")
)

const (
	// MaxFilterLength is the maximum number of characters of a filter.
	MaxFilterLength = 1000
	// MaxFilterTerms is the maximum number of terms of a filter, each
	// listed value counting as one.
	MaxFilterTerms = 50
	// MaxFilterDepth is the maximum nesting of parentheses.
	MaxFilterDepth = 10
	// MaxFilterValues is the maximum number of values of a list.
	MaxFilterValues = 50
)

// Op is what a node of a filter does.
type Op uint8

const (
	// OpTerm is a term: a category and what its values must be.
	OpTerm Op = iota
	// OpAnd matches when all its arguments do.
	OpAnd
	// OpOr matches when one of its arguments does.
	OpOr
	// OpNot matches when its argument does not.
	OpNot
)

// Kind is what a term asks of its category.
type Kind uint8

const (
	// KindAny is `category::value` and `category::[v1, v2]`: one of the
	// values is set.
	KindAny Kind = iota
	// KindNone is `category::![v1, v2]`: the category is set, with none of
	// the values.
	KindNone
	// KindSet is `category::*`: the category has a value.
	KindSet
	// KindUnset is `category::!*`: the category has no value.
	KindUnset
)

// SyntaxError is a filter that cannot be parsed. Offset is where, in
// characters (runes) of the normalized filter. It is an
// [ErrInvalidFilter], and one of the ErrFilter... errors telling why.
type SyntaxError struct {
	Offset int
	Err    error
}

// Error describes the error.
func (e *SyntaxError) Error() string {
	return e.Err.Error()
}

// Unwrap is the reason, and [ErrInvalidFilter].
func (e *SyntaxError) Unwrap() []error {
	return []error{e.Err, ErrInvalidFilter}
}

// Expr is a parsed filter, with names. And and Or have two or more Args,
// Not one; a term has Category, Kind and (for [KindAny] and [KindNone])
// Values.
type Expr struct {
	Op       Op
	Args     []*Expr
	Category string
	Kind     Kind
	Values   []string
}

// Parse parses a filter (see README.md). Keywords are case-insensitive;
// names are normalized as [NormalizeName] does. Errors are
// [*SyntaxError].
func Parse(filter string) (*Expr, error) {
	filter = norm.NFC.String(filter)
	if utf8.RuneCountInString(filter) > MaxFilterLength {
		return nil, &SyntaxError{Offset: MaxFilterLength, Err: ErrFilterTooLong}
	}
	tokens, err := lex([]rune(filter))
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	expr, err := p.or(0)
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEnd {
		return nil, p.unexpected(t)
	}
	return expr, nil
}

// String writes the filter back, with the parentheses it needs and
// lowercase keywords.
func (e *Expr) String() string {
	var b strings.Builder
	e.write(&b)
	return b.String()
}

// write writes the expression.
func (e *Expr) write(b *strings.Builder) {
	switch e.Op {
	case OpTerm:
		b.WriteString(e.Category)
		b.WriteString("::")
		switch e.Kind {
		case KindSet:
			b.WriteString("*")
		case KindUnset:
			b.WriteString("!*")
		case KindAny, KindNone:
			if e.Kind == KindNone {
				b.WriteString("!")
			}
			if e.Kind == KindAny && len(e.Values) == 1 {
				b.WriteString(e.Values[0])
				return
			}
			b.WriteString("[")
			b.WriteString(strings.Join(e.Values, ", "))
			b.WriteString("]")
		}
	case OpNot:
		b.WriteString("not ")
		e.Args[0].writeIn(b, OpNot)
	case OpAnd, OpOr:
		sep := " and "
		if e.Op == OpOr {
			sep = " or "
		}
		for i, arg := range e.Args {
			if i > 0 {
				b.WriteString(sep)
			}
			arg.writeIn(b, e.Op)
		}
	}
}

// writeIn writes the expression as an argument of parent, in parentheses
// when it binds looser.
func (e *Expr) writeIn(b *strings.Builder, parent Op) {
	if e.Op == OpTerm || e.Op == OpNot || (parent == OpOr && e.Op == OpAnd) {
		e.write(b)
		return
	}
	b.WriteString("(")
	e.write(b)
	b.WriteString(")")
}

// tokKind is the kind of a token.
type tokKind uint8

const (
	tokEnd tokKind = iota
	tokName
	tokSep
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
	tokStar
	tokBang
)

// token is a token of a filter, at a rune offset.
type token struct {
	kind   tokKind
	text   string
	offset int
}

// symbols are the one-character tokens.
var symbols = map[rune]tokKind{
	'(': tokLParen, ')': tokRParen, '[': tokLBracket, ']': tokRBracket, ',': tokComma, '*': tokStar, '!': tokBang,
}

// lex splits a filter into tokens, ending with a tokEnd.
func lex(in []rune) ([]token, error) {
	var tokens []token
	for i := 0; i < len(in); {
		r := in[i]
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			i++
		case r == ':':
			if i+1 >= len(in) || in[i+1] != ':' {
				return nil, &SyntaxError{Offset: i, Err: ErrFilterUnexpected}
			}
			tokens = append(tokens, token{kind: tokSep, offset: i})
			i += 2
		case symbols[r] != tokEnd:
			tokens = append(tokens, token{kind: symbols[r], offset: i})
			i++
		case isNameRune(r):
			start := i
			for i < len(in) && isNameRune(in[i]) {
				i++
			}
			tokens = append(tokens, token{kind: tokName, text: string(in[start:i]), offset: start})
		default:
			return nil, &SyntaxError{Offset: i, Err: ErrFilterUnexpected}
		}
	}
	return append(tokens, token{kind: tokEnd, offset: len(in)}), nil
}

// parser parses tokens, counting terms.
type parser struct {
	tokens []token
	pos    int
	terms  int
}

// peek is the next token.
func (p *parser) peek() token {
	return p.tokens[p.pos]
}

// next consumes the next token.
func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEnd {
		p.pos++
	}
	return t
}

// keyword tells whether the next token is the operator word: the word,
// not followed by `::` (then it is a category).
func (p *parser) keyword(word string) bool {
	t := p.peek()
	return t.kind == tokName && strings.EqualFold(t.text, word) && p.tokens[p.pos+1].kind != tokSep
}

// unexpected is the error for an unexpected token.
func (p *parser) unexpected(t token) error {
	if t.kind == tokEnd {
		return &SyntaxError{Offset: t.offset, Err: ErrFilterEnd}
	}
	return &SyntaxError{Offset: t.offset, Err: ErrFilterUnexpected}
}

// or parses `and ("or" and)*`.
func (p *parser) or(depth int) (*Expr, error) {
	return p.chain(depth, "or", OpOr, p.and)
}

// and parses `not ("and" not)*`.
func (p *parser) and(depth int) (*Expr, error) {
	return p.chain(depth, "and", OpAnd, p.not)
}

// chain parses operands joined by an operator word.
func (p *parser) chain(depth int, word string, op Op, operand func(int) (*Expr, error)) (*Expr, error) {
	first, err := operand(depth)
	if err != nil {
		return nil, err
	}
	args := []*Expr{first}
	for p.keyword(word) {
		p.next()
		arg, errArg := operand(depth)
		if errArg != nil {
			return nil, errArg
		}
		args = append(args, arg)
	}
	if len(args) == 1 {
		return first, nil
	}
	return &Expr{Op: op, Args: args}, nil
}

// not parses `"not" not | atom`.
func (p *parser) not(depth int) (*Expr, error) {
	if !p.keyword("not") {
		return p.atom(depth)
	}
	p.next()
	arg, err := p.not(depth)
	if err != nil {
		return nil, err
	}
	return &Expr{Op: OpNot, Args: []*Expr{arg}}, nil
}

// atom parses `"(" expr ")" | term`.
func (p *parser) atom(depth int) (*Expr, error) {
	t := p.peek()
	if t.kind != tokLParen {
		return p.term()
	}
	if depth >= MaxFilterDepth {
		return nil, &SyntaxError{Offset: t.offset, Err: ErrFilterTooDeep}
	}
	p.next()
	expr, err := p.or(depth + 1)
	if err != nil {
		return nil, err
	}
	if c := p.next(); c.kind != tokRParen {
		return nil, p.unexpected(c)
	}
	return expr, nil
}

// term parses `category "::" (value | "*" | "!*" | "[" values "]" |
// "![" values "]")`.
func (p *parser) term() (*Expr, error) {
	category, err := p.name()
	if err != nil {
		return nil, err
	}
	if t := p.next(); t.kind != tokSep {
		return nil, p.unexpected(t)
	}
	expr := &Expr{Op: OpTerm, Category: category, Kind: KindAny}
	t := p.peek()
	if t.kind == tokName {
		value, errValue := p.name()
		if errValue != nil {
			return nil, errValue
		}
		expr.Values = []string{value}
		return expr, p.count(t, 1)
	}
	p.next()
	negated := t.kind == tokBang
	open := t
	if negated {
		open = p.next()
	}
	if open.kind == tokStar {
		expr.Kind = KindSet
		if negated {
			expr.Kind = KindUnset
		}
		return expr, p.count(t, 1)
	}
	if open.kind != tokLBracket {
		return nil, p.unexpected(open)
	}
	if negated {
		expr.Kind = KindNone
	}
	expr.Values, err = p.list(open)
	return expr, err
}

// list parses `values "]"`, after the opening bracket.
func (p *parser) list(open token) ([]string, error) {
	var values []string
	for {
		value, err := p.name()
		if err != nil {
			return nil, err
		}
		values = append(values, value)
		if len(values) > MaxFilterValues {
			return nil, &SyntaxError{Offset: open.offset, Err: ErrFilterList}
		}
		t := p.next()
		if t.kind == tokRBracket {
			return values, p.count(open, len(values))
		}
		if t.kind != tokComma {
			return nil, p.unexpected(t)
		}
	}
}

// name parses a name, checking the name rules.
func (p *parser) name() (string, error) {
	t := p.next()
	if t.kind != tokName {
		if t.kind == tokRBracket {
			return "", &SyntaxError{Offset: t.offset, Err: ErrFilterList}
		}
		return "", p.unexpected(t)
	}
	if !validName(t.text, MaxNameLength) {
		return "", &SyntaxError{Offset: t.offset, Err: ErrFilterName}
	}
	return t.text, nil
}

// count adds n terms, at most [MaxFilterTerms] in all.
func (p *parser) count(at token, n int) error {
	p.terms += n
	if p.terms > MaxFilterTerms {
		return &SyntaxError{Offset: at.offset, Err: ErrFilterTooComplex}
	}
	return nil
}

// Package main provides a style linter for SQL migration files.
//
// Usage:
//
//	go run ./cmd/sqlcheck db/migrations
//
// Checks enforced:
//   - No tab characters in indentation (use 4 spaces).
//   - Reserved SQL keywords, types and built-in functions are uppercase.
//   - Within a CREATE TABLE block, column type, DEFAULT clause and
//     NOT NULL/NULL clause start at the same column across all column
//     definition lines.
//   - Column-definition clauses appear in the order:
//     name, type, NULL/NOT NULL, DEFAULT, CHECK.
//   - No top-level constraints inside CREATE TABLE: CONSTRAINT,
//     PRIMARY KEY, FOREIGN KEY, UNIQUE and standalone CHECK lines must
//     be expressed as ALTER TABLE / CREATE INDEX statements after the
//     CREATE TABLE block.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type issue struct {
	file string
	line int
	msg  string
}

var keywords = func() map[string]struct{} {
	kws := []string{
		"CREATE", "ALTER", "DROP", "TABLE", "INDEX", "TYPE", "EXTENSION",
		"VIEW", "FUNCTION", "TRIGGER", "SEQUENCE", "DATABASE", "SCHEMA",
		"INSERT", "SELECT", "UPDATE", "DELETE", "FROM", "WHERE", "INTO",
		"VALUES", "RETURNING", "WITH", "AS",
		"IF", "EXISTS", "NOT", "NULL", "NULLS", "DISTINCT", "DEFAULT",
		"PRIMARY", "KEY", "FOREIGN", "REFERENCES", "UNIQUE", "CHECK",
		"CONSTRAINT", "ON", "ADD", "SET", "USING",
		"CASCADE", "RESTRICT", "ENUM",
		"JOIN", "LEFT", "RIGHT", "INNER", "OUTER", "FULL", "CROSS",
		"GROUP", "BY", "ORDER", "HAVING", "LIMIT", "OFFSET", "UNION",
		"INTERSECT", "EXCEPT",
		"AND", "OR", "IN", "IS", "LIKE", "ILIKE", "BETWEEN",
		"BTREE", "HASH", "GIN", "GIST", "BRIN", "SPGIST",
		"UUID", "BOOLEAN", "BOOL", "INT", "INTEGER", "BIGINT",
		"SMALLINT", "VARCHAR", "TEXT", "BYTEA",
		"TIMESTAMPTZ", "TIMESTAMP", "DATE", "TIME", "INTERVAL",
		"REAL", "FLOAT", "DOUBLE", "PRECISION", "NUMERIC", "DECIMAL",
		"CHAR", "CHARACTER", "VARYING", "JSON", "JSONB",
		"SERIAL", "BIGSERIAL", "SMALLSERIAL",
		// HSTORE intentionally omitted: it doubles as the PG extension
		// name (lowercase by convention) and isn't used as a column type.
		"NOW", "TRUE", "FALSE",
	}
	m := make(map[string]struct{}, len(kws))
	for _, k := range kws {
		m[k] = struct{}{}
	}
	return m
}()

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: sqlcheck <dir>...")
		os.Exit(2)
	}
	var issues []issue
	for _, root := range os.Args[1:] {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".sql") {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				issues = append(issues, issue{file: path, msg: rerr.Error()})
				return nil //nolint:nilerr // record the error and keep walking
			}
			issues = append(issues, lint(path, string(data))...)
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].file != issues[j].file {
			return issues[i].file < issues[j].file
		}
		return issues[i].line < issues[j].line
	})
	for _, iss := range issues {
		fmt.Fprintf(os.Stderr, "%s:%d: %s\n", iss.file, iss.line, iss.msg)
	}
	if len(issues) > 0 {
		os.Exit(1)
	}
}

func lint(path, src string) []issue {
	var out []issue
	out = append(out, checkTabs(path, src)...)
	out = append(out, checkKeywords(path, src)...)
	out = append(out, checkAlignment(path, src)...)
	return out
}

func checkTabs(path, src string) []issue {
	var out []issue
	for i, line := range strings.Split(src, "\n") {
		body := strings.TrimLeft(line, " \t")
		prefix := line[:len(line)-len(body)]
		if strings.Contains(prefix, "\t") {
			out = append(out, issue{path, i + 1, "indent uses tab; use 4 spaces"})
		}
	}
	return out
}

func checkKeywords(path, src string) []issue {
	var out []issue
	for i, line := range strings.Split(src, "\n") {
		cleaned := stripStringsAndComments(line)
		seen := map[string]bool{}
		for _, m := range matchWords(cleaned) {
			word := cleaned[m[0]:m[1]]
			up := strings.ToUpper(word)
			if _, ok := keywords[up]; !ok {
				continue
			}
			if word == up || seen[word] {
				continue
			}
			seen[word] = true
			out = append(out, issue{path, i + 1, fmt.Sprintf("keyword %q must be uppercase %q", word, up)})
		}
	}
	return out
}

func stripStringsAndComments(line string) string {
	if idx := strings.Index(line, "--"); idx >= 0 {
		line = line[:idx] + strings.Repeat(" ", len(line)-idx)
	}
	out := []byte(line)
	inSingle, inDouble := false, false
	for i, ch := range out {
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
			out[i] = ' '
		case ch == '"' && !inSingle:
			inDouble = !inDouble
			out[i] = ' '
		case inSingle || inDouble:
			out[i] = ' '
		}
	}
	return string(out)
}

func matchWords(s string) [][2]int {
	var out [][2]int
	i := 0
	for i < len(s) {
		if isIdentStart(s[i]) {
			start := i
			for i < len(s) && isIdentPart(s[i]) {
				i++
			}
			out = append(out, [2]int{start, i})
		} else {
			i++
		}
	}
	return out
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

type colDef struct {
	line       int
	typePos    int
	defaultPos int
	nullPos    int
	checkPos   int
}

func checkAlignment(path, src string) []issue {
	var out []issue
	var defs []colDef
	inTable := false
	depth := 0

	flush := func() {
		out = append(out, alignmentIssues(path, defs)...)
		out = append(out, clauseOrderIssues(path, defs)...)
		inTable = false
		defs = nil
	}

	for i, line := range strings.Split(src, "\n") {
		cleaned := stripStringsAndComments(line)

		if !inTable {
			if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(cleaned)), "CREATE TABLE") {
				continue
			}
			inTable = true
			depth = parenDelta(cleaned)
			defs = nil
			continue
		}

		prev := depth
		depth += parenDelta(cleaned)
		if depth <= 0 && prev > 0 {
			flush()
			continue
		}
		if prev == 0 {
			continue
		}

		out = append(out, processTableBodyLine(path, line, cleaned, i+1, &defs)...)
	}
	if inTable {
		flush()
	}
	return out
}

func parenDelta(s string) int {
	return strings.Count(s, "(") - strings.Count(s, ")")
}

func processTableBodyLine(path, raw, cleaned string, lineNo int, defs *[]colDef) []issue {
	t := strings.TrimSpace(cleaned)
	if t == "" {
		return nil
	}
	if isTopLevelConstraint(t) {
		return []issue{{
			path, lineNo,
			"top-level constraint inside CREATE TABLE; move it out to an ALTER TABLE or CREATE INDEX statement",
		}}
	}
	d, ok := parseColDef(raw)
	if !ok {
		return nil
	}
	d.line = lineNo
	*defs = append(*defs, d)
	return nil
}

func isTopLevelConstraint(t string) bool {
	tu := strings.ToUpper(t)
	return strings.HasPrefix(tu, "CONSTRAINT") ||
		strings.HasPrefix(tu, "PRIMARY KEY") ||
		strings.HasPrefix(tu, "FOREIGN KEY") ||
		strings.HasPrefix(tu, "UNIQUE") ||
		strings.HasPrefix(tu, "CHECK")
}

func alignmentIssues(path string, defs []colDef) []issue {
	if len(defs) < 2 {
		return nil
	}
	var out []issue
	out = append(out, alignmentCheckOne(path, defs, "type", func(d colDef) int { return d.typePos })...)
	out = append(out, alignmentCheckOne(path, defs, "DEFAULT", func(d colDef) int { return d.defaultPos })...)
	out = append(out, alignmentCheckOne(path, defs, "nullability", func(d colDef) int { return d.nullPos })...)
	return out
}

func alignmentCheckOne(path string, defs []colDef, label string, get func(colDef) int) []issue {
	var withPos []colDef
	for _, d := range defs {
		if get(d) >= 0 {
			withPos = append(withPos, d)
		}
	}
	if len(withPos) < 2 {
		return nil
	}
	best := majorityPos(withPos, get)
	var out []issue
	for _, d := range withPos {
		if get(d) == best {
			continue
		}
		out = append(out, issue{
			path, d.line,
			fmt.Sprintf("%s misaligned: starts at column %d, expected %d", label, get(d)+1, best+1),
		})
	}
	return out
}

func majorityPos(defs []colDef, get func(colDef) int) int {
	counts := map[int]int{}
	for _, d := range defs {
		counts[get(d)]++
	}
	best, bestN := -1, 0
	for pos, n := range counts {
		if n > bestN || (n == bestN && pos < best) {
			best = pos
			bestN = n
		}
	}
	return best
}

func parseColDef(line string) (colDef, bool) {
	d := colDef{typePos: -1, defaultPos: -1, nullPos: -1, checkPos: -1}

	i := skipSpaces(line, 0)
	if i >= len(line) {
		return d, false
	}
	i, ok := skipName(line, i)
	if !ok {
		return d, false
	}
	i = skipSpaces(line, i)
	if i >= len(line) || !isIdentStart(line[i]) {
		return d, false
	}
	d.typePos = i
	i = skipType(line, i)

	d.defaultPos = findKeywordAt(line, i, "DEFAULT")
	d.nullPos = findKeywordAt(line, i, "NOT NULL")
	if d.nullPos < 0 {
		d.nullPos = findStandaloneNullAt(line, i)
	}
	d.checkPos = findKeywordAt(line, i, "CHECK")
	return d, true
}

func skipSpaces(line string, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

func skipName(line string, i int) (int, bool) {
	if line[i] == '"' {
		i++
		for i < len(line) && line[i] != '"' {
			i++
		}
		if i < len(line) {
			i++
		}
		return i, true
	}
	if isIdentStart(line[i]) {
		for i < len(line) && isIdentPart(line[i]) {
			i++
		}
		return i, true
	}
	return i, false
}

func skipType(line string, i int) int {
	for i < len(line) && isIdentPart(line[i]) {
		i++
	}
	i = skipParenGroup(line, i)
	for i < len(line) && line[i] == '[' {
		for i < len(line) && line[i] != ']' {
			i++
		}
		if i < len(line) {
			i++
		}
	}
	return i
}

func skipParenGroup(line string, i int) int {
	if i >= len(line) || line[i] != '(' {
		return i
	}
	depth := 1
	i++
	for i < len(line) && depth > 0 {
		if line[i] == '(' {
			depth++
		}
		if line[i] == ')' {
			depth--
		}
		i++
	}
	return i
}

func clauseOrderIssues(path string, defs []colDef) []issue {
	var out []issue
	for _, d := range defs {
		type clause struct {
			name string
			pos  int
		}
		expected := []clause{
			{"NULL/NOT NULL", d.nullPos},
			{"DEFAULT", d.defaultPos},
			{"CHECK", d.checkPos},
		}
		var present []clause
		for _, c := range expected {
			if c.pos >= 0 {
				present = append(present, c)
			}
		}
		for k := 1; k < len(present); k++ {
			if present[k].pos < present[k-1].pos {
				out = append(
					out,
					issue{
						path,
						d.line,
						fmt.Sprintf("clause order: expected %s before %s", present[k-1].name, present[k].name),
					},
				)
				break
			}
		}
	}
	return out
}

func findKeywordAt(line string, from int, kw string) int {
	upper := strings.ToUpper(line)
	target := strings.ToUpper(kw)
	idx := from
	for idx < len(upper) {
		rel := strings.Index(upper[idx:], target)
		if rel < 0 {
			return -1
		}
		pos := idx + rel
		end := pos + len(target)
		beforeOK := pos == 0 || !isIdentPart(line[pos-1])
		afterOK := end >= len(line) || !isIdentPart(line[end])
		if beforeOK && afterOK {
			return pos
		}
		idx = pos + 1
	}
	return -1
}

func findStandaloneNullAt(line string, from int) int {
	upper := strings.ToUpper(line)
	idx := from
	for idx < len(upper) {
		rel := strings.Index(upper[idx:], "NULL")
		if rel < 0 {
			return -1
		}
		pos := idx + rel
		end := pos + 4
		beforeOK := pos == 0 || !isIdentPart(line[pos-1])
		afterOK := end >= len(line) || !isIdentPart(line[end])
		if beforeOK && afterOK {
			if pos >= 4 && strings.ToUpper(line[pos-4:pos]) == "NOT " {
				idx = end
				continue
			}
			return pos
		}
		idx = pos + 1
	}
	return -1
}

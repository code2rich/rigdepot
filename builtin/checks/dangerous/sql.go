// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package dangerous

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// destructiveSQLProblem is the problem key of a destructive SQL statement. Unlike the other
// problems of this rule it is advisory: migrations drop temporary tables all the time, and
// whether such a statement is a mistake depends on the database it reaches.
const destructiveSQLProblem = "destructive_sql"

// A statement starts at one of these. The keywords are matched in any case; comments have been
// blanked out before, so they may sit between the keywords, and \s spans lines.
var (
	sqlDrop     = regexp.MustCompile("(?i)\\bdrop\\s+(?:temporary\\s+)?(?:table|database|schema|view|materialized\\s+view|index|column|partition|sequence|tablespace|user|role|owned|type|function|procedure|trigger|extension)\\s+(?:if\\s+exists\\s+)?[A-Za-z_\"`\\[]")
	sqlTruncate = regexp.MustCompile("(?i)\\btruncate\\s+(?:table\\s+)?(?:only\\s+)?[A-Za-z_\"`\\[]") // not the truncate command: it takes options
	sqlDelete   = regexp.MustCompile("(?i)\\bdelete\\s+(?:(?:low_priority|quick|ignore)\\s+)*(?:[\\w.]+(?:\\s*,\\s*[\\w.]+)*\\s+)?from\\s+[A-Za-z_\"`\\[]")
	sqlUpdate   = regexp.MustCompile("(?i)\\bupdate\\s+(?:(?:low_priority|ignore|only)\\s+)*([\\w.\"`\\[\\]]+)(?:\\s+(?:as\\s+)?\\w+)?\\s+set\\b")

	// sqlWhere is a WHERE clause; sqlWhereAlways one that keeps every row.
	sqlWhere       = regexp.MustCompile(`(?i)\bwhere\b`)
	sqlWhereAlways = regexp.MustCompile(`(?i)\bwhere\s+(?:1\s*=\s*1|true)\s*$`)

	// sqlFence opens or closes a fenced code block in Markdown; group 1 is its language.
	sqlFence = regexp.MustCompile("^\\s*(?:```|~~~)\\s*([A-Za-z]*)")
)

// sqlLanguages are the languages of a fenced code block whose content is SQL.
var sqlLanguages = map[string]bool{"sql": true, "mysql": true, "psql": true, "pgsql": true, "postgres": true, "postgresql": true, "plsql": true, "tsql": true, "sqlite": true}

// sqlStatement is where a destructive statement starts in a file's text.
type sqlStatement struct {
	start, end int    // the keyword, and the end of what the start pattern matched
	keyword    string // DROP, TRUNCATE, DELETE or UPDATE
	conditions bool   // DELETE and UPDATE: destructive only without a WHERE
}

// destructiveSQL returns, for each line of a file on which a destructive SQL statement starts,
// that statement's keyword in upper case. lines are the file's lines without line endings.
//
// It is a lexical look, not a parser, and it has to tell SQL from prose, since "drop table rows
// here" and "delete from the list" are plain English. A statement counts when it is clearly
// written as SQL: its first keyword is in upper case, it sits inside quotes or backticks, it
// ends with a semicolon, or it is in a .sql file or a fenced ```sql block. A statement ends at a
// semicolon, at the quote it started in, at a blank line, at a code fence or at the end of the
// file. SQL comments (-- and /* */) are removed first, so a commented-out WHERE does not count
// and a commented-out statement is not reported.
func destructiveSQL(file string, lines []string) map[int]string {
	text := strings.Join(lines, "\n")
	if !mayHoldSQL.MatchString(text) {
		return nil
	}
	starts := make([]int, len(lines)) // offset of each line in text
	for i, off := 1, 0; i < len(lines); i++ {
		off += len(lines[i-1]) + 1
		starts[i] = off
	}
	lineOf := func(off int) int { return sort.SearchInts(starts, off+1) - 1 } // 0-based

	// stop[i] is true for a line no statement runs into: blank, or a code fence.
	// sqlCode[i] is true for a line of SQL by its place.
	stop := make([]bool, len(lines))
	sqlCode := make([]bool, len(lines))
	wholeFile := strings.EqualFold(path.Ext(file), ".sql")
	inFence, fenceSQL := false, false
	for i, l := range lines {
		if m := sqlFence.FindStringSubmatch(l); m != nil {
			stop[i] = true
			if inFence {
				inFence, fenceSQL = false, false
			} else {
				inFence, fenceSQL = true, sqlLanguages[strings.ToLower(m[1])]
			}
			continue
		}
		stop[i] = strings.TrimSpace(l) == ""
		sqlCode[i] = wholeFile || (inFence && fenceSQL)
	}

	clean := blankSQLComments(text)
	var found []sqlStatement
	for _, s := range []struct {
		re         *regexp.Regexp
		keyword    string
		conditions bool
	}{{sqlDrop, "DROP", false}, {sqlTruncate, "TRUNCATE", false}, {sqlDelete, "DELETE", true}, {sqlUpdate, "UPDATE", true}} {
		for _, m := range s.re.FindAllStringSubmatchIndex(clean, -1) {
			if s.keyword == "UPDATE" && strings.EqualFold(clean[m[2]:m[3]], "set") {
				continue // ON CONFLICT DO UPDATE SET …
			}
			found = append(found, sqlStatement{start: m[0], end: m[1], keyword: s.keyword, conditions: s.conditions})
		}
	}

	out := map[int]string{}
	for _, st := range found {
		line := lineOf(st.start)
		if _, ok := out[line+1]; ok {
			continue
		}
		lineStart := starts[line]
		quote := openQuote(clean[lineStart:st.start])
		end, semicolon := statementEnd(clean, st.start, quote, starts, stop)
		if st.end > end {
			continue // the pattern ran past the end of the statement
		}
		word := clean[st.start : st.start+len(st.keyword)]
		if !(word == st.keyword || quote != 0 || semicolon || sqlCode[line]) {
			continue // reads as prose
		}
		if st.conditions && hasWhere(blankLiterals(clean[st.start:end])) {
			continue
		}
		out[line+1] = st.keyword
	}
	return out
}

// mayHoldSQL is a quick test that skips files without any of the keywords.
var mayHoldSQL = regexp.MustCompile(`(?i)\b(?:drop|truncate|delete|update)\b`)

// statementEnd returns the offset in text where the statement starting at from ends, and
// whether it ended with a semicolon. quote is the quote the statement sits in, or 0.
func statementEnd(text string, from int, quote byte, starts []int, stop []bool) (int, bool) {
	line := sort.SearchInts(starts, from+1) - 1
	for i := from; i < len(text); i++ {
		switch c := text[i]; {
		case c == ';':
			return i, true
		case quote != 0 && c == quote:
			return i, false
		case c == '\n':
			line++
			if stop[line] {
				return i, false
			}
		}
	}
	return len(text), false
}

// openQuote returns the quote character left open at the end of before (the text of a line up
// to a statement), the innermost when several are, or 0 when none is.
func openQuote(before string) byte {
	var quote byte
	last := -1
	for _, q := range []byte{'"', '\'', '`'} {
		if strings.Count(before, string(q))%2 == 1 {
			if i := strings.LastIndexByte(before, q); i > last {
				quote, last = q, i
			}
		}
	}
	return quote
}

// hasWhere reports whether a DELETE or UPDATE statement limits the rows it changes.
func hasWhere(stmt string) bool {
	return sqlWhere.MatchString(stmt) && !sqlWhereAlways.MatchString(strings.TrimSpace(stmt))
}

// blankSQLComments returns text with SQL comments replaced by spaces, line breaks kept, so that
// offsets and line numbers stay the same. "--" starts a comment only when a space or the end of
// the line follows, so that command-line options like --force stay. A "/*" without a closing
// "*/" is not a comment: it is far more often a path such as /tmp/*.
func blankSQLComments(text string) string {
	b := []byte(text)
	for i := 0; i+1 < len(b); i++ {
		switch {
		case b[i] == '-' && b[i+1] == '-' && (i+2 == len(b) || b[i+2] == ' ' || b[i+2] == '\t' || b[i+2] == '\r' || b[i+2] == '\n'):
			for ; i < len(b) && b[i] != '\n'; i++ {
				b[i] = ' '
			}
		case b[i] == '/' && b[i+1] == '*':
			j := strings.Index(text[i+2:], "*/")
			if j < 0 {
				continue
			}
			for end := i + 2 + j + 2; i < end; i++ {
				if b[i] != '\n' {
					b[i] = ' '
				}
			}
			i--
		}
	}
	return string(b)
}

// blankLiterals returns a statement with the contents of its quoted strings and identifiers on
// one line replaced by spaces, so that SET note = 'where' is not taken for a WHERE clause.
var quoted = regexp.MustCompile("'[^'\\n]*'|\"[^\"\\n]*\"|`[^`\\n]*`")

func blankLiterals(stmt string) string {
	return quoted.ReplaceAllStringFunc(stmt, func(s string) string { return strings.Repeat(" ", len(s)) })
}

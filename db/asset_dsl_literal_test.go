package db

import (
	"strings"
	"testing"
)

// A DSL value is text the analyst typed, not a pattern. `_` and `%` are LIKE
// wildcards, so a search for "exam_ple" used to match "example" and a search for
// "100%" matched every row containing "100". Every operator that builds an ILIKE
// has to escape them and say which character does the escaping.
func TestDSLFuzzyMatchTreatsWildcardsLiterally(t *testing.T) {
	cases := []struct {
		name  string
		query string
		value string // the escaped pattern the query must carry
	}{
		{"underscore in a string field", `domain=exam_ple`, `%exam\_ple%`},
		{"percent in a string field", `domain=100%`, `%100\%%`},
		{"backslash in a string field", `domain=a\b`, `%a\\b%`},
		{"underscore in an exclusion", `domain!=exam_ple`, `%exam\_ple%`},
		{"underscore in an array field", `technology=react_native`, `%react\_native%`},
		{"underscore in an array exclusion", `technology!=react_native`, `%react\_native%`},
		{"underscore in a bare word", `exam_ple`, `%exam\_ple%`},
		{"percent in a bare word", `50%`, `%50\%%`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node, err := ParseDSL(tc.query)
			if err != nil {
				t.Fatalf("ParseDSL(%q) = %v", tc.query, err)
			}
			where, args, err := buildDSLWhere(node)
			if err != nil {
				t.Fatalf("buildDSLWhere(%q) = %v", tc.query, err)
			}
			if len(args) == 0 {
				t.Fatalf("buildDSLWhere(%q) produced no args", tc.query)
			}
			got, ok := args[0].(string)
			if !ok {
				t.Fatalf("buildDSLWhere(%q) first arg is %T, want a string pattern", tc.query, args[0])
			}
			if got != tc.value {
				t.Fatalf("buildDSLWhere(%q) pattern = %q, want %q", tc.query, got, tc.value)
			}
			if !strings.Contains(where, `ESCAPE '\'`) {
				t.Fatalf("buildDSLWhere(%q) = %q, want the ILIKE escape clause", tc.query, where)
			}
			// Every ILIKE in the clause needs the escape clause, not just the first.
			if strings.Count(where, "ILIKE") != strings.Count(where, `ESCAPE '\'`) {
				t.Fatalf("buildDSLWhere(%q) has %d ILIKE and %d escape clauses: %q",
					tc.query, strings.Count(where, "ILIKE"), strings.Count(where, `ESCAPE '\'`), where)
			}
		})
	}
}

// The exact operator compares the column directly, so it must not gain a
// pattern or an escape clause.
func TestDSLExactMatchStaysExact(t *testing.T) {
	node, err := ParseDSL(`domain==exam_ple`)
	if err != nil {
		t.Fatalf("ParseDSL: %v", err)
	}
	where, args, err := buildDSLWhere(node)
	if err != nil {
		t.Fatalf("buildDSLWhere: %v", err)
	}
	if where != "domain = $1" {
		t.Fatalf("exact match built %q, want \"domain = $1\"", where)
	}
	if len(args) != 1 || args[0].(string) != "exam_ple" {
		t.Fatalf("exact match args = %v, want the value unescaped", args)
	}
}

// A quoted value is the way to search for text with a space in it, and a quote
// inside it is written \" . A value that opens a quote and never closes is a
// syntax error: silently searching for the rest of the query is worse than
// saying the query is wrong.
func TestDSLQuotedValues(t *testing.T) {
	node, err := ParseDSL(`page_title="log in"`)
	if err != nil {
		t.Fatalf("ParseDSL quoted value: %v", err)
	}
	if node.expr == nil || node.expr.Value != "log in" {
		t.Fatalf("quoted value parsed as %+v, want \"log in\"", node.expr)
	}

	node, err = ParseDSL(`page_title="say \"hi\""`)
	if err != nil {
		t.Fatalf("ParseDSL escaped quote: %v", err)
	}
	if node.expr == nil || node.expr.Value != `say "hi"` {
		t.Fatalf("escaped quote parsed as %+v, want `say \"hi\"`", node.expr)
	}

	if _, err := ParseDSL(`page_title="unclosed`); err == nil {
		t.Fatal("an unterminated quoted value parsed without an error")
	}
	if _, err := ParseDSL(`"unclosed`); err == nil {
		t.Fatal("an unterminated quoted bare word parsed without an error")
	}
}

// A field and an operator with nothing after them is an incomplete query. It
// used to fall through to the bare-word reader, so "domain=" quietly became a
// full-text search for the seven characters "domain=".
func TestDSLFieldWithoutAValueIsASyntaxError(t *testing.T) {
	for _, q := range []string{`domain=`, `port=`, `domain!=`, `page_title==`, `port>`} {
		if _, err := ParseDSL(q); err == nil {
			t.Errorf("ParseDSL(%q) parsed without an error", q)
		}
	}
	// A value that merely starts with the same characters still parses.
	node, err := ParseDSL(`domain=example.com`)
	if err != nil {
		t.Fatalf("ParseDSL(domain=example.com) = %v", err)
	}
	if node.expr == nil || node.expr.Value != "example.com" {
		t.Fatalf("domain=example.com parsed as %+v", node.expr)
	}
}

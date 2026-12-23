package migrations

import (
	"strconv"
	"strings"
	"testing"
)

// Apply records a file under the number before its first underscore. Two files
// sharing that number stop every database with "checksum changed", so the
// numbering is checked without needing a database.
func TestMigrationFilesAreNumberedOnce(t *testing.T) {
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	next := 1
	for _, entry := range entries {
		if !isMigration(entry.Name()) {
			continue
		}
		parts := strings.SplitN(entry.Name(), "_", 2)
		number, e := strconv.Atoi(parts[0])
		if e != nil || len(parts) != 2 || parts[1] == ".sql" || len(parts[0]) != 3 {
			t.Fatalf("%s must be named NNN_description.sql", entry.Name())
		}
		if number != next {
			t.Fatalf("%s is number %03d; the next free number is %03d", entry.Name(), number, next)
		}
		next++
	}
	if next == 1 {
		t.Fatal("no migration files")
	}
}

func TestHiddenFilesAreNeverMigrations(t *testing.T) {
	for _, name := range []string{"001_m1.sql", "018_assistant.sql"} {
		if !isMigration(name) {
			t.Fatalf("%s is a migration", name)
		}
	}
	for _, name := range []string{"._001_m1.sql", ".DS_Store", "_scratch.sql", "notes.txt"} {
		if isMigration(name) {
			t.Fatalf("%s must not be executed as a migration", name)
		}
	}
}

// Apply splits a file on every ";". A semicolon inside a string literal or a
// comment would cut a statement in two, so neither may contain one.
func TestMigrationStatementsSplitCleanly(t *testing.T) {
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !isMigration(entry.Name()) {
			continue
		}
		raw, e := files.ReadFile(entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		peek := func(i int) byte {
			if i+1 < len(raw) {
				return raw[i+1]
			}
			return 0
		}
		var quote byte
		line, block := false, false
		for i := 0; i < len(raw); i++ {
			c := raw[i]
			if line || block || quote != 0 {
				if c == ';' {
					t.Fatalf("%s: a semicolon inside a literal or comment would be split as a statement separator", entry.Name())
				}
			}
			switch {
			case line:
				if c == '\n' {
					line = false
				}
			case block:
				if c == '*' && peek(i) == '/' {
					block = false
					i++
				}
			case quote != 0:
				if c == '\\' && quote == '\'' {
					i++
				} else if c == quote {
					if peek(i) == quote {
						i++
					} else {
						quote = 0
					}
				}
			case c == '\'' || c == '"':
				quote = c
			case c == '#':
				line = true
			case c == '-' && peek(i) == '-':
				line = true
			case c == '/' && peek(i) == '*':
				block = true
				i++
			}
		}
		if quote != 0 || block {
			t.Fatalf("%s ends inside an unterminated literal or comment", entry.Name())
		}
	}
}

package main

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// cliFormattedError renders through fmt.Formatter, like errors from custom writers.
type cliFormattedError struct{ text string }

func (e cliFormattedError) Error() string { return "plain:" + e.text }

func (e cliFormattedError) Format(f fmt.State, verb rune) {
	fmt.Fprint(f, "<formatted:"+e.text+">")
}

// cliTextFailingWriter records the writes it accepts, then fails each
// remaining write with fail after reporting at most partial bytes.
type cliTextFailingWriter struct {
	accept  int
	partial int
	fail    error
	writes  int
	bytes.Buffer
}

func (w *cliTextFailingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes <= w.accept {
		return w.Buffer.Write(p)
	}
	n := min(w.partial, len(p))
	w.Buffer.Write(p[:n])
	return n, w.fail
}

func TestCLITextWriteFailureReportsSanitizedError(t *testing.T) {
	root := writeLintFixture(t)
	file := filepath.Join(root, "AGENTS.md")
	first := file + ":2:1: warning duplicate-instruction: Duplicate instruction: ALWAYS RUN TESTS (first at " + file + ":1)\n"
	for _, tt := range []struct {
		name    string
		writer  *cliTextFailingWriter
		wantOut string
		wantErr string
	}{
		{"immediate error", &cliTextFailingWriter{fail: errors.New("disk full")}, "", "instrlint: write output: disk full\n"},
		{"partial write", &cliTextFailingWriter{partial: 5, fail: errors.New("short write")}, first[:5], "instrlint: write output: short write\n"},
		{"non-graphic error text", &cliTextFailingWriter{fail: errors.New("device\x01busy")}, "", "instrlint: write output: \"device\\x01busy\"\n"},
		{"formatted error", &cliTextFailingWriter{fail: cliFormattedError{"device busy"}}, "", "instrlint: write output: <formatted:device busy>\n"},
		{"formatted error with non-graphic text", &cliTextFailingWriter{fail: cliFormattedError{"device\x01busy"}}, "", "instrlint: write output: \"<formatted:device\\x01busy>\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer

			code := run([]string{file}, tt.writer, &stderr)

			if code != 2 || tt.writer.writes != 1 || tt.writer.String() != tt.wantOut || stderr.String() != tt.wantErr {
				t.Fatalf("code=%d writes=%d stdout=%q stderr=%q, want code 2, 1 write, stdout %q, stderr %q",
					code, tt.writer.writes, tt.writer.String(), stderr.String(), tt.wantOut, tt.wantErr)
			}
		})
	}
}

// TestCLITextAndJSONWriteFailureFormatting pins that both formats keep the
// printable representation of a writer error and differ only in where the
// quoting starts.
func TestCLITextAndJSONWriteFailureFormatting(t *testing.T) {
	root := writeLintFixture(t)
	file := filepath.Join(root, "AGENTS.md")
	for _, tt := range []struct {
		name     string
		fail     error
		wantText string
		wantJSON string
	}{
		{"plain", errors.New("disk full"),
			"instrlint: write output: disk full\n", "instrlint: write output: disk full\n"},
		{"non-graphic text", errors.New("device\x01busy"),
			"instrlint: write output: \"device\\x01busy\"\n", "instrlint: \"write output: device\\x01busy\"\n"},
		{"formatted", cliFormattedError{"device busy"},
			"instrlint: write output: <formatted:device busy>\n", "instrlint: write output: <formatted:device busy>\n"},
		{"formatted non-graphic text", cliFormattedError{"device\x01busy"},
			"instrlint: write output: \"<formatted:device\\x01busy>\"\n", "instrlint: \"write output: <formatted:device\\x01busy>\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			textWriter := &cliTextFailingWriter{fail: tt.fail}
			if code := run([]string{file}, textWriter, &stderr); code != 2 || stderr.String() != tt.wantText {
				t.Fatalf("text code=%d stderr=%q, want 2 and %q", code, stderr.String(), tt.wantText)
			}

			stderr.Reset()
			jsonWriter := &cliTextFailingWriter{fail: tt.fail}
			if code := run([]string{file, "--format", "json"}, jsonWriter, &stderr); code != 2 || stderr.String() != tt.wantJSON {
				t.Fatalf("json code=%d stderr=%q, want 2 and %q", code, stderr.String(), tt.wantJSON)
			}
			if strings.ContainsRune(stderr.String(), '\x01') {
				t.Fatalf("stderr contains a raw non-graphic character: %q", stderr.String())
			}
		})
	}
}

func TestCLITextSummaryWriteFailure(t *testing.T) {
	root := writeLintFixture(t)
	file := filepath.Join(root, "AGENTS.md")
	writer := &cliTextFailingWriter{accept: 2, fail: errors.New("device\x01busy")}
	var stderr bytes.Buffer

	code := run([]string{file}, writer, &stderr)

	wantOut := file + ":2:1: warning duplicate-instruction: Duplicate instruction: ALWAYS RUN TESTS (first at " + file + ":1)\n" +
		file + ":4:1: warning conflicting-instruction: Conflicting instruction: Never use npm. (conflicts with " + file + ":3)\n"
	if code != 2 || writer.writes != 3 || writer.String() != wantOut {
		t.Fatalf("code=%d writes=%d stdout=%q, want code 2, 3 writes, stdout %q", code, writer.writes, writer.String(), wantOut)
	}
	if stderr.String() != "instrlint: write output: \"device\\x01busy\"\n" {
		t.Fatalf("stderr=%q", stderr.String())
	}
}

func TestCLITextFilesystemErrorUnchanged(t *testing.T) {
	root := writeLintFixture(t)
	missing := filepath.Join(root, "missing")
	var stdout, stderr bytes.Buffer

	code := run([]string{missing}, &stdout, &stderr)

	if code != 2 || stdout.Len() != 0 {
		t.Fatalf("code=%d stdout=%q, want 2 and no output", code, stdout.String())
	}
	if want := "instrlint: access " + strconv.Quote(missing) + ": "; !strings.HasPrefix(stderr.String(), want) {
		t.Fatalf("stderr=%q, want prefix %q", stderr.String(), want)
	}
	if strings.HasPrefix(stderr.String(), `instrlint: "`) || !strings.HasSuffix(stderr.String(), "\n") || strings.Count(stderr.String(), "\n") != 1 {
		t.Fatalf("stderr=%q, want one unquoted line", stderr.String())
	}
}

func TestCLITextFilesystemErrorSanitized(t *testing.T) {
	root := writeLintFixture(t)
	// Nothing is created on disk: the non-graphic character only appears in an
	// argument that does not exist.
	path := filepath.Join(root, "missing\u200bname")
	var stdout, stderr bytes.Buffer

	code := run([]string{path}, &stdout, &stderr)

	if code != 2 || stdout.Len() != 0 {
		t.Fatalf("code=%d stdout=%q, want 2 and no output", code, stdout.String())
	}
	if strings.ContainsRune(stderr.String(), '\u200b') {
		t.Fatalf("stderr contains a raw non-graphic character: %q", stderr.String())
	}
	line := strings.TrimSuffix(stderr.String(), "\n")
	if !strings.HasPrefix(line, `instrlint: "access \"`) || !strings.HasSuffix(line, `"`) || strings.Count(line, "\n") != 0 {
		t.Fatalf("stderr=%q, want one quoted message", stderr.String())
	}
	message, err := strconv.Unquote(strings.TrimPrefix(line, "instrlint: "))
	if err != nil {
		t.Fatalf("stderr message is not a quoted Go string literal: %q", line)
	}
	if want := "access " + strconv.Quote(path) + ": "; !strings.HasPrefix(message, want) {
		t.Fatalf("stderr message = %q, want prefix %q", message, want)
	}
}

func TestCLITextDefaultAndExplicitPerFile(t *testing.T) {
	root := writeLintFixture(t)
	file := filepath.Join(root, "AGENTS.md")
	japanese := filepath.Join(root, "sub", "AGENTS.md")
	for _, tt := range []struct {
		name string
		path string
		code int
		want string
	}{
		{"file with duplicates and conflicts", file, 1,
			file + ":2:1: warning duplicate-instruction: Duplicate instruction: ALWAYS RUN TESTS (first at " + file + ":1)\n" +
				file + ":4:1: warning conflicting-instruction: Conflicting instruction: Never use npm. (conflicts with " + file + ":3)\n\n2 warnings\n"},
		{"file with japanese text", japanese, 1,
			japanese + ":2:1: warning duplicate-instruction: Duplicate instruction: 必ずテストを実行すること。 (first at " + japanese + ":1)\n\n1 warning\n"},
		{"file without findings", filepath.Join(root, "clean", "AGENTS.md"), 0, ""},
		{"directory without instruction files", filepath.Join(root, "empty"), 0, "no supported instruction files found\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stderr, defaultOut, beforePath, afterPath bytes.Buffer
			codes := []int{
				run([]string{tt.path}, &defaultOut, &stderr),
				run([]string{"--format", "text", tt.path}, &beforePath, &stderr),
				run([]string{tt.path, "--format", "text"}, &afterPath, &stderr),
			}
			for _, code := range codes {
				if code != tt.code {
					t.Fatalf("codes=%v, want all %d", codes, tt.code)
				}
			}
			if defaultOut.String() != tt.want || beforePath.String() != tt.want || afterPath.String() != tt.want {
				t.Fatalf("default=%q before=%q after=%q, want %q", defaultOut.String(), beforePath.String(), afterPath.String(), tt.want)
			}
			if stderr.Len() != 0 {
				t.Fatalf("stderr=%q, want empty", stderr.String())
			}
		})
	}
}

// TestCLITextAndJSONAgreeOnSharedFixture renders the documented text layout
// from the JSON records and requires the text output to match it byte for byte.
func TestCLITextAndJSONAgreeOnSharedFixture(t *testing.T) {
	root := writeLintFixture(t)
	var textOut, jsonOut, stderr bytes.Buffer

	textCode := run([]string{root}, &textOut, &stderr)
	jsonCode := run([]string{root, "--format", "json"}, &jsonOut, &stderr)

	diagnostics := assertCLIJSONSafe(t, jsonOut.Bytes())
	var want strings.Builder
	for _, diagnostic := range diagnostics {
		label := "first at"
		if diagnostic.Rule == "conflicting-instruction" {
			label = "conflicts with"
		}
		fmt.Fprintf(&want, "%s:%d:%d: %s %s: %s (%s %s:%d)\n", diagnostic.Path, diagnostic.Line, diagnostic.Column,
			diagnostic.Severity, diagnostic.Rule, diagnostic.Message, label, diagnostic.Related.Path, diagnostic.Related.Line)
	}
	word := "warnings"
	if len(diagnostics) == 1 {
		word = "warning"
	}
	fmt.Fprintf(&want, "\n%d %s\n", len(diagnostics), word)
	if textCode != 1 || jsonCode != 1 || stderr.Len() != 0 {
		t.Fatalf("text code=%d json code=%d stderr=%q", textCode, jsonCode, stderr.String())
	}
	if textOut.String() != want.String() {
		t.Fatalf("text output=%q, want %q", textOut.String(), want.String())
	}
}

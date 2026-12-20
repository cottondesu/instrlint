package instrlint

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The characters below are an inert sample of what strconv.IsGraphic
// rejects. None is a terminal control string, line break, or bidirectional
// override.
const (
	inertSOH  = "\x01"   // ASCII start of heading
	inertUS   = "\x1f"   // ASCII unit separator
	inertDEL  = "\x7f"   // ASCII delete
	inertZWSP = "\u200b" // zero width space
	inertINV  = "\u2063" // invisible separator
)

func TestReport_ordinaryOutputUnchanged(t *testing.T) {
	diagnostics := []Diagnostic{
		{
			Rule: "duplicate-instruction", Severity: Warning,
			Message:  `Duplicate instruction: Use "npm" <pkg> & cache C:\npm café`,
			Location: Location{File: `C:\proj "q"\AGENTS.md`, Line: 12, Column: 3},
			Related:  Location{File: `C:\proj "q"\AGENTS.md`, Line: 4, Column: 1},
		},
		{
			Rule: "conflicting-instruction", Severity: Warning,
			Message:  "Conflicting instruction: 必ずテストを実行すること。",
			Location: Location{File: "ドキュメント/AGENTS.md", Line: 2147483647, Column: 1},
			Related:  Location{File: "ドキュメント/AGENTS.md", Line: 1, Column: 1},
		},
		{
			Rule: "duplicate-instruction", Severity: Warning,
			Message:  "Duplicate instruction: keep\u00a0the\u00a0file",
			Location: Location{File: "docs/AGENTS.md", Line: 7, Column: 1},
			Related:  Location{File: "docs/AGENTS.md", Line: 1, Column: 1},
		},
	}
	original := append([]Diagnostic(nil), diagnostics...)
	var output bytes.Buffer

	err := Report(&output, diagnostics)

	if err != nil {
		t.Fatal(err)
	}
	want := `C:\proj "q"\AGENTS.md:12:3: warning duplicate-instruction: Duplicate instruction: Use "npm" <pkg> & cache C:\npm café (first at C:\proj "q"\AGENTS.md:4)` + "\n" +
		"ドキュメント/AGENTS.md:2147483647:1: warning conflicting-instruction: Conflicting instruction: 必ずテストを実行すること。 (conflicts with ドキュメント/AGENTS.md:1)\n" +
		"docs/AGENTS.md:7:1: warning duplicate-instruction: Duplicate instruction: keep\u00a0the\u00a0file (first at docs/AGENTS.md:1)\n" +
		"\n3 warnings\n"
	if output.String() != want {
		t.Fatalf("Report() = %q, want %q", output.String(), want)
	}
	if !reflect.DeepEqual(diagnostics, original) {
		t.Fatalf("Report() modified diagnostics: %#v", diagnostics)
	}
}

func TestReport_escapesEachNonGraphicField(t *testing.T) {
	for _, tt := range []struct {
		name   string
		raw    rune
		change func(*Diagnostic)
		want   string
	}{
		{
			name: "graphic only",
			want: "docs/AGENTS.md:2:1: warning duplicate-instruction: Duplicate instruction: Always run tests (first at docs/AGENTS.md:1)\n",
		},
		{
			name: "path", raw: '\x01',
			change: func(d *Diagnostic) { d.File = "dir" + inertSOH + "name/AGENTS.md" },
			want:   "\"dir\\x01name/AGENTS.md\":2:1: warning duplicate-instruction: Duplicate instruction: Always run tests (first at docs/AGENTS.md:1)\n",
		},
		{
			name: "severity", raw: '\x1f',
			change: func(d *Diagnostic) { d.Severity = Severity("warn" + inertUS + "ing") },
			want:   "docs/AGENTS.md:2:1: \"warn\\x1fing\" duplicate-instruction: Duplicate instruction: Always run tests (first at docs/AGENTS.md:1)\n",
		},
		{
			name: "rule", raw: '\x7f',
			change: func(d *Diagnostic) { d.Rule = "duplicate" + inertDEL + "-instruction" },
			want:   "docs/AGENTS.md:2:1: warning \"duplicate\\x7f-instruction\": Duplicate instruction: Always run tests (first at docs/AGENTS.md:1)\n",
		},
		{
			name: "message", raw: '\u200b',
			change: func(d *Diagnostic) { d.Message = "Duplicate instruction: use" + inertZWSP + "npm." },
			want:   "docs/AGENTS.md:2:1: warning duplicate-instruction: \"Duplicate instruction: use\\u200bnpm.\" (first at docs/AGENTS.md:1)\n",
		},
		{
			name: "related path", raw: '\u2063',
			change: func(d *Diagnostic) { d.Related.File = "dir" + inertINV + "name/AGENTS.md" },
			want:   "docs/AGENTS.md:2:1: warning duplicate-instruction: Duplicate instruction: Always run tests (first at \"dir\\u2063name/AGENTS.md\":1)\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			diagnostics := []Diagnostic{{
				Rule: "duplicate-instruction", Severity: Warning,
				Message:  "Duplicate instruction: Always run tests",
				Location: Location{File: "docs/AGENTS.md", Line: 2, Column: 1},
				Related:  Location{File: "docs/AGENTS.md", Line: 1, Column: 1},
			}}
			if tt.change != nil {
				tt.change(&diagnostics[0])
			}
			original := append([]Diagnostic(nil), diagnostics...)
			var output bytes.Buffer

			err := Report(&output, diagnostics)

			if err != nil {
				t.Fatal(err)
			}
			if got := output.String(); got != tt.want+"\n1 warning\n" {
				t.Fatalf("Report() = %q, want %q", got, tt.want+"\n1 warning\n")
			}
			if tt.raw != 0 && strings.ContainsRune(output.String(), tt.raw) {
				t.Fatalf("Report() wrote raw non-graphic character %U", tt.raw)
			}
			if got := strings.Count(output.String(), "\n"); got != 3 {
				t.Fatalf("Report() wrote %d newlines, want 3", got)
			}
			if !reflect.DeepEqual(diagnostics, original) {
				t.Fatalf("Report() modified diagnostics: %#v", diagnostics)
			}
		})
	}
}

func TestReport_escapesNonGraphicCharacterCategories(t *testing.T) {
	var samples []string
	for code := rune(0); code <= 0x1f; code++ {
		samples = append(samples, string(code))
	}
	for code := rune(0x7f); code <= 0x9f; code++ {
		samples = append(samples, string(code))
	}
	samples = append(samples, "\u2028", "\u2029", "\u202e", "\u2066", "\xff")
	for _, sample := range samples {
		d := Diagnostic{
			Location: Location{File: sample, Line: 2, Column: 1},
			Related:  Location{File: "docs/AGENTS.md", Line: 1, Column: 1},
			Severity: Warning,
			Rule:     "duplicate-instruction",
			Message:  "Run tests",
		}
		var output bytes.Buffer
		if err := Report(&output, []Diagnostic{d}); err != nil {
			t.Fatal(err)
		}
		want := strconv.QuoteToGraphic(sample) + ":2:1: warning duplicate-instruction: Run tests (first at docs/AGENTS.md:1)\n\n1 warning\n"
		if output.String() != want {
			t.Fatalf("sample %q: Report() = %q, want %q", sample, output.String(), want)
		}
	}
}

func TestReport_keepsConflictLabelWhenOtherFieldsEscape(t *testing.T) {
	diagnostics := []Diagnostic{{
		Rule: "conflicting-instruction", Severity: Warning,
		Message:  "Conflicting instruction: Never use" + inertZWSP + "npm.",
		Location: Location{File: "dir" + inertSOH + "name/AGENTS.md", Line: 2, Column: 1},
		Related:  Location{File: "dir" + inertSOH + "name/AGENTS.md", Line: 1, Column: 1},
	}}
	var output bytes.Buffer

	err := Report(&output, diagnostics)

	if err != nil {
		t.Fatal(err)
	}
	want := "\"dir\\x01name/AGENTS.md\":2:1: warning conflicting-instruction: " +
		"\"Conflicting instruction: Never use\\u200bnpm.\" (conflicts with \"dir\\x01name/AGENTS.md\":1)\n\n1 warning\n"
	if output.String() != want {
		t.Fatalf("Report() = %q, want %q", output.String(), want)
	}
}

// reportFailingWriter accepts a fixed number of writes and fails the rest.
type reportFailingWriter struct {
	accept int
	fail   error
	writes int
	bytes.Buffer
}

func (w *reportFailingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > w.accept {
		return 0, w.fail
	}
	return w.Buffer.Write(p)
}

// reportFormattedError renders differently through fmt.Formatter, the way an
// error from a custom writer can.
type reportFormattedError struct{ text string }

func (e reportFormattedError) Error() string { return "plain:" + e.text }

func (e reportFormattedError) Format(f fmt.State, verb rune) {
	fmt.Fprint(f, "<formatted:"+e.text+">")
}

func TestReport_propagatesWriterErrors(t *testing.T) {
	diagnostics := []Diagnostic{
		{Rule: "duplicate-instruction", Severity: Warning, Message: "Duplicate instruction: a",
			Location: Location{File: "A.md", Line: 2, Column: 1}, Related: Location{File: "A.md", Line: 1, Column: 1}},
		{Rule: "duplicate-instruction", Severity: Warning, Message: "Duplicate instruction: b",
			Location: Location{File: "B.md", Line: 2, Column: 1}, Related: Location{File: "B.md", Line: 1, Column: 1}},
	}
	const first = "A.md:2:1: warning duplicate-instruction: Duplicate instruction: a (first at A.md:1)\n"
	const second = "B.md:2:1: warning duplicate-instruction: Duplicate instruction: b (first at B.md:1)\n"
	sentinel := errors.New("disk full")
	for _, tt := range []struct {
		name   string
		accept int
		want   string
	}{
		{"first record", 0, ""},
		{"second record", 1, first},
		{"summary", 2, first + second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writer := &reportFailingWriter{accept: tt.accept, fail: sentinel}

			err := Report(writer, diagnostics)

			if err != sentinel {
				t.Fatalf("Report() error = %v, want the writer error", err)
			}
			if writer.writes != tt.accept+1 || writer.String() != tt.want {
				t.Fatalf("writes = %d output = %q, want %d writes and %q", writer.writes, writer.String(), tt.accept+1, tt.want)
			}
		})
	}

	for _, tt := range []struct {
		name        string
		diagnostics []Diagnostic
	}{
		{"nil", nil},
		{"empty", []Diagnostic{}},
	} {
		t.Run("no writes for "+tt.name, func(t *testing.T) {
			writer := &reportFailingWriter{fail: sentinel}
			if err := Report(writer, tt.diagnostics); err != nil || writer.writes != 0 {
				t.Fatalf("Report() error = %v after %d writes, want nil after none", err, writer.writes)
			}
		})
	}

	formatted := reportFormattedError{"disk full"}
	writer := &reportFailingWriter{fail: formatted}
	if err := Report(writer, diagnostics); err != formatted {
		t.Fatalf("Report() error = %v, want the original writer error", err)
	}
	if got := fmt.Sprint(writer.fail); got != "<formatted:disk full>" {
		t.Fatalf("fmt.Sprint() = %q, want the formatter text", got)
	}
	if got := strconv.QuoteToGraphic(fmt.Sprint(writer.fail)); got != `"<formatted:disk full>"` {
		t.Fatalf("quoted formatter text = %q", got)
	}
}

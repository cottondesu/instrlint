package instrlint

import (
	"fmt"
	"strings"
	"testing"
)

// longContinuationDocument builds one benign list item followed by count
// indented continuation lines. It returns the document and the single
// instruction text the parser must produce for it.
func longContinuationDocument(count int) ([]byte, string) {
	parts := make([]string, 0, count+1)
	var document strings.Builder
	document.WriteString("- Run the complete test suite before committing changes to the repository.\n")
	parts = append(parts, "Run the complete test suite before committing changes to the repository.")
	for i := 1; i <= count; i++ {
		line := fmt.Sprintf("Include the generated report for step %d so that reviewers can verify the outcome.", i)
		parts = append(parts, line)
		document.WriteString("  ")
		document.WriteString(line)
		document.WriteByte('\n')
	}
	return []byte(document.String()), strings.Join(parts, " ")
}

// firstDifference returns the byte offset where a and b stop matching.
func firstDifference(a, b string) int {
	limit := min(len(a), len(b))
	for i := 0; i < limit; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return limit
}

// assertContinuationInstructions compares instructions while keeping failure
// messages readable for very long continuation text.
func assertContinuationInstructions(t *testing.T, got, want []Instruction) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d instructions, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Line != want[i].Line || got[i].Column != want[i].Column {
			t.Fatalf("instruction %d at %d:%d, want %d:%d", i, got[i].Line, got[i].Column, want[i].Line, want[i].Column)
		}
		if got[i].Text != want[i].Text {
			t.Fatalf("instruction %d text differs: got %d bytes, want %d bytes, first difference at byte %d",
				i, len(got[i].Text), len(want[i].Text), firstDifference(got[i].Text, want[i].Text))
		}
	}
}

func TestParse_longContinuation(t *testing.T) {
	for _, count := range []int{1, 2, 3, 64, 1000} {
		t.Run(fmt.Sprintf("%d_lines", count), func(t *testing.T) {
			data, wantText := longContinuationDocument(count)
			got, err := Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			assertContinuationInstructions(t, got, []Instruction{{Text: wantText, Line: 1, Column: 1}})
		})
	}
}

func TestParse_longIndividualContinuationAtEOF(t *testing.T) {
	line := strings.Repeat("記録を確認する。 ", 4096) + "完了。"
	got, err := Parse([]byte("- テストを実行する。\r\n  " + line))
	if err != nil {
		t.Fatal(err)
	}
	want := []Instruction{{Text: "テストを実行する。 " + line, Line: 1, Column: 1}}
	assertContinuationInstructions(t, got, want)
}

func TestParse_longContinuationAcrossManyItems(t *testing.T) {
	const items, linesPerItem = 50, 20
	var document strings.Builder
	want := make([]Instruction, 0, items)
	for i := 0; i < items; i++ {
		parts := []string{fmt.Sprintf("Run checks for module %d before merging.", i+1)}
		document.WriteString("- ")
		document.WriteString(parts[0])
		document.WriteByte('\n')
		for j := 1; j <= linesPerItem; j++ {
			line := fmt.Sprintf("Record the result of check %d in the merge request description.", j)
			parts = append(parts, line)
			document.WriteString("  ")
			document.WriteString(line)
			document.WriteByte('\n')
		}
		want = append(want, Instruction{Text: strings.Join(parts, " "), Line: 1 + i*(linesPerItem+1), Column: 1})
	}
	got, err := Parse([]byte(document.String()))
	if err != nil {
		t.Fatal(err)
	}
	assertContinuationInstructions(t, got, want)
}

func TestParse_continuationFlushPoints(t *testing.T) {
	type continuationCase struct {
		name string
		data string
		want []Instruction
	}
	first := []Instruction{{Text: "Use npm for scripts.", Line: 1, Column: 1}}
	both := func(line int) []Instruction {
		return []Instruction{
			{Text: "Use npm for scripts.", Line: 1, Column: 1},
			{Text: "Use pnpm for docs.", Line: line, Column: 1},
		}
	}
	cases := []continuationCase{
		{"next item", "- Use npm\n  for scripts.\n- Use pnpm\n  for docs.\n", both(3)},
		{"blank line", "- Use npm\n  for scripts.\n\n- Use pnpm\n  for docs.\n", both(4)},
		{"nested items", "- Before committing:\n  - Run unit tests\n    before pushing.\n  - Run integration tests\n    before releasing.\n- After committing:\n  - Push only after review\n    is complete.\n", []Instruction{
			{Text: "Run unit tests before pushing.", Line: 2, Column: 3},
			{Text: "Run integration tests before releasing.", Line: 4, Column: 3},
			{Text: "Push only after review is complete.", Line: 7, Column: 3},
		}},
		{"fenced code block", "- Use npm\n  for scripts.\n```sh\nnpm install\n```\n- Use pnpm\n  for docs.\n", both(6)},
		{"paragraph", "- Use npm\n  for scripts.\nRun tests.\n- Use pnpm\n  for docs.\n", []Instruction{
			{Text: "Use npm for scripts.", Line: 1, Column: 1},
			{Text: "Run tests.", Line: 3, Column: 1},
			{Text: "Use pnpm for docs.", Line: 4, Column: 1},
		}},
		{"indented continuation", "- Use npm\n    for scripts.\n", first},
		{"nested item boundary", "- Use npm\n     - nested item\n", []Instruction{
			{Text: "Use npm", Line: 1, Column: 1},
			{Text: "nested item", Line: 2, Column: 6},
		}},
		{"deeper line stays continuation", "- Use npm\n      - not a nested item\n", []Instruction{
			{Text: "Use npm - not a nested item", Line: 1, Column: 1},
		}},
		{"marker variants", "* Use npm\n  for scripts.\n+ Use pnpm\n  for docs.\n3) Run tests\n  before release.\n", []Instruction{
			{Text: "Use npm for scripts.", Line: 1, Column: 1},
			{Text: "Use pnpm for docs.", Line: 3, Column: 1},
			{Text: "Run tests before release.", Line: 5, Column: 1},
		}},
		{"ordered list item at list indent", "1. Use npm for frontend dependencies.\n     2. Use pnpm for frontend dependencies.\n     continuation text\n", []Instruction{
			{Text: "Use npm for frontend dependencies.", Line: 1, Column: 1},
			{Text: "Use pnpm for frontend dependencies.", Line: 2, Column: 6},
		}},
		{"ordered list continuation", "1. Use npm for frontend dependencies.\n     2. Use pnpm for frontend dependencies.\n      continuation text\n", []Instruction{
			{Text: "Use npm for frontend dependencies.", Line: 1, Column: 1},
			{Text: "Use pnpm for frontend dependencies. continuation text", Line: 2, Column: 6},
		}},
		{"html comment on item", "- Use npm. <!-- note -->\n  for scripts.\n", []Instruction{
			{Text: "Use npm. for scripts.", Line: 1, Column: 1},
		}},
		{"html comment on continuation", "- Use npm\n  for scripts <!-- old -->\n  everywhere.\n", []Instruction{
			{Text: "Use npm for scripts everywhere.", Line: 1, Column: 1},
		}},
		{"unclosed html comment", "- Use npm\n  for scripts <!-- unclosed\n  everywhere.\n-->\n- Use pnpm\n  for docs.\n", []Instruction{
			{Text: "Use npm for scripts", Line: 1, Column: 1},
			{Text: "Use pnpm for docs.", Line: 5, Column: 1},
		}},
		{"crlf line endings", "- Use npm\r\n  for scripts.\r\n  everywhere.\r\n", []Instruction{
			{Text: "Use npm for scripts. everywhere.", Line: 1, Column: 1},
		}},
		{"tab indentation", "- Use npm\n\tfor scripts.\n", first},
		{"japanese text", "- 必ずテストを実行してください\n  その結果を記録すること\n", []Instruction{
			{Text: "必ずテストを実行してください その結果を記録すること", Line: 1, Column: 1},
		}},
	}
	for _, separator := range []struct{ name, line string }{
		{"heading", "## Notes"},
		{"horizontal rule", "---"},
		{"blockquote", "> quoted"},
		{"table", "| a | b |"},
		{"inline code line", "`code only`"},
	} {
		cases = append(cases, continuationCase{separator.name,
			"- Use npm\n  for scripts.\n" + separator.line + "\n- Use pnpm\n  for docs.\n", both(4)})
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse([]byte(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("Parse() = %#v, want %#v", got, tt.want)
			}
			assertContinuationInstructions(t, got, tt.want)
		})
	}
}

func TestParse_continuationKeepsNilAndEmptyResults(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
	}{
		{"nil", nil},
		{"empty", []byte("")},
		{"newline", []byte("\n")},
		{"crlf newline", []byte("\r\n")},
		{"whitespace", []byte("  \t\n")},
		{"empty item", []byte("- \n")},
		{"intro item", []byte("- Before committing:\n")},
		{"intro item with deeper line", []byte("- Before committing:\n    run tests.\n")},
		{"code only item", []byte("- `go test`\n")},
		{"code only item with continuation", []byte("- `go test`\n  before commit.\n")},
		{"heading", []byte("# Title\n")},
		{"indented code", []byte("    code()\n")},
		{"fenced code", []byte("```go\n- Ignore this.\n```\n")},
		{"blockquote", []byte("> quoted\n")},
		{"horizontal rule", []byte("---\n")},
		{"table", []byte("| a | b |\n")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.data)
			if err != nil {
				t.Fatalf("Parse() error = %v, want nil", err)
			}
			if got != nil {
				t.Fatalf("Parse() = %#v, want nil", got)
			}
		})
	}
}

func TestParse_continuationPreservesUTF8Error(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
	}{
		{"after continuation", []byte("- Use npm.\n  for scripts.\n\xff")},
		{"before continuation", []byte("\xff- Use npm.\n  for scripts.\n")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.data)
			if err == nil || err.Error() != "invalid UTF-8" {
				t.Fatalf("Parse() error = %v, want invalid UTF-8", err)
			}
			if got != nil {
				t.Fatalf("Parse() = %#v, want nil", got)
			}
		})
	}
}

func BenchmarkParseLongContinuation(b *testing.B) {
	for _, count := range []int{128, 256, 512, 1024, 2048} {
		data, _ := longContinuationDocument(count)
		b.Run(fmt.Sprintf("%d_lines_%d_bytes", count, len(data)), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				if _, err := Parse(data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

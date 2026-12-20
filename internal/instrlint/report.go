package instrlint

import (
	"fmt"
	"io"
	"strings"
)

// Report writes diagnostics to w, one line each, followed by a summary line.
// Every dynamic text field goes through SafeScopeText, so a value holding
// control or other non-graphic characters is written as a quoted Go string
// literal and each diagnostic stays on one line.
func Report(w io.Writer, diagnostics []Diagnostic) error {
	for _, diagnostic := range diagnostics {
		relatedLabel := "first at"
		if diagnostic.Rule == "conflicting-instruction" {
			relatedLabel = "conflicts with"
		}
		if _, err := fmt.Fprintf(w, "%s:%d:%d: %s %s: %s (%s %s:%d)\n",
			SafeScopeText(diagnostic.File), diagnostic.Line, diagnostic.Column,
			SafeScopeText(string(diagnostic.Severity)), SafeScopeText(diagnostic.Rule), SafeScopeText(diagnostic.Message),
			relatedLabel, SafeScopeText(diagnostic.Related.File), diagnostic.Related.Line); err != nil {
			return err
		}
	}
	if len(diagnostics) > 0 {
		_, err := fmt.Fprintf(w, "\n%d %s\n", len(diagnostics), plural("warning", len(diagnostics)))
		return err
	}
	return nil
}

func plural(word string, count int) string {
	if count == 1 {
		return word
	}
	return strings.TrimSpace(word) + "s"
}

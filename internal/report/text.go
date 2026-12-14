package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
)

// TextOptions controls human-readable terminal formatting.
type TextOptions struct {
	Color bool
	Quiet bool // When true, emit nothing on a clean pass.
}

// WriteText formats findings as a readable terminal report.
func WriteText(w io.Writer, res analyzer.Result, opts TextOptions) error {
	paint := func(code, s string) string {
		if !opts.Color {
			return s
		}
		return code + s + ansiReset
	}

	if len(res.Findings) == 0 {
		if opts.Quiet {
			return nil
		}
		waivedNote := ""
		if res.Summary.Waived > 0 {
			waivedNote = fmt.Sprintf(" (%d waived)", res.Summary.Waived)
		}
		_, err := fmt.Fprintf(w, "%s Checked %d file(s): no issues found%s.\n",
			paint(ansiGreen+ansiBold, "PASS"),
			res.Summary.FilesScanned,
			waivedNote,
		)
		return err
	}

	var b strings.Builder
	for _, f := range res.Findings {
		sevLabel := strings.ToUpper(string(f.Severity))
		sevColor := ansiRed + ansiBold
		if f.Severity == analyzer.SeverityWarning {
			sevColor = ansiYellow + ansiBold
		}
		fmt.Fprintf(&b, "%s %s  %s\n",
			paint(sevColor, fmt.Sprintf("%-7s", sevLabel)),
			paint(ansiCyan+ansiBold, f.RuleID),
			paint(ansiBold, fmt.Sprintf("%s:%d", f.File, f.Line)),
		)
		fmt.Fprintf(&b, "        %s\n", f.Message)
		if f.Snippet != "" {
			fmt.Fprintf(&b, "        %s %s\n", paint(ansiDim, "|"), f.Snippet)
		}
		if f.FixHint != "" {
			fmt.Fprintf(&b, "        %s %s\n", paint(ansiDim, "fix:"), f.FixHint)
		}
		b.WriteByte('\n')
	}

	waivedNote := ""
	if res.Summary.Waived > 0 {
		waivedNote = fmt.Sprintf(", %d waived", res.Summary.Waived)
	}
	header := paint(ansiRed+ansiBold, "FAIL")
	if res.Summary.Errors == 0 {
		header = paint(ansiYellow+ansiBold, "WARN")
	}
	fmt.Fprintf(&b, "%s Checked %d file(s): %d error(s), %d warning(s)%s.\n",
		header,
		res.Summary.FilesScanned,
		res.Summary.Errors,
		res.Summary.Warnings,
		waivedNote,
	)

	_, err := io.WriteString(w, b.String())
	return err
}

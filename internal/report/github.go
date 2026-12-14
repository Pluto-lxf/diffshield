package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

// WriteGitHubAnnotations emits GitHub Actions workflow commands (`::error` / `::warning`)
// so violations appear directly inline on Pull Request diffs.
func WriteGitHubAnnotations(w io.Writer, res analyzer.Result) error {
	for _, f := range res.Findings {
		cmd := "error"
		if f.Severity == analyzer.SeverityWarning {
			cmd = "warning"
		}
		line := f.Line
		if line < 1 {
			line = 1
		}
		title := escapeGitHubProperty(fmt.Sprintf("diffshield [%s] %s", f.RuleID, f.Title))
		file := escapeGitHubProperty(f.File)
		msg := f.Message
		if f.FixHint != "" {
			msg += " Fix: " + f.FixHint
		}
		msg = escapeGitHubData(msg)
		if _, err := fmt.Fprintf(w, "::%s file=%s,line=%d,title=%s::%s\n", cmd, file, line, title, msg); err != nil {
			return err
		}
	}
	return nil
}

func escapeGitHubData(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "\r", "%0D")
	s = strings.ReplaceAll(s, "\n", "%0A")
	return s
}

func escapeGitHubProperty(s string) string {
	s = escapeGitHubData(s)
	s = strings.ReplaceAll(s, ":", "%3A")
	s = strings.ReplaceAll(s, ",", "%2C")
	return s
}

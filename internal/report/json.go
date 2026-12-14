package report

import (
	"encoding/json"
	"io"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

// WriteJSON encodes the full analysis result as pretty-printed JSON.
func WriteJSON(w io.Writer, res analyzer.Result) error {
	if res.Findings == nil {
		res.Findings = []analyzer.Finding{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

package report

import (
	"encoding/json"
	"io"
	"sort"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	ShortDescription sarifMessage     `json:"shortDescription"`
	FullDescription  *sarifMessage    `json:"fullDescription,omitempty"`
	Help             *sarifMessage    `json:"help,omitempty"`
	DefaultConfig    *sarifRuleConfig `json:"defaultConfiguration,omitempty"`
}

type sarifRuleConfig struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           sarifRegion           `json:"region"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}

// WriteSARIF outputs findings in SARIF v2.1.0 format compatible with GitHub Code Scanning.
func WriteSARIF(w io.Writer, res analyzer.Result, version string) error {
	if version == "" {
		version = "dev"
	}
	ruleIdx := analyzer.RuleIndex()
	seenRules := make(map[string]sarifRule)

	results := make([]sarifResult, 0, len(res.Findings))
	for _, f := range res.Findings {
		level := "error"
		if f.Severity == analyzer.SeverityWarning {
			level = "warning"
		}
		line := f.Line
		if line < 1 {
			line = 1
		}
		results = append(results, sarifResult{
			RuleID:  f.RuleID,
			Level:   level,
			Message: sarifMessage{Text: f.Message},
			Locations: []sarifLocation{
				{
					PhysicalLocation: sarifPhysicalLocation{
						ArtifactLocation: sarifArtifactLocation{URI: f.File},
						Region:           sarifRegion{StartLine: line},
					},
				},
			},
		})

		if _, exists := seenRules[f.RuleID]; !exists {
			if meta, ok := ruleIdx[f.RuleID]; ok {
				seenRules[f.RuleID] = sarifRule{
					ID:               meta.ID,
					Name:             meta.Title,
					ShortDescription: sarifMessage{Text: meta.Title},
					FullDescription:  &sarifMessage{Text: meta.Description},
					Help:             &sarifMessage{Text: meta.FixHint},
					DefaultConfig:    &sarifRuleConfig{Level: string(meta.DefaultSeverity)},
				}
			} else {
				seenRules[f.RuleID] = sarifRule{
					ID:               f.RuleID,
					Name:             f.Title,
					ShortDescription: sarifMessage{Text: f.Title},
					Help:             &sarifMessage{Text: f.FixHint},
					DefaultConfig:    &sarifRuleConfig{Level: level},
				}
			}
		}
	}

	rules := make([]sarifRule, 0, len(seenRules))
	for _, r := range seenRules {
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })

	doc := sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{
			{
				Tool: sarifTool{
					Driver: sarifDriver{
						Name:           "diffshield",
						Version:        version,
						InformationURI: "https://github.com/Pluto-lxf/diffshield",
						Rules:          rules,
					},
				},
				Results: results,
			},
		},
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

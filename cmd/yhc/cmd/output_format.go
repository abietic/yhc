package cmd

import "strings"

type outputFormat string

const (
	outputFormatText  outputFormat = "text"
	outputFormatJSON  outputFormat = "json"
	outputFormatJSONL outputFormat = "jsonl"
)

func parseOutputFormat(value string) (outputFormat, error) {
	switch outputFormat(strings.ToLower(strings.TrimSpace(value))) {
	case outputFormatText:
		return outputFormatText, nil
	case outputFormatJSON:
		return outputFormatJSON, nil
	case outputFormatJSONL:
		return outputFormatJSONL, nil
	default:
		return "", usageErrorf("unsupported output format %q (expected text, json, or jsonl)", value)
	}
}

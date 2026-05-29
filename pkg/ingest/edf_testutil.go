package ingest

import "strconv"
import "strings"

// parseEDFString trims an EDF ASCII field (tests / legacy helpers).
func parseEDFString(data []byte) string {
	return strings.TrimSpace(string(data))
}

// parseEDFInt parses an EDF 8-char integer field.
func parseEDFInt(data []byte) int {
	v, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return v
}

package secretref

import (
	"sort"
	"strings"
)

// Redacted is what a secret value becomes in any output Launchbay emits.
const Redacted = "***"

// Masker hides known secret values in text. Whoever holds plaintext is
// responsible for masking it: the satellite for the output it streams from a
// container, the worker for a step it ran itself. Masking is by exact match,
// which is what every CI system does and is imperfect for a value a process
// transforms before printing; see adr/secrets/satellite-side-resolution.md.
type Masker struct {
	values []string // distinct, non-empty, longest first
}

// NewMasker prepares to hide the given values. Longer values are replaced
// first, so a value that contains another does not leave its tail behind.
func NewMasker(values []string) *Masker {
	seen := map[string]bool{}
	var distinct []string
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		distinct = append(distinct, value)
	}
	sort.Slice(distinct, func(i, j int) bool { return len(distinct[i]) > len(distinct[j]) })
	return &Masker{values: distinct}
}

// Mask replaces every occurrence of every value in s.
func (m *Masker) Mask(s string) string {
	for _, value := range m.values {
		s = strings.ReplaceAll(s, value, Redacted)
	}
	return s
}

// MaskLines masks each line, returning a new slice.
func (m *Masker) MaskLines(lines []string) []string {
	if lines == nil {
		return nil
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = m.Mask(line)
	}
	return out
}

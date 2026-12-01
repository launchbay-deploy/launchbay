// Package logchunk is the format of a deploy's log as it is stored: the text
// of a chunk, which is what the deploy-log websocket streams, and the record
// of which step wrote which part of it.
//
// A chunk's text is one entry after another, each "[timestamp] line\n". An
// entry's line may itself hold newlines. Alongside the text, a chunk keeps
// step runs: consecutive byte ranges of the text and the step that wrote each.
// Runs are kept beside the text rather than inside it so that the text stays
// exactly what the websocket has always sent.
package logchunk

import (
	"fmt"
	"strings"
	"time"
)

// TimestampLayout is how an entry's timestamp is written. Second precision.
const TimestampLayout = "2006-01-02T15:04:05Z07:00"

// StepRun says that the next Bytes bytes of a chunk's text were written by the
// step with internal ID StepID, or by the deploy itself when StepID is nil.
type StepRun struct {
	StepID *int `json:"step_id,omitempty"`
	Bytes  int  `json:"bytes"`
}

// Entry is one buffered log line waiting to be written into a chunk.
type Entry struct {
	Time   time.Time
	StepID *int
	Line   string // Ends with a newline.
}

// Line is one line of a deploy's log as it is read back.
type Line struct {
	Time   time.Time
	StepID *int
	Text   string // Without the trailing newline.
}

// Format renders an entry the way it appears in a chunk's text.
func Format(e Entry) string {
	return fmt.Sprintf("[%s] %s", e.Time.Format(TimestampLayout), e.Line)
}

// Builder accumulates entries into a chunk's text and its step runs.
type Builder struct {
	text strings.Builder
	runs []StepRun
}

// Len is the length of the text built so far.
func (b *Builder) Len() int { return b.text.Len() }

// Add appends an entry.
func (b *Builder) Add(e Entry) {
	formatted := Format(e)
	b.text.WriteString(formatted)
	if n := len(b.runs); n > 0 && sameStep(b.runs[n-1].StepID, e.StepID) {
		b.runs[n-1].Bytes += len(formatted)
		return
	}
	b.runs = append(b.runs, StepRun{StepID: e.StepID, Bytes: len(formatted)})
}

// Text is the chunk's text.
func (b *Builder) Text() string { return b.text.String() }

// Runs are the chunk's step runs.
func (b *Builder) Runs() []StepRun { return b.runs }

// Reset empties the builder.
func (b *Builder) Reset() {
	b.text.Reset()
	b.runs = nil
}

// Parse splits a chunk's text into lines, each attributed to the step whose
// run it falls in. Text not covered by any run, which is all of it for chunks
// written before runs were recorded, belongs to the deploy.
//
// Every physical line becomes a Line. One that does not start with a
// timestamp is the continuation of an entry that held a newline, and takes
// the timestamp of the line before it.
func Parse(text string, runs []StepRun) []Line {
	var lines []Line
	var last time.Time
	offset := 0

	parseSegment := func(segment string, stepID *int) {
		for segment != "" {
			physical, rest, found := strings.Cut(segment, "\n")
			segment = rest
			if !found && physical == "" {
				break
			}
			ts, body, ok := splitTimestamp(physical)
			if ok {
				last = ts
			} else {
				body = physical
			}
			lines = append(lines, Line{Time: last, StepID: stepID, Text: body})
		}
	}

	for _, run := range runs {
		if run.Bytes <= 0 || offset >= len(text) {
			continue
		}
		end := min(offset+run.Bytes, len(text))
		parseSegment(text[offset:end], run.StepID)
		offset = end
	}
	if offset < len(text) {
		parseSegment(text[offset:], nil)
	}
	return lines
}

// splitTimestamp separates "[timestamp] body" into its parts.
func splitTimestamp(physical string) (time.Time, string, bool) {
	if !strings.HasPrefix(physical, "[") {
		return time.Time{}, "", false
	}
	closing := strings.Index(physical, "] ")
	if closing < 0 || closing > 40 {
		return time.Time{}, "", false
	}
	ts, err := time.Parse(time.RFC3339, physical[1:closing])
	if err != nil {
		return time.Time{}, "", false
	}
	return ts, physical[closing+2:], true
}

func sameStep(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

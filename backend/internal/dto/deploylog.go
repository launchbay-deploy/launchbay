package dto

import (
	"time"

	"github.com/google/uuid"
)

// DeployLogDetailResponseModel is a deploy's log output, or the end of it.
type DeployLogDetailResponseModel struct {
	Lines     []DeployLogLineResponseModel `json:"lines" doc:"Log lines, oldest first"`
	Truncated bool                         `json:"truncated" doc:"True when earlier lines were left out to keep to the requested tail"`
}

// DeployLogLineResponseModel is one line of a deploy's log.
type DeployLogLineResponseModel struct {
	Timestamp time.Time  `json:"timestamp" doc:"When the line was written, to the second"`
	StepID    *uuid.UUID `json:"step_id,omitempty" doc:"The step that wrote the line; absent for output that belongs to the deploy itself"`
	Line      string     `json:"line" doc:"The line's text, without a trailing newline"`
}

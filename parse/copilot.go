package parse

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// CopilotAdapter parses GitHub Copilot CLI `--output-format json` lines.
type CopilotAdapter struct{}

type copilotEnvelope struct {
	Type      string          `json:"type"`
	Timestamp json.RawMessage `json:"timestamp"`
	Injected  json.RawMessage `json:"_ts"`
	Data      json.RawMessage `json:"data"`
	ExitCode  *int            `json:"exitCode"`
}

type copilotData struct {
	Content      string          `json:"content"`
	DeltaContent string          `json:"deltaContent"`
	ToolName     string          `json:"toolName"`
	Arguments    json.RawMessage `json:"arguments"`
	Success      *bool           `json:"success"`
	Error        json.RawMessage `json:"error"`
	Message      string          `json:"message"`
	Reason       string          `json:"reason"`
	Shell        *struct {
		ExitCode *int `json:"exitCode"`
	} `json:"shellExecution"`
}

func (CopilotAdapter) Parse(line []byte) ([]CanonicalEvent, error) {
	var envelope copilotEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		return nil, err
	}
	ts := parseTimestamp(parseTimestampField(envelope.Injected), parseTimestampField(envelope.Timestamp))

	if envelope.Type == "result" {
		return parseCopilotResult(envelope.ExitCode, ts), nil
	}

	var data copilotData
	if len(envelope.Data) > 0 {
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			return nil, nil
		}
	}

	event := func(kind EventType, message string) []CanonicalEvent {
		return []CanonicalEvent{{Type: kind, Message: message, Timestamp: ts}}
	}

	switch envelope.Type {
	case "session.start":
		return event(EventInit, "copilot session started"), nil
	case "assistant.message":
		// Tool requests on this event are reported via tool.execution_start.
		if text := strings.TrimSpace(data.Content); text != "" {
			return event(EventAction, "text:"+text), nil
		}
		return nil, nil
	case "assistant.message_delta":
		if data.DeltaContent == "" {
			return nil, nil
		}
		return event(EventDelta, data.DeltaContent), nil
	case "tool.execution_start":
		return event(EventAction, summarizeCopilotTool(data.ToolName, data.Arguments)), nil
	case "tool.execution_complete":
		if data.Success != nil && !*data.Success {
			msg := extractFlexibleMessage(data.Error)
			if msg == "" {
				msg = "tool failed"
			}
			return event(EventError, msg), nil
		}
		if data.Shell != nil && data.Shell.ExitCode != nil && *data.Shell.ExitCode != 0 {
			return event(EventError, fmt.Sprintf("command exited with code %d", *data.Shell.ExitCode)), nil
		}
		return nil, nil
	case "session.error":
		msg := strings.TrimSpace(data.Message)
		if msg == "" {
			msg = "copilot error"
		}
		return event(EventError, msg), nil
	case "abort":
		msg := "text:turn aborted"
		if reason := strings.TrimSpace(data.Reason); reason != "" {
			msg += " (" + reason + ")"
		}
		return event(EventAction, msg), nil
	case "session.compaction_complete":
		return event(EventAction, "text:context compacted"), nil
	default:
		return nil, nil
	}
}

func parseCopilotResult(exitCode *int, ts time.Time) []CanonicalEvent {
	if exitCode != nil && *exitCode != 0 {
		return []CanonicalEvent{{
			Type:      EventError,
			Message:   fmt.Sprintf("copilot exited with code %d", *exitCode),
			Timestamp: ts,
		}}
	}
	return []CanonicalEvent{{
		Type:      EventResult,
		Message:   "turn complete",
		Timestamp: ts,
	}}
}

func summarizeCopilotTool(name string, args json.RawMessage) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "tool"
	}
	if command := normalizeShellCommand(extractStringField(args, "command")); command != "" {
		return "$ " + command
	}
	for _, key := range []string{"path", "file_path", "pattern", "skill"} {
		if value := extractStringField(args, key); value != "" {
			return name + " " + value
		}
	}
	return name
}

// isCopilotLine reports whether a line uses Copilot's envelope: either the
// terminal `result` line (which carries exitCode) or a namespaced event type
// with a top-level `data` object.
func isCopilotLine(line []byte, lineType string) bool {
	var probe struct {
		Data     json.RawMessage `json:"data"`
		ExitCode json.RawMessage `json:"exitCode"`
	}
	if err := json.Unmarshal(line, &probe); err != nil {
		return false
	}
	if lineType == "result" {
		return len(probe.ExitCode) > 0
	}
	if !strings.Contains(lineType, ".") && lineType != "abort" {
		return false
	}
	trimmed := strings.TrimSpace(string(probe.Data))
	return strings.HasPrefix(trimmed, "{")
}

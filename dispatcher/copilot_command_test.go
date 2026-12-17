package dispatcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuildCmdCopilotUsesConfiguredBinaryAndNonInteractiveFlags(t *testing.T) {
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "copilot")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	d := NewProcessDispatcher(ProcessDispatcherConfig{
		ProviderConfigs: ProviderConfigs{
			Copilot: ProviderConfig{Path: binDir, Args: []string{"--max-ai-credits", "5"}},
		},
	})
	cmd, err := d.buildCmd(DispatchRequest{
		Provider:       "copilot",
		Model:          "gpt-5",
		ReasoningLevel: "high",
	}, "ignored system prompt")
	if err != nil {
		t.Fatalf("build cmd: %v", err)
	}

	want := []string{
		binary,
		"--output-format", "json",
		"--allow-all",
		"--no-ask-user",
		"--no-auto-update",
		"--model", "gpt-5",
		"--reasoning-effort", "high",
		"--max-ai-credits", "5",
	}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("args mismatch\ngot:  %q\nwant: %q", cmd.Args, want)
	}
}

func TestComposePromptsCopilotInlinesPreambleButNotSkill(t *testing.T) {
	system, final := composePrompts("copilot", "do the task", "PREAMBLE", "SKILL BODY")
	if system != "" {
		t.Fatalf("copilot has no system prompt flag; got %q", system)
	}
	if final != "do the task\n\n---\n\nPREAMBLE" {
		t.Fatalf("final prompt should be request plus preamble only: %q", final)
	}
	if strings.Contains(final, "SKILL BODY") {
		t.Fatalf("skill bundle must not be injected for copilot: %q", final)
	}
}

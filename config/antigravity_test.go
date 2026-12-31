package config

import (
	"testing"
)

func TestParseAntigravityProvider(t *testing.T) {
	config, err := Parse([]byte(`
[routing.defaults]
provider = "antigravity"
model = "gemini-2.5-pro"

[agents.antigravity]
args = ["--sandbox"]
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if config.Routing.Defaults.Provider != "antigravity" {
		t.Fatalf("routing.defaults.provider = %q, want antigravity", config.Routing.Defaults.Provider)
	}
	if config.Routing.Defaults.Model != "gemini-2.5-pro" {
		t.Fatalf("routing.defaults.model = %q, want gemini-2.5-pro", config.Routing.Defaults.Model)
	}
	if len(config.Agents.Antigravity.Args) != 1 || config.Agents.Antigravity.Args[0] != "--sandbox" {
		t.Fatalf("agents.antigravity.args = %v, want [--sandbox]", config.Agents.Antigravity.Args)
	}

	result := Validate(config)
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == DiagnosticCodeProviderUnknown {
			t.Fatalf("antigravity provider rejected: %s", diagnostic.Message)
		}
	}
	if !result.CanSpawn() {
		t.Fatalf("antigravity config cannot spawn: %#v", result.Fatals())
	}
}

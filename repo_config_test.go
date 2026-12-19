package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/BurntSushi/toml"
)

// Committed agent config must not auto-approve commands or run hooks for
// every developer who trusts this folder.

func TestCodexProjectConfigNeverAutoApproves(t *testing.T) {
	var cfg map[string]any
	if _, err := toml.DecodeFile(".codex/config.toml", &cfg); err != nil {
		t.Fatalf("decode .codex/config.toml: %v", err)
	}
	if path := findTOMLValue(cfg, "approval_policy", "never", ""); path != "" {
		t.Fatalf(`.codex/config.toml sets %s = "never", which auto-approves every command; `+
			`use "on-request" and pass -a never on unattended codex exec runs`, path)
	}
}

// findTOMLValue walks decoded TOML and returns the dotted path of the first
// key equal to name whose value equals want, or "" when there is none.
func findTOMLValue(node map[string]any, name, want, prefix string) string {
	for key, value := range node {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		switch v := value.(type) {
		case map[string]any:
			if found := findTOMLValue(v, name, want, path); found != "" {
				return found
			}
		case []map[string]any:
			for _, item := range v {
				if found := findTOMLValue(item, name, want, path); found != "" {
					return found
				}
			}
		default:
			if key == name && v == want {
				return path
			}
		}
	}
	return ""
}

// claudeOmarchySkillNames are the omarchy skills installed as global links.
// Claude Code matches Skill(name) rules exactly; Skill(omarchy-*) matches nothing.
var claudeOmarchySkillNames = []string{
	"omarchy",
	"omarchy-contribute",
	"omarchy-diagnose-crash",
	"omarchy-make-app",
	"omarchy-make-game",
	"omarchy-make-plugin",
	"omarchy-make-theme",
}

func TestClaudeProjectSettingsHaveNoCommittedHooks(t *testing.T) {
	raw, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("parse .claude/settings.json: %v", err)
	}
	if _, ok := settings["hooks"]; ok {
		t.Fatal(`.claude/settings.json defines "hooks"; project hooks run for every developer who trusts this folder. ` +
			`Document optional local hooks in README.md instead`)
	}
}

func TestClaudeProjectSettingsDenyOmarchySkills(t *testing.T) {
	raw, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("parse .claude/settings.json: %v", err)
	}
	denied := make(map[string]bool, len(settings.Permissions.Deny))
	for _, rule := range settings.Permissions.Deny {
		denied[rule] = true
	}
	for _, name := range claudeOmarchySkillNames {
		for _, rule := range []string{"Skill(" + name + ")", "Skill(" + name + " *)"} {
			if !denied[rule] {
				t.Errorf("permissions.deny is missing %q", rule)
			}
		}
	}
}

// claudeSecretFileDenyRules keep Claude Code from reading credential files.
// Read(**/...) is anchored at the working directory. Read(//**/...) is anchored
// at the filesystem root, which is the only form that reaches ~/.ssh and ~/.aws.
var claudeSecretFileDenyRules = []string{
	"Read(**/.env)",
	"Read(**/.env.*)",
	"Read(**/*.pem)",
	"Read(**/*.key)",
	"Read(**/*.p12)",
	"Read(**/*.pfx)",
	"Read(**/*.jks)",
	"Read(//**/.aws/credentials)",
	"Read(//**/.aws/config)",
	"Read(//**/.config/gcloud/**)",
	"Read(//**/application_default_credentials.json)",
	"Read(//**/.azure/**)",
	"Read(//**/.ssh/**)",
}

func TestClaudeProjectSettingsDenySecretFiles(t *testing.T) {
	raw, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("parse .claude/settings.json: %v", err)
	}
	denied := make(map[string]bool, len(settings.Permissions.Deny))
	for _, rule := range settings.Permissions.Deny {
		denied[rule] = true
	}
	for _, rule := range claudeSecretFileDenyRules {
		if !denied[rule] {
			t.Errorf("permissions.deny is missing %q, so Claude Code can read the secret files it guards", rule)
		}
	}
}

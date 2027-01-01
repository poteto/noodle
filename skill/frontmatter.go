package skill

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Frontmatter is the parsed YAML header from a SKILL.md file.
type Frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Model       string `yaml:"model,omitempty"`
	Schedule    string `yaml:"schedule,omitempty"`
}

// IsTaskType returns true if this skill has schedule frontmatter.
func (f Frontmatter) IsTaskType() bool { return f.Schedule != "" }

var frontmatterSep = []byte("---")

// ParseFrontmatter extracts YAML frontmatter from markdown content.
// Returns parsed metadata, the body (content after closing ---), and any error.
// If no frontmatter is found, returns zero Frontmatter and full content as body.
func ParseFrontmatter(content []byte) (Frontmatter, []byte, error) {
	trimmed := bytes.TrimLeft(content, " \t\r\n")
	if !bytes.HasPrefix(trimmed, frontmatterSep) {
		return Frontmatter{}, content, nil
	}

	// Find closing ---
	afterOpen := trimmed[len(frontmatterSep):]
	// Skip the rest of the opening --- line
	if idx := bytes.IndexByte(afterOpen, '\n'); idx >= 0 {
		afterOpen = afterOpen[idx+1:]
	} else {
		// Only --- with nothing after it
		return Frontmatter{}, content, nil
	}

	// A closing fence must occupy its own unindented line. Inline or
	// indented --- may be part of a YAML value.
	closeIdx := 0
	var body []byte
	for {
		line, rest, hasNewline := bytes.Cut(afterOpen[closeIdx:], []byte("\n"))
		if bytes.Equal(bytes.TrimRight(line, " \t\r"), frontmatterSep) {
			body = rest
			break
		}
		if !hasNewline {
			return Frontmatter{}, content, nil
		}
		closeIdx += len(line) + 1
	}

	yamlBlock := afterOpen[:closeIdx]

	var fm Frontmatter
	if err := yaml.Unmarshal(yamlBlock, &fm); err != nil {
		return Frontmatter{}, nil, fmt.Errorf("parse frontmatter: %w", err)
	}

	return fm, body, nil
}

// StripFrontmatter removes the YAML frontmatter block, returning only the body.
func StripFrontmatter(content []byte) []byte {
	_, body, err := ParseFrontmatter(content)
	if err != nil {
		return content
	}
	return body
}

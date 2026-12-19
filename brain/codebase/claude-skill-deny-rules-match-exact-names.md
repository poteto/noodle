# Claude Skill Deny Rules Match Exact Names

- `Skill(omarchy-*)` passes the settings schema but matches nothing. Verified with `claude -p`: the skill still launched ("Launching skill").
- Claude Code's documented forms are `Skill(name)` (exact) and `Skill(name *)` (prefix with arguments). Deny each name explicitly.
- `Skill(omarchy-contribute)` blocks with "Skill execution blocked by permission rules" and records a `permission_denials` entry.
- Global omarchy skill links are at `~/.agents/skills`, `~/.codex/skills`, and `~/.claude/skills`. The repo's `.claude/settings.json` denies the seven current names. Re-check when omarchy adds skills.

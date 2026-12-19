# Claude Skill Deny Rules Match Exact Names

- `Skill(omarchy-*)` passes the settings schema but matches nothing. Verified with `claude -p`: the skill still launched ("Launching skill").
- Claude Code's documented forms are `Skill(name)` (exact) and `Skill(name *)` (prefix with arguments). Deny both forms for each skill name.
- Both `Skill(omarchy-contribute)` and `Skill(omarchy-contribute *)` block `{"skill": "omarchy-contribute", "args": "..."}` with "Skill execution blocked by permission rules" and record a `permission_denials` entry in the installed Claude Code; keeping both forms covers versions that treat `Skill(name)` as no-argument only.
- Global omarchy skill links are at `~/.agents/skills`, `~/.codex/skills`, and `~/.claude/skills`. The repo's `.claude/settings.json` denies the seven current names (both exact and argument forms). Re-check when omarchy adds skills.

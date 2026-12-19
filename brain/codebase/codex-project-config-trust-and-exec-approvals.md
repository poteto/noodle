# Codex Project Config Trust and Exec Approvals

- `codex exec` ignores `.codex/config.toml` in untrusted projects and warns "Untrusted project-local configuration is disabled". Trusted projects load it. Verify with an isolated `CODEX_HOME` that trusts only the project.
- In Codex 0.179.0, project-local `[[skills.config]]` is ignored. Only the user layer disables skills by path, so there is no repo-local omarchy skill opt-out for Codex. `CLAUDE.md` carries the rule instead.
- `codex exec` cannot answer approval prompts. With `approval_policy = "on-request"` it rejects approval requests immediately and does not hang.
- Unattended runs pass `codex -a never exec ...`. The top-level `-a` flag works before `exec`. `--dangerously-bypass-approvals-and-sandbox` (used by the Go dispatcher) overrides approval and sandbox on its own.
- Project `[profiles.*]` tables are unsupported in project-local config and are ignored with a warning.

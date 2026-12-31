# Antigravity ACP Provider

Provider `"antigravity"` runs `agy acp --process-per-session` (Agent Client Protocol v1, JSON-RPC over stdio) — same agent backend as Antigravity CLI and IDE/app. Process runtime only; sprites dispatch fails explicitly.

Integration points: `dispatcher/acp_controller.go` owns both pipes (handshake `initialize` → `session/new`, `session/set_model`, `session/set_config_option` for thought level, permission requests auto-allowed, `session/update` → canonical events, `session/cancel` on interrupt, process terminated on `end_turn`). `processSession` drains ACP events instead of the stamp pipeline. Skills are inlined into the prompt (`composePrompts` antigravity case) because ACP `session/new` has no system-prompt channel; skill references share the 50KB inline budget with Codex.

Auth: cached `agy` credentials (`agy acp --login` once) or `GEMINI_API_KEY` (controller retries `authenticate` on `-32000`).

Windows test env caveat: much of the suite assumes Unix (`echo`/`sleep`/`sh` on PATH, LF fixtures, chmod semantics) and fails identically on a pristine checkout — compare against baseline before attributing failures to a change. Startup also appends `.worktrees/` to `.gitignore` on every boot under CRLF, dirtying the root checkout and blocking auto-merge.

See also [[codebase/provider-routing-must-fail-loudly]], [[codebase/claude-subprocess-spawn-patterns]], [[codebase/runtime-routing-owned-by-orders]]

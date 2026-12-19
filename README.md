# Noodle

Skill-based agent orchestration. Built in Go.

## Install

Give this to your agent:

```md
Install Noodle and set up this project. Follow the instructions at
https://raw.githubusercontent.com/poteto/noodle/main/INSTALL.md
```

Or follow the [getting started guide](https://noodle-run.github.io/noodle/getting-started) to set up manually.

## Docs

Full documentation lives at [noodle-run.github.io/noodle](https://noodle-run.github.io/noodle/).

## Contributing

```sh
pnpm build    # build
pnpm check    # lint + test + vet
```

### Optional local Claude Code hooks

This repo does not commit Claude Code hooks, so they don't run for everyone who trusts the folder. To enable the worktree guard, the `sleep` block, and brain index injection on your machine, run `pnpm build` (so `bin/noodle` exists) and create the gitignored `.claude/settings.local.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          { "type": "command", "command": "$CLAUDE_PROJECT_DIR/bin/noodle worktree hook" },
          { "type": "command", "command": "$CLAUDE_PROJECT_DIR/.agents/hooks/block-sleep.sh" }
        ]
      }
    ],
    "SessionStart": [
      {
        "matcher": "startup|resume",
        "hooks": [
          { "type": "command", "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/inject-brain.sh" }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "brain/",
        "hooks": [
          { "type": "command", "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/auto-index-brain.sh" }
        ]
      }
    ]
  }
}
```

`noodle worktree create` symlinks `.claude/settings.local.json` into new worktrees, so the same hooks apply there.

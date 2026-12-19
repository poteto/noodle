# Claude Secret-File Deny Rules Need the `//` Anchor

- `.claude/settings.json` `permissions.deny` holds 13 `Read(...)` rules for secret files: `.env`, `.env.*`, private keys and certs (`*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`), cloud credentials (AWS, gcloud, Azure, ADC), and `~/.ssh`.
- `Read(**/...)` is anchored at the working directory, so it reaches project files only.
- `Read(//**/...)` is anchored at the filesystem root. Use it for anything in the home directory (`.ssh`, `.aws`, `.config/gcloud`, `.azure`). A bare `**/` form would not reach `~/.ssh`.
- `repo_config_test.go` `TestClaudeProjectSettingsDenySecretFiles` fails when any of the 13 rules is missing. Keep the list in that test and the settings file in sync.
- `cfgaudit` (1.24.0) flags CFG041-CFG044 when these rules are absent. It is not installed on the dev machines, so the Go test is the regression guard.

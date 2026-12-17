package dispatcher

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	sprites "github.com/superfly/sprites-go"

	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/internal/shellx"
	"github.com/poteto/noodle/internal/stringx"
	"github.com/poteto/noodle/skill"
)

const spriteWorkDir = "/work/repo"

// SpritesDispatcherConfig configures a sprites dispatcher.
type SpritesDispatcherConfig struct {
	ProjectDir    string
	RuntimeDir    string
	NoodleBin     string
	SkillResolver skill.Resolver
	SpriteName    string
	Token         string
	GitToken      string // GitHub token for repo access on the sprite
	Sink          SessionEventSink
}

// SpritesDispatcher dispatches sessions on remote Sprites VMs via the sprites-go SDK.
type SpritesDispatcher struct {
	projectDir    string
	runtimeDir    string
	noodleBin     string
	skillResolver skill.Resolver
	spriteName    string
	token         string
	gitToken      string
	sink          SessionEventSink

	// newSprite creates a Sprite handle. Injected for testing.
	newSprite func(name string) spriteHandle
}

// spriteHandle is the subset of sprites.Sprite we use, for testability.
type spriteHandle interface {
	CommandContext(ctx context.Context, name string, args ...string) *sprites.Cmd
}

// NewSpritesDispatcher constructs a sprites dispatcher.
func NewSpritesDispatcher(config SpritesDispatcherConfig) *SpritesDispatcher {
	client := sprites.New(config.Token)
	return &SpritesDispatcher{
		projectDir:    strings.TrimSpace(config.ProjectDir),
		runtimeDir:    strings.TrimSpace(config.RuntimeDir),
		noodleBin:     strings.TrimSpace(config.NoodleBin),
		skillResolver: config.SkillResolver,
		spriteName:    strings.TrimSpace(config.SpriteName),
		token:         config.Token,
		gitToken:      config.GitToken,
		sink:          config.Sink,
		newSprite: func(name string) spriteHandle {
			return client.Sprite(name)
		},
	}
}

func (d *SpritesDispatcher) Dispatch(ctx context.Context, req DispatchRequest) (Session, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	reqRuntime := NormalizeRuntime(req.Runtime)
	if reqRuntime != "sprites" {
		return nil, fmt.Errorf("runtime %q not supported by sprites dispatcher", reqRuntime)
	}
	req.Runtime = reqRuntime

	if d.runtimeDir == "" {
		return nil, fmt.Errorf("runtime directory not set")
	}
	if d.spriteName == "" {
		return nil, fmt.Errorf("sprite name not set")
	}

	sessionID, err := generateSessionID(req.Name)
	if err != nil {
		return nil, fmt.Errorf("generate session ID: %w", err)
	}
	sessionDir, _, stampedPath, canonicalPath, _ := sessionPaths(d.runtimeDir, sessionID)

	eventWriter, skillBundle, systemPrompt, inputFile, err := d.prepareSpriteSessionDir(sessionID, sessionDir, req)
	if err != nil {
		return nil, err
	}

	sprite := d.newSprite(d.spriteName)
	cmd, stdout, remoteURL, err := d.startSpriteAgent(ctx, sprite, req, systemPrompt, inputFile)
	if err != nil {
		return nil, err
	}

	if err := writeDispatchMetadata(d.runtimeDir, sessionID, req, nowUTC()); err != nil {
		_ = cmd.Signal("SIGKILL")
		return nil, fmt.Errorf("write spawn metadata: %w", err)
	}

	session := newSpritesSession(spritesSessionConfig{
		id:            sessionID,
		sprite:        sprite,
		spriteName:    d.spriteName,
		cmd:           cmd,
		stdout:        stdout,
		runtimeDir:    d.runtimeDir,
		stampedPath:   stampedPath,
		canonicalPath: canonicalPath,
		eventWriter:   eventWriter,
		prompt:        req.Prompt,
		warnings:      skillBundle.Warnings,
		remoteURL:     remoteURL,
		sink:          d.sink,
	})
	session.start(ctx)
	return session, nil
}

// startSpriteAgent prepares the remote repository, uploads the prompt file,
// and starts the agent command on the sprite. Returns the running command,
// its stdout pipe, and the remote URL for later sync.
func (d *SpritesDispatcher) startSpriteAgent(
	ctx context.Context, sprite spriteHandle, req DispatchRequest, systemPrompt, inputFile string,
) (*sprites.Cmd, io.ReadCloser, string, error) {
	remoteURL, err := d.prepareRemoteRepo(ctx, sprite, req)
	if err != nil {
		return nil, nil, "", err
	}
	if err := d.uploadPromptFile(ctx, sprite, inputFile); err != nil {
		return nil, nil, "", err
	}
	cmd, stdout, err := d.buildSpriteCommand(ctx, sprite, req, systemPrompt)
	if err != nil {
		return nil, nil, "", err
	}
	return cmd, stdout, remoteURL, nil
}

// prepareSpriteSessionDir creates the session directory, resolves skills,
// composes prompts, and writes prompt files for a sprites dispatch.
func (d *SpritesDispatcher) prepareSpriteSessionDir(
	sessionID, sessionDir string, req DispatchRequest,
) (*event.EventWriter, loadedSkill, string, string, error) {
	promptPath := filepath.Join(sessionDir, "prompt.txt")

	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create session directory: %w", err)
	}
	eventWriter, err := event.NewEventWriter(d.runtimeDir, sessionID)
	if err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create event writer: %w", err)
	}

	skillBundle, err := resolveSkillBundle(d.skillResolver, req)
	if err != nil {
		return nil, loadedSkill{}, "", "", err
	}

	preamble := buildSessionPreamble()
	systemPrompt, composedPrompt := composePrompts(req.Provider, req.Prompt, preamble, skillBundle.SystemPrompt)

	inputFile, err := writePromptFiles(sessionDir, promptPath, req.Prompt, composedPrompt)
	if err != nil {
		return nil, loadedSkill{}, "", "", err
	}
	return eventWriter, skillBundle, systemPrompt, inputFile, nil
}

// prepareRemoteRepo pushes the worktree branch to GitHub and clones it on the
// sprite. Returns the remote URL for later sync operations.
func (d *SpritesDispatcher) prepareRemoteRepo(ctx context.Context, sprite spriteHandle, req DispatchRequest) (string, error) {
	remoteURL := gitRemoteURL(req.WorktreePath)
	if remoteURL == "" {
		return "", fmt.Errorf("git remote URL not found for %s", req.WorktreePath)
	}
	branch := gitCurrentBranch(req.WorktreePath)
	if branch == "" {
		return "", fmt.Errorf("git branch not found for %s", req.WorktreePath)
	}
	if err := pushWorktreeBranch(ctx, req.WorktreePath, branch); err != nil {
		return "", fmt.Errorf("push worktree branch: %w", err)
	}
	cloneURL := remoteURL
	if d.gitToken != "" {
		cloneURL = authenticatedRemoteURL(remoteURL, d.gitToken)
	}
	if err := cloneOnSprite(ctx, sprite, cloneURL, branch); err != nil {
		msg := err.Error()
		if d.gitToken != "" {
			msg = strings.ReplaceAll(msg, d.gitToken, "REDACTED")
		}
		return "", fmt.Errorf("clone on sprite: %s", msg)
	}
	return remoteURL, nil
}

// uploadPromptFile uploads the composed prompt file to the sprite.
func (d *SpritesDispatcher) uploadPromptFile(ctx context.Context, sprite spriteHandle, localPath string) error {
	if err := uploadFileToSprite(ctx, sprite, localPath, "/work/prompt.txt"); err != nil {
		return fmt.Errorf("upload prompt to sprite: %w", err)
	}
	return nil
}

// buildSpriteCommand assembles the provider command, quotes it for shell
// execution, and starts the agent process on the sprite. Returns the running
// command and its stdout pipe.
func (d *SpritesDispatcher) buildSpriteCommand(
	ctx context.Context, sprite spriteHandle, req DispatchRequest, systemPrompt string,
) (*sprites.Cmd, io.ReadCloser, error) {
	var agentArgs []string
	switch stringx.Normalize(req.Provider) {
	case "codex":
		agentArgs = buildSpriteCodexArgs(req)
	case "copilot":
		agentArgs = buildSpriteCopilotArgs(req)
	default:
		agentArgs = buildSpriteClaudeArgs(req, systemPrompt)
	}

	quotedArgs := make([]string, len(agentArgs))
	for i, arg := range agentArgs {
		quotedArgs[i] = shellx.Quote(arg)
	}
	shellCmd := fmt.Sprintf("cat /work/prompt.txt | %s", strings.Join(quotedArgs, " "))

	var cmd *sprites.Cmd
	var stdout io.ReadCloser
	if err := recoverSpritePool(func() error {
		cmd = sprite.CommandContext(ctx, "sh", "-c", shellCmd)
		cmd.Dir = spriteWorkDir
		var pipeErr error
		stdout, pipeErr = cmd.StdoutPipe()
		if pipeErr != nil {
			return fmt.Errorf("stdout pipe: %w", pipeErr)
		}
		return cmd.Start()
	}); err != nil {
		return nil, nil, fmt.Errorf("start agent on sprite: %w", err)
	}
	return cmd, stdout, nil
}

// gitCurrentBranch returns the current branch name for a git repo.
func gitCurrentBranch(repoPath string) string {
	cmd := exec.Command("git", "-C", repoPath, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// pushWorktreeBranch pushes the worktree's current branch to origin.
func pushWorktreeBranch(ctx context.Context, worktreePath, branch string) error {
	cmd := exec.CommandContext(ctx, "git", "-C", worktreePath, "push", "origin", "HEAD:refs/heads/"+branch, "--force")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// authenticatedRemoteURL rewrites a GitHub remote URL to include token auth.
// Handles both SSH (git@github.com:org/repo.git) and HTTPS formats.
// Fine-grained PATs (github_pat_*) use "oauth2" as the username;
// classic PATs and GitHub App installation tokens use "x-access-token".
func authenticatedRemoteURL(remoteURL, token string) string {
	user := "x-access-token"
	if strings.HasPrefix(token, "github_pat_") {
		user = "oauth2"
	}
	// git@github.com:org/repo.git → https://user:token@github.com/org/repo.git
	if strings.HasPrefix(remoteURL, "git@github.com:") {
		path := strings.TrimPrefix(remoteURL, "git@github.com:")
		return fmt.Sprintf("https://%s:%s@github.com/%s", user, token, path)
	}
	// https://github.com/org/repo.git → https://user:token@github.com/org/repo.git
	if strings.HasPrefix(remoteURL, "https://github.com/") {
		path := strings.TrimPrefix(remoteURL, "https://github.com/")
		return fmt.Sprintf("https://%s:%s@github.com/%s", user, token, path)
	}
	return remoteURL
}

// recoverSpritePool wraps fn with a panic recovery for a known sprites-go bug
// where controlPool.checkout panics with "slice bounds out of range" when
// removing stale connections during range iteration. After the panic the pool
// mutex is unlocked via defer, so a single retry with fresh commands succeeds.
func recoverSpritePool(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if msg := fmt.Sprint(r); strings.Contains(msg, "slice bounds out of range") {
				err = fn()
				return
			}
			panic(r)
		}
	}()
	return fn()
}

// cloneOnSprite clones a repo from a remote URL onto the sprite.
func cloneOnSprite(ctx context.Context, sprite spriteHandle, remoteURL, branch string) error {
	return recoverSpritePool(func() error {
		// Clean stale repo from previous runs.
		rmCmd := sprite.CommandContext(ctx, "rm", "-rf", spriteWorkDir)
		_ = rmCmd.Run()

		cloneCmd := sprite.CommandContext(ctx, "git", "clone", remoteURL, "--branch", branch, "--single-branch", "--quiet", spriteWorkDir)
		if out, err := cloneCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
		}
		return nil
	})
}

// uploadFileToSprite writes a local file to a path on the sprite using base64
// encoding to avoid stdin forwarding issues.
func uploadFileToSprite(ctx context.Context, sprite spriteHandle, localPath, remotePath string) error {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return fmt.Errorf("read local file: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	script := fmt.Sprintf("echo '%s' | base64 -d > %s", encoded, shellx.Quote(remotePath))
	return recoverSpritePool(func() error {
		cmd := sprite.CommandContext(ctx, "sh", "-c", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("write remote file: %s: %w", strings.TrimSpace(string(out)), err)
		}
		return nil
	})
}

func buildSpriteCodexArgs(req DispatchRequest) []string {
	return append([]string{"codex"}, codexBaseArgs(req)...)
}

func buildSpriteCopilotArgs(req DispatchRequest) []string {
	return append([]string{"copilot"}, copilotBaseArgs(req)...)
}

func buildSpriteClaudeArgs(req DispatchRequest, systemPrompt string) []string {
	return append([]string{"claude"}, claudeBaseArgs(req, systemPrompt)...)
}

// gitRemoteURL reads the origin remote URL from a git repo.
func gitRemoteURL(repoPath string) string {
	cmd := exec.Command("git", "-C", repoPath, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// pushChangesFromSprite commits and pushes any changes on the sprite to a noodle branch.
func pushChangesFromSprite(ctx context.Context, sprite spriteHandle, sessionID string) (result SyncResult, err error) {
	err = recoverSpritePool(func() error {
		branch := "noodle/" + sessionID

		// Commit all changes (if any).
		commitScript := fmt.Sprintf(
			"cd %s && git add -A && (git diff --cached --quiet || git commit -m %s)",
			shellx.Quote(spriteWorkDir),
			shellx.Quote("noodle: "+sessionID),
		)
		commitCmd := sprite.CommandContext(ctx, "sh", "-c", commitScript)
		_ = commitCmd.Run() // OK if nothing to commit.

		// Check if HEAD has moved beyond origin (any new commits from the agent).
		logCmd := sprite.CommandContext(ctx, "sh", "-c",
			fmt.Sprintf("cd %s && git log --oneline @{upstream}..HEAD 2>/dev/null | head -1", shellx.Quote(spriteWorkDir)))
		out, _ := logCmd.Output()
		if strings.TrimSpace(string(out)) == "" {
			result = SyncResult{Type: SyncResultTypeNone}
			return nil
		}

		// Push to remote branch.
		pushScript := fmt.Sprintf(
			"cd %s && git push origin HEAD:refs/heads/%s",
			shellx.Quote(spriteWorkDir),
			branch,
		)
		pushCmd := sprite.CommandContext(ctx, "sh", "-c", pushScript)
		if pushOut, pushErr := pushCmd.CombinedOutput(); pushErr != nil {
			return fmt.Errorf("push to %s: %s: %w", branch, strings.TrimSpace(string(pushOut)), pushErr)
		}

		result = SyncResult{Type: SyncResultTypeBranch, Branch: branch}
		return nil
	})
	return
}

// writeSyncResult updates spawn.json with the sync result after session completion.
func writeSyncResult(runtimeDir, sessionID string, result SyncResult) error {
	path := filepath.Join(runtimeDir, "sessions", sessionID, "spawn.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read spawn metadata: %w", err)
	}

	// Parse, add sync field, re-write.
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("parse spawn metadata: %w", err)
	}
	syncData, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode sync result: %w", err)
	}
	payload["sync"] = syncData

	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode spawn metadata: %w", err)
	}
	return os.WriteFile(path, encoded, 0o644)
}

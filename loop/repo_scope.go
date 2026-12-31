package loop

import (
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// Resolve the local origin lazily, once per proposal or dispatch plan. Local
// labels and bare issue numbers don't require a Git checkout.
type orderScope struct {
	projectDir string
	origin     string
	resolved   bool
}

func (l *Loop) orderScope() *orderScope {
	return &orderScope{projectDir: l.projectDir}
}

func (s *orderScope) check(id string) error {
	slug, number, ok := strings.Cut(strings.TrimSpace(id), "#")
	if !ok || !strings.Contains(slug, "/") {
		return nil
	}
	if !validRepoSlug(slug) || number == "" || strings.Trim(number, "0123456789") != "" {
		return fmt.Errorf("invalid repository-qualified order %q", id)
	}
	if !s.resolved {
		s.resolved = true
		// Read local config only. Remote URLs can contain credentials, so
		// never include them or Git's diagnostic output in a rejection.
		out, err := exec.Command("git", "-C", s.projectDir, "config", "--local", "--get-all", "remote.origin.url").Output()
		if err == nil {
			s.origin = originSlug(strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r"))
		}
	}
	if s.origin == "" {
		return fmt.Errorf("cannot verify repository for order %q against origin", id)
	}
	if !strings.EqualFold(slug, s.origin) {
		return fmt.Errorf("order %q does not match the project origin", id)
	}
	return nil
}

func validRepoSlug(slug string) bool {
	owner, repo, ok := strings.Cut(slug, "/")
	return ok && owner != "" && repo != "" && owner != "." && owner != ".." &&
		repo != "." && repo != ".." && !strings.Contains(repo, "/") &&
		!strings.ContainsAny(slug, "\\:?# \t\r\n")
}

func originSlug(remote string) string {
	if strings.ContainsAny(remote, "\r\n\t") {
		return ""
	}
	var path string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		switch u.Scheme {
		case "http", "https", "ssh", "git":
			path = strings.TrimPrefix(u.Path, "/")
		default:
			return ""
		}
	} else {
		// SCP-style SSH remote, e.g. git@github.com:owner/repo.git.
		host, repo, ok := strings.Cut(remote, ":")
		if !ok || len(host) < 2 || strings.ContainsAny(host, "/\\ ") {
			return ""
		}
		path = repo
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	if !validRepoSlug(path) {
		return ""
	}
	return path
}

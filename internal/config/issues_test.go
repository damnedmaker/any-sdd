package config_test

import (
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/config"
)

// An allowed repository that could never be written is a mistake to report, and
// the GitLab token must not go over cleartext.
func TestIssuesConfigRefused(t *testing.T) {
	for want, edit := range map[string]func(*config.Issues){
		"issues.github.token_file": func(c *config.Issues) { c.Repositories = []string{"github.com/o/r"} },
		"issues.gitlab.token_file": func(c *config.Issues) { c.Repositories = []string{"gitlab.com/g/p"} },
		"neither github.com nor":   func(c *config.Issues) { c.Repositories = []string{"example.com/o/r"} },
		"issues.gitlab.url":        func(c *config.Issues) { c.GitLab.URL = "http://gitlab.example.com" },
	} {
		c := config.Default()
		c.Issues.Tenants = []string{"default"}
		edit(&c.Issues)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

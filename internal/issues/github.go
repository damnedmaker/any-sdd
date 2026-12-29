package issues

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// GitHubAPI is the API of github.com.
const GitHubAPI = "https://api.github.com"

// GitHub labels issues on github.com.
type GitHub struct {
	API       string // base URL of the API, GitHubAPI
	TokenFile string
}

var githubIssue = regexp.MustCompile(`^/([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9_.-]+)/issues/([1-9][0-9]{0,8})/?$`)

// Host implements Site.
func (g *GitHub) Host() string { return "github.com" }

// Issue implements Site.
func (g *GitHub) Issue(path string) (string, int, bool) {
	m := githubIssue.FindStringSubmatch(path)
	if m == nil || m[2] == "." || m[2] == ".." {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[3])
	return m[1] + "/" + m[2], n, err == nil
}

// SetLabel implements Site. GitHub creates a label the repository does not have.
func (g *GitHub) SetLabel(ctx context.Context, repo string, number int, add string, remove []string) error {
	labels := g.API + "/repos/" + repo + "/issues/" + strconv.Itoa(number) + "/labels"
	for _, l := range remove {
		// 404 and 410: the label or the issue is already gone
		if err := send(ctx, g.TokenFile, http.MethodDelete, labels+"/"+url.PathEscape(l), nil, http.StatusNotFound, http.StatusGone); err != nil {
			return err
		}
	}
	if add == "" {
		return nil
	}
	return send(ctx, g.TokenFile, http.MethodPost, labels, map[string][]string{"labels": {add}})
}

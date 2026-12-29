package issues

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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
		// 410: the issue is gone
		err := send(ctx, g.TokenFile, http.MethodDelete, labels+"/"+url.PathEscape(l), nil, nil, http.StatusGone)
		var status *statusError
		if errors.As(err, &status) && status.code == http.StatusNotFound {
			err = g.gone(ctx, labels, l, err)
		}
		if err != nil {
			return err
		}
	}
	if add == "" {
		return nil
	}
	return send(ctx, g.TokenFile, http.MethodPost, labels, map[string][]string{"labels": {add}}, nil)
}

// gone turns the 404 of a removal into success when the list of the issue's
// labels can be read and does not have it: GitHub also answers 404 when the
// token may not write.
func (g *GitHub) gone(ctx context.Context, labels, label string, notFound error) error {
	var on []struct {
		Name string `json:"name"`
	}
	if err := send(ctx, g.TokenFile, http.MethodGet, labels+"?per_page=100", nil, &on, http.StatusGone); err != nil {
		return err
	}
	for _, l := range on {
		if strings.EqualFold(l.Name, label) {
			return notFound
		}
	}
	return nil
}

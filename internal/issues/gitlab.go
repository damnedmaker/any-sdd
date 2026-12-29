package issues

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// GitLab labels issues of one GitLab server.
type GitLab struct {
	URL       string // base URL of the server, without a path
	TokenFile string
}

var gitlabIssue = regexp.MustCompile(`^/([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+)/-/(?:issues|work_items)/([1-9][0-9]{0,8})/?$`)

// Host implements Site.
func (g *GitLab) Host() string {
	u, err := url.Parse(g.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Issue implements Site.
func (g *GitLab) Issue(path string) (string, int, bool) {
	m := gitlabIssue.FindStringSubmatch(path)
	if m == nil || slices.ContainsFunc(strings.Split(m[1], "/"), func(s string) bool { return s == "." || s == ".." }) {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	return m[1], n, err == nil
}

// SetLabel implements Site. GitLab creates a label the project does not have
// and takes both changes in one request.
func (g *GitLab) SetLabel(ctx context.Context, repo string, number int, add string, remove []string) error {
	u := strings.TrimRight(g.URL, "/") + "/api/v4/projects/" + url.PathEscape(repo) + "/issues/" + strconv.Itoa(number)
	body := map[string]string{}
	// removing a label that is not there is a success, so a 404 is a missing
	// issue or a missing right and never tolerated
	var gone []int
	if add != "" {
		body["add_labels"] = add
	} else {
		gone = []int{http.StatusGone} // deleted: nothing left to clear
	}
	if len(remove) > 0 {
		body["remove_labels"] = strings.Join(remove, ",")
	}
	return send(ctx, g.TokenFile, http.MethodPut, u, body, nil, gone...)
}

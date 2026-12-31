package web

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// registerGraph adds the deliverable graph and the history timeline.
func registerGraph(page pageRegistrar) {
	page("GET /specs/{spec}/graph", (*handler).graphPage)
	page("GET /specs/{spec}/graph/data", (*handler).graphData)
	page("GET /history", (*handler).historyPage)
}

func (h *handler) graphPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	spec := r.PathValue("spec")
	g, err := h.o.Service.Graph(r.Context(), p, spec)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "graph.html", map[string]any{
		"Title": spec + " graph", "Subject": p.Subject, "Spec": spec, "Graph": g, "Rows": nodeRows(g),
	})
	return nil
}

type nodeRow struct {
	sdd.Node
	URL string `json:"url"`
	// Badge is shown while the node is blocked.
	Badge badge `json:"-"`
}

func nodeRows(g sdd.Graph) []nodeRow {
	status := map[sdd.Ref]string{}
	for _, n := range g.Nodes {
		status[n.Ref] = n.Status
	}
	blockedBy := sdd.BlockedBy(g.Edges, status)
	rows := make([]nodeRow, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		r := nodeRow{Node: n, URL: nodeURL(g, n), Badge: badge{"blocked", "blocked", waitURL(g.Spec, blockedBy[n.Ref], nil)}}
		switch by := blockedBy[n.Ref]; {
		case len(by) > 0 && !n.Asks:
			r.Badge = badge{"after", after(by), refURL(by[0])}
		case r.Badge.Href == "":
			r.Badge.Href = specURL(g.Spec) + "/approvals" // an open question or to-do holds it
		}
		rows = append(rows, r)
	}
	return rows
}

type graphNode struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Slot      string   `json:"slot"`
	Class     string   `json:"class"` // the status; "blocked", "blocker" and "external" are added
	Kind      string   `json:"kind,omitempty"`
	Done      int      `json:"done"`
	Total     int      `json:"total"`
	Parent    bool     `json:"parent,omitempty"` // has part_of children (or is the spec)
	External  bool     `json:"external,omitempty"`
	BlockedBy []string `json:"blocked_by,omitempty"`
	After     bool     `json:"after,omitempty"` // only task order holds it
	URL       string   `json:"url"`
}

type graphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
	Open   bool   `json:"open,omitempty"` // depends_on whose target is not done yet
}

// nodeURL links a task to its page and a spec to its page (by S-<id> when it
// is another spec's node).
func nodeURL(g sdd.Graph, n sdd.Node) string {
	if n.Ref.Type == sdd.NodeTask {
		return taskURL(sdd.TaskID(n.Ref.ID))
	}
	if !n.External {
		return specURL(g.Spec)
	}
	return specURL(n.Ref.String())
}

type graphOut struct {
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

func buildGraph(g sdd.Graph) graphOut {
	status := map[sdd.Ref]string{}
	parent := map[sdd.Ref]bool{}
	for _, n := range g.Nodes {
		status[n.Ref] = n.Status
	}
	for _, e := range g.Edges {
		if e.Relation == sdd.RelPartOf {
			parent[e.To] = true
		}
	}
	blockedBy := sdd.BlockedBy(g.Edges, status)
	out := graphOut{Nodes: []graphNode{}, Edges: []graphEdge{}}
	for _, n := range g.Nodes {
		gn := graphNode{
			ID: n.Ref.String(), Label: n.Ref.String() + " " + n.Title, Title: n.Title, Status: n.Status, Class: n.Status,
			Kind: string(n.Kind), External: n.External, Done: n.Done, Total: n.Total, URL: nodeURL(g, n),
			Parent: parent[n.Ref] || (n.Ref.Type == sdd.NodeSpec && !n.External),
		}
		for _, b := range blockedBy[n.Ref] {
			gn.BlockedBy = append(gn.BlockedBy, b.String())
		}
		gn.Slot = n.Status
		if n.Kind == sdd.KindBlocker {
			gn.Slot = "blocker"
		}
		// held by task order alone is no block
		gn.After = len(blockedBy[n.Ref]) > 0 && !n.Asks
		if n.Blocked && !gn.After {
			gn.Class += " blocked"
		}
		if n.Kind == sdd.KindBlocker {
			gn.Class += " blocker"
		}
		if n.External {
			gn.Class += " external"
		}
		out.Nodes = append(out.Nodes, gn)
	}
	for _, e := range append(g.Edges, sdd.Contains(g)...) {
		out.Edges = append(out.Edges, graphEdge{
			ID: e.From.String() + ">" + string(e.Relation) + ">" + e.To.String(), Source: e.From.String(), Target: e.To.String(), Label: string(e.Relation),
			Open: e.Relation == sdd.RelDependsOn && !sdd.Satisfied(e.To.Type, status[e.To]),
		})
	}
	return out
}

func (h *handler) graphData(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	g, err := h.o.Service.Graph(r.Context(), p, r.PathValue("spec"))
	if err != nil {
		return err
	}
	out := buildGraph(g)
	t := h.linkTenant(r, p)
	for i := range out.Nodes {
		out.Nodes[i].URL = sdd.WithTenant(out.Nodes[i].URL, t)
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(out)
}

func (h *handler) historyPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := sdd.HistoryFilter{Spec: q.Get("spec"), Limit: 50}
	if v := q.Get("task"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return sdd.ErrInvalid
		}
		f.Task = sdd.TaskID(n)
	}
	if v := q.Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return sdd.ErrInvalid
		}
		f.After = n
	}
	evs, err := h.o.Service.History(r.Context(), p, f)
	if err != nil {
		return err
	}
	var next int64 // the "newer" link continues after the last event shown
	if len(evs) == f.Limit {
		next = evs[len(evs)-1].Seq
	}
	h.render(w, r, http.StatusOK, "history.html", map[string]any{
		"Title": "History", "Subject": p.Subject, "Events": evs, "Filter": f, "Next": next,
	})
	return nil
}

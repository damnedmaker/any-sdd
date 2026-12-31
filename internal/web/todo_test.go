package web_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/api"
	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// The sidebar counts open to-dos on every page.
func (*fakeService) ListTodos(context.Context, sdd.Principal, sdd.TodoFilter) ([]sdd.Todo, error) {
	return nil, nil
}

func (*boardService) ListTodos(context.Context, sdd.Principal, sdd.TodoFilter) ([]sdd.Todo, error) {
	return nil, nil
}

func (*docService) ListTodos(context.Context, sdd.Principal, sdd.TodoFilter) ([]sdd.Todo, error) {
	return nil, nil
}

func (*editService) ListTodos(context.Context, sdd.Principal, sdd.TodoFilter) ([]sdd.Todo, error) {
	return nil, nil
}

func (*taskEditService) ListTodos(context.Context, sdd.Principal, sdd.TodoFilter) ([]sdd.Todo, error) {
	return nil, nil
}

var person = sdd.Principal{Subject: "me", TenantID: "one", AllGroups: true}

// todoEngine has the specs alpha and bravo, in that board order, with one open
// to-do each, bravo's (T-2) added first; alpha's (T-3) has task T-1 waiting.
func todoEngine(t *testing.T) *engine.Engine {
	t.Helper()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "todo.db")}
	e, err := engine.New(t.Context(), &cfg, "")
	check(t, err)
	t.Cleanup(func() { _ = e.Close() })
	for _, name := range []string{"alpha", "bravo"} {
		_, err = e.CreateSpec(t.Context(), person, sdd.SpecInput{Name: name, Title: name})
		check(t, err)
	}
	task, err := e.CreateTask(t.Context(), person, sdd.TaskInput{Spec: "alpha", Title: "check"})
	check(t, err)
	_, err = e.AddTodo(t.Context(), person, "bravo", sdd.TodoInput{Title: "Second <b>thing</b>", Body: "later"})
	check(t, err)
	_, err = e.AddTodo(t.Context(), person, "alpha", sdd.TodoInput{Title: "First thing",
		Body:  "Run it, see [the docs](https://example.com/docs).\n\n```\nmake it\n```\n\n<script>alert(1)</script>",
		Tasks: []sdd.Ref{{Type: sdd.NodeTask, ID: int64(task.ID)}}})
	check(t, err)
	return e
}

func TestTodoPageListsOpenTodosWithAllThatIsNeededToAct(t *testing.T) {
	base := start(t, todoEngine(t), api.Local(person))
	resp, body := get(t, base+"/todo")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, "First thing", `<a href="https://example.com/docs">the docs</a>`, "<pre><code>make it", `<script src="/static/todo.js`,
		`<a href="/todo/T-3">First thing</a>`, `Spec <a href="/specs/alpha">alpha</a>`, `Waiting: <a href="/tasks/1">T-1</a>`,
		`action="/todo/3/done"`, `action="/todo/3/problem"`, "Second &lt;b&gt;thing&lt;/b&gt;", `<a href="/todo" class="on" aria-current="page"`)
	if strings.Contains(body, "<script>alert") {
		t.Error("raw HTML of the instructions is in the page")
	}
	if strings.Index(body, "First thing") > strings.Index(body, "Second &lt;b&gt;") {
		t.Error("not in the order of the specs")
	}
}

func TestTodoPageAndCountAreOfTheSelectedTenantOnly(t *testing.T) {
	other := person
	other.TenantID = "two"
	_, body := get(t, start(t, todoEngine(t), api.Local(other))+"/todo")
	wantAll(t, body, "Nothing for you to do.", ">User ToDo</a>")
	if strings.Contains(body, "First thing") {
		t.Error("a to-do of another tenant is shown")
	}
}

func TestMenuCountsOpenTodosOnEveryPage(t *testing.T) {
	e := todoEngine(t)
	base := start(t, e, api.Local(person))
	_, body := get(t, base+"/specs")
	wantAll(t, body, `aria-label="User ToDo, 2 open">User ToDo <span class="badge">2</span></a>`)
	_, err := e.TickTodo(t.Context(), person, 2, "")
	check(t, err)
	_, body = get(t, base+"/")
	wantAll(t, body, `aria-label="User ToDo, 1 open"`)
}

func TestDoneAndProblemRecordTheNoteAsThePerson(t *testing.T) {
	for _, c := range []struct {
		action, note, location, stored string
		state                          sdd.TodoState
	}{
		{"done", "", "/todo", "", sdd.TodoDone},
		{"done", "  \r\n ", "/todo", "", sdd.TodoDone},
		{"problem", " it fails:\r\nexit 1 ", "/todo#todo-3", "it fails:\nexit 1", sdd.TodoOpen},
	} {
		e := todoEngine(t)
		base := start(t, e, api.Local(person))
		resp, body := post(t, base+"/todo/3/"+c.action, url.Values{"note": {c.note}}, "tok")
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != c.location {
			t.Fatalf("%s = %d %q: %s", c.action, resp.StatusCode, resp.Header.Get("Location"), body)
		}
		all, err := e.ListTodos(t.Context(), person, sdd.TodoFilter{Spec: "alpha"})
		check(t, err)
		if all[0].State != c.state || all[0].Note != c.stored || (c.state == sdd.TodoDone && all[0].DoneBy != "me") {
			t.Errorf("%s: %+v", c.action, all[0])
		}
		if c.stored != "" {
			_, body = get(t, base+"/todo")
			wantAll(t, body, `<span class="pre">`+c.stored+`</span>`)
		}
	}
}

func TestARefusedTodoChangeShowsWhyAndChangesNothing(t *testing.T) {
	agent := person
	agent.Agent = "bot"
	for name, c := range map[string]struct {
		who        sdd.Principal
		path, csrf string
		code       int
		want       string
	}{
		"problem without a note": {person, "/todo/3/problem", "tok", http.StatusBadRequest, `<p class="err" role="alert">note`},
		"no such to-do":          {person, "/todo/9/done", "tok", http.StatusNotFound, "not found"},
		"bad number":             {person, "/todo/x/done", "tok", http.StatusNotFound, "not found"},
		"an agent":               {agent, "/todo/3/done", "tok", http.StatusForbidden, "only a person ticks a to-do"},
		"no CSRF token":          {person, "/todo/3/done", "", http.StatusForbidden, "CSRF"},
	} {
		e := todoEngine(t)
		resp, body := post(t, start(t, e, api.Local(c.who))+c.path, url.Values{}, c.csrf)
		if resp.StatusCode != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s = %d, want %d with %q: %s", name, resp.StatusCode, c.code, c.want, body)
		}
		open, err := e.ListTodos(t.Context(), person, sdd.TodoFilter{State: sdd.TodoOpen})
		check(t, err)
		if len(open) != 2 || open[0].Note != "" {
			t.Errorf("%s changed: %+v", name, open)
		}
	}
}

func TestAToDoHasAPageInAnyState(t *testing.T) {
	e := todoEngine(t)
	base := start(t, e, api.Local(person))
	_, body := get(t, base+"/todo/T-3")
	wantAll(t, body, "To-do T-3", "First thing", `action="/todo/3/done"`, `action="/todo/3/problem"`, `name="back" value="/todo/T-3"`)
	if strings.Contains(body, "Second") {
		t.Error("another to-do is on the page")
	}
	// a change made on the page leads back to it, refused or not
	resp, body := post(t, base+"/todo/3/problem", url.Values{"back": {"/todo/T-3"}}, "tok")
	if resp.StatusCode != http.StatusBadRequest || strings.Contains(body, "Second") {
		t.Errorf("refused = %d: %s", resp.StatusCode, body)
	}
	resp, _ = post(t, base+"/todo/3/done", url.Values{"back": {"/todo/T-3"}}, "tok")
	if resp.Header.Get("Location") != "/todo/T-3" {
		t.Errorf("after done = %q", resp.Header.Get("Location"))
	}
	_, body = get(t, base+"/todo/T-3")
	wantAll(t, body, "First thing", "done by me")
	if strings.Contains(body, "/todo/3/done") {
		t.Error("a ticked to-do offers its buttons")
	}
	_, err := e.WithdrawTodo(t.Context(), person, 2, "not needed")
	check(t, err)
	_, body = get(t, base+"/todo/T-2")
	wantAll(t, body, "withdrawn", "not needed")
	for _, path := range []string{"/todo/T-1", "/todo/x"} {
		if resp, _ := get(t, base+path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, resp.StatusCode)
		}
	}
}

package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// betaGamma signs in a login granted beta and gamma and picks tenant.
func betaGamma(t *testing.T, tenant string) *loginEnv {
	t.Helper()
	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	e.follow(t, e.base+"/specs")
	if code := e.pick(t, tenant); code != http.StatusSeeOther {
		t.Fatalf("pick %s = %d", tenant, code)
	}
	return e
}

func (e *loginEnv) wantTenant(t *testing.T, u string, want sdd.TenantID) {
	t.Helper()
	resp, _ := e.get(t, e.base+u)
	if got := e.svc.principal().TenantID; resp.StatusCode != http.StatusOK || got != want {
		t.Errorf("GET %s = %d tenant %q, want %q", u, resp.StatusCode, got, want)
	}
}

func TestATenantInTheLinkWinsOverTheCookie(t *testing.T) {
	e := betaGamma(t, "gamma")
	e.wantTenant(t, "/specs?tenant=beta", "beta")
	e.wantTenant(t, "/specs", "beta")
}

func TestATenantThatIsNotGrantedIsForbidden(t *testing.T) {
	e := betaGamma(t, "gamma")
	if resp, _ := e.get(t, e.base+"/specs?tenant=acme"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("tenant that is not granted = %d, want 403", resp.StatusCode)
	}
	e.wantTenant(t, "/specs", "gamma")
}

func TestAFormSavesInTheTenantItWasOpenedIn(t *testing.T) {
	e := betaGamma(t, "gamma")
	form := url.Values{"csrf": {e.cookie("anysdd_csrf")}, "body_json": {typed}}
	if resp, body := e.postRaw(t, "/_test/tenant?tenant=beta", form); resp.StatusCode != http.StatusOK || body != "beta" {
		t.Errorf("POST from a beta page = %d %q, want beta", resp.StatusCode, body)
	}
	resp, body := e.postRaw(t, "/_test/tenant", form)
	if resp.StatusCode != http.StatusForbidden || body == "gamma" {
		t.Errorf("POST without a tenant = %d %q, want 403 and no save", resp.StatusCode, body)
	}
	wantAll(t, body, "Nothing was saved", "<textarea readonly", "line &lt;two&gt;")
}

func TestPagesOfSeveralTenantsNameTheTenant(t *testing.T) {
	e := betaGamma(t, "beta")
	resp, _ := e.get(t, e.base+"/specs/alpha")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha?tenant=beta" {
		t.Fatalf("GET without a tenant = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	_, body := e.get(t, e.base+"/specs/alpha?tenant=beta")
	wantAll(t, body, `action="/specs/alpha/status?tenant=beta"`, `<input type="hidden" name="tenant" value="beta">`)
	if m := regexp.MustCompile(`"/(static|auth)/[^"]*tenant=[^"]*"`).FindString(body); m != "" {
		t.Errorf("tenant on %s", m)
	}
	resp = e.post(t, "/_test/redirect?tenant=beta", url.Values{"csrf": {e.cookie("anysdd_csrf")}})
	if got := resp.Header.Get("Location"); got != "/specs/alpha?tenant=beta" {
		t.Errorf("redirect Location = %q", got)
	}

	one := startLogin(t, loginOpt{tenancy: threeTenants})
	one.follow(t, one.base+"/specs")
	resp, body = one.get(t, one.base+"/specs/alpha")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "tenant=") {
		t.Errorf("one tenant = %d, page names a tenant: %v", resp.StatusCode, strings.Contains(body, "tenant="))
	}
}

func TestSignInReturnsToTheTenantOfTheLink(t *testing.T) {
	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	resp, body := e.follow(t, e.base+"/specs/alpha?tenant=beta")
	if resp.StatusCode != http.StatusOK || resp.Request.URL.RequestURI() != "/specs/alpha?tenant=beta" {
		t.Fatalf("ended at %s = %d", resp.Request.URL, resp.StatusCode)
	}
	wantAll(t, body, `<option value="beta" selected>`)
}

func TestPickingReplacesTheTenantOfThePage(t *testing.T) {
	e := betaGamma(t, "beta")
	resp := e.post(t, "/auth/tenant", url.Values{"csrf": {e.cookie("anysdd_csrf")}, "tenant": {"gamma"}, "next": {"/specs?tenant=beta"}})
	if got := resp.Header.Get("Location"); got != "/specs?tenant=gamma" {
		t.Errorf("Location = %q", got)
	}
}

func TestAKeptFormStaysInItsTenant(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}}, func(e *loginEnv) {
		if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
			t.Fatalf("pick = %d", code)
		}
	})
	resp, body := e.postRaw(t, "/_test/echo?tenant=beta", url.Values{"csrf": {e.cookie("anysdd_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST after the session ended = %d: %s", resp.StatusCode, body)
	}
	wantAll(t, body, "beta", `action="/_test/echo?tenant=beta"`)
	form := hidden(body)
	e.follow(t, e.base+"/specs")
	if resp, got := e.postRaw(t, "/_test/echo?tenant=beta", form); resp.StatusCode != http.StatusOK || got != typed {
		t.Errorf("resend = %d %q, want the exact text", resp.StatusCode, got)
	}
}

func TestAFormWithoutATenantIsNotOfferedForResendAfterSessionEnd(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}}, func(e *loginEnv) {
		if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
			t.Fatalf("pick = %d", code)
		}
	})
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anysdd_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, "Send again</button>") || strings.Contains(body, `name="_resend"`) {
		t.Fatalf("no tenant named = %d, want 401 with no Send again: %s", resp.StatusCode, body)
	}
	wantAll(t, body, "Nothing was saved", "<textarea readonly", "line &lt;two&gt;")
}

func TestALinkToAMovedItemLeadsToItsTenant(t *testing.T) {
	for name, tc := range map[string]struct {
		in   sdd.TenantID
		path string
		code int
		to   string
	}{
		"spec":                    {"gamma", "/specs/S-1?tenant=beta", http.StatusSeeOther, "/specs/S-1?tenant=gamma"},
		"page of a spec":          {"gamma", "/specs/S-1/approvals?from=mail&tenant=beta", http.StatusSeeOther, "/specs/S-1/approvals?from=mail&tenant=gamma"},
		"task":                    {"gamma", "/tasks/T-1?tenant=beta", http.StatusSeeOther, "/tasks/T-1?tenant=gamma"},
		"edit page of a document": {"gamma", "/specs/S-1/docs/research/edit?tenant=beta", http.StatusSeeOther, "/specs/S-1/docs/research/edit?tenant=gamma"},
		"old tenant not granted":  {"gamma", "/specs/S-1?tenant=acme", http.StatusSeeOther, "/specs/S-1?tenant=gamma"},
		"name in several tenants": {"gamma", "/specs/alpha?tenant=acme", http.StatusForbidden, ""},
		"other thing not found":   {"gamma", "/specs/alpha/docs/No/edit?tenant=beta", http.StatusNotFound, ""},
		"new tenant not granted":  {"acme", "/specs/S-1?tenant=beta", http.StatusNotFound, ""},
		"task in one not granted": {"acme", "/tasks/T-1?tenant=beta", http.StatusNotFound, ""},
		"to-do":                   {"gamma", "/todo/T-1?tenant=beta", http.StatusSeeOther, "/todo/T-1?tenant=gamma"},
		"to-do not granted":       {"acme", "/todo/T-1?tenant=beta", http.StatusNotFound, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := betaGamma(t, "beta")
			e.svc.in = tc.in
			resp, body := e.get(t, e.base+tc.path)
			if resp.StatusCode != tc.code || resp.Header.Get("Location") != tc.to {
				t.Errorf("GET %s = %d %q, want %d %q", tc.path, resp.StatusCode, resp.Header.Get("Location"), tc.code, tc.to)
			}
			if tc.to != "" {
				return
			}
			_, none := e.get(t, e.base+strings.Replace(tc.path, "-1", "-9", 1))
			// Only the ids in paths: the random CSRF token may hold "-9", but never "/".
			if strings.NewReplacer("/S-9", "/S-1", "/T-9", "/T-1").Replace(none) != body {
				t.Errorf("the answer differs from the one for an unknown id")
			}
		})
	}
}

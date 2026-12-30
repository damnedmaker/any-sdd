package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func registerLinks(page pageRegistrar) {
	page("POST /links", (*handler).linkAdd)
	page("POST /links/{id}/delete", (*handler).linkRemove)
}

// links is ListLinks with an empty list for none, as the JSON views need.
func (h *handler) links(ctx context.Context, p sdd.Principal, target string) ([]sdd.Link, error) {
	ls, err := h.o.Service.ListLinks(ctx, p, target)
	if ls == nil {
		ls = []sdd.Link{}
	}
	return ls, err
}

func (h *handler) linkAdd(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	target := r.PostFormValue("target")
	l, err := h.o.Service.AddLink(r.Context(), p, target, sdd.LinkInput{
		Kind: sdd.LinkKind(r.PostFormValue("kind")), URL: strings.TrimSpace(r.PostFormValue("url")),
	})
	if err != nil {
		return err
	}
	def := specURL(l.Spec)
	if l.Task != nil {
		def = refURL(*l.Task)
	}
	http.Redirect(w, r, back(r, def), http.StatusSeeOther)
	return nil
}

func (h *handler) linkRemove(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return sdd.ErrNotFound
	}
	if err := h.o.Service.RemoveLink(r.Context(), p, id); err != nil {
		return err
	}
	http.Redirect(w, r, back(r, "/specs"), http.StatusSeeOther)
	return nil
}

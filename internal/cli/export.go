package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-sdd/internal/ragpush"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

type exportReport struct {
	Specs int `json:"specs"`
	Files int `json:"files"`
}

func newExportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <dir>",
		Short: "Write one folder per spec as Markdown; comments may hold private text",
		Long: "Write every spec of the tenant, archived ones included, to <dir>/<spec>/ as Markdown files that any editor opens: " +
			"index.md (status, decisions with their options and answers, all approvals, comments), the latest documents and cards, " +
			"tasks.md and one file per task with its comments. <dir> must be empty or new. " +
			"Comments, notes and answers may hold private text: check the folder before you share it. " +
			"The export is one way, it cannot be imported; admin export makes a copy that can.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				links := ragpush.Links{Base: cfg.Server.PublicURL}
				rep, err := exportSpecs(ctx, svc, p, args[0], links, cfg.RAG.URL)
				if err != nil {
					return result{}, err
				}
				return line(rep, "exported %d specs, %d files to %s\n", rep.Specs, rep.Files, args[0])
			})
		},
	}
}

// exportSpecs writes the specs to dir, which must be empty or new so that
// nothing of the user's is overwritten. All writes go through os.Root, which
// refuses to leave dir, also through a symlink. A file that cannot be written
// is reported at the end; the rest are written.
func exportSpecs(ctx context.Context, svc sdd.Service, p sdd.Principal, dir string, links ragpush.Links, ragURL string) (rep exportReport, err error) {
	who, err := svc.Whoami(ctx, p)
	if err != nil {
		return rep, err
	}
	links.Tenant = string(who.TenantID)
	specs, err := svc.ListSpecs(ctx, p, sdd.SpecFilter{})
	if err != nil {
		return rep, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return rep, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return rep, err
	}
	if len(entries) > 0 {
		return rep, usagef("export: %s is not empty", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return rep, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	var skipped []error
	for _, s := range specs {
		files, err := exportFiles(ctx, svc, p, s.Name, links, ragURL)
		if err != nil {
			return rep, fmt.Errorf("export spec %q: %w", s.Name, err)
		}
		for _, f := range files {
			name := strings.TrimPrefix(f.Path, "specs/")
			if err := writeExportFile(root, s.Name, name, f.Body); err != nil {
				skipped = append(skipped, fmt.Errorf("%q: %w", name, err))
				continue
			}
			rep.Files++
		}
		rep.Specs++
	}
	if len(skipped) > 0 {
		return rep, fmt.Errorf("exported %d files, not exported %d:\n%w", rep.Files, len(skipped), errors.Join(skipped...))
	}
	return rep, nil
}

// exportFiles renders one spec as the any-rag push does, with the record of its
// decisions and approvals added to index.md.
func exportFiles(ctx context.Context, svc sdd.Service, p sdd.Principal, name string, links ragpush.Links, ragURL string) ([]ragpush.File, error) {
	in, err := ragpush.Load(ctx, svc, p, name)
	if err != nil {
		return nil, err
	}
	targets := []string{name}
	for _, t := range in.Tasks {
		targets = append(targets, t.Ref().String())
	}
	for _, target := range targets {
		cs, err := svc.ListComments(ctx, p, target)
		if err != nil {
			return nil, err
		}
		in.Comments = append(in.Comments, cs...)
	}
	approvals, err := svc.ListApprovals(ctx, p, name)
	if err != nil {
		return nil, err
	}
	in.Links, in.RAGURL = links, ragURL
	files := ragpush.Render(in)
	files[0].Body += ragpush.ExportRecord(in.Decisions, approvals) // files[0] is index.md
	return files, nil
}

// writeExportFile creates name, a file of the folder of spec, under root. Spec
// names, document kinds and topics are stored data: only a clean relative path
// below one folder per spec is written, and an existing file is kept (two
// research topics can give the same file name).
func writeExportFile(root *os.Root, spec, name, body string) (err error) {
	if strings.ContainsAny(spec, `/\`) || !cleanRelative(spec) || !cleanRelative(name) {
		return errors.New("not a safe file path")
	}
	file := filepath.FromSlash(name)
	if err := root.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = io.WriteString(f, body)
	return err
}

// cleanRelative reports whether p is a slash path naming a file below the
// folder it is relative to, without ".", ".." or empty elements.
func cleanRelative(p string) bool {
	return p != "." && path.Clean(p) == p && filepath.IsLocal(filepath.FromSlash(p))
}

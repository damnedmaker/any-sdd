package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func newSpecCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "spec", Short: "Create, list, show, update and reprioritise specs"}
	create := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a spec in draft",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			title, _ := cmd.Flags().GetString("title")
			labels, _ := cmd.Flags().GetStringArray("label")
			base := baseLOCFlag(cmd)
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				s, err := svc.CreateSpec(ctx, p, sdd.SpecInput{Name: args[0], Title: title, Labels: labels, BaseLOC: base})
				if err != nil {
					return result{}, err
				}
				return line(s, "created %s %s\n", s.Ref(), s.Name)
			})
		},
	}
	create.Flags().String("title", "", "spec title (required)")
	create.Flags().StringArray("label", nil, "label; repeat for several")
	create.Flags().Int("base-loc", 0, "lines changed against the base so far")
	_ = create.MarkFlagRequired("title")

	list := &cobra.Command{
		Use:   "list",
		Short: "List specs in priority order",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status, _ := cmd.Flags().GetString("status")
			label, _ := cmd.Flags().GetString("label")
			include, _ := cmd.Flags().GetBool("include-archived")
			brief, _ := cmd.Flags().GetBool("brief")
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				f := sdd.SpecFilter{Status: sdd.SpecStatus(status), Label: label}
				ss, err := svc.ListSpecs(ctx, p, f)
				if err != nil {
					return result{}, err
				}
				l, kept := sdd.NewSpecList(ss, f, include, brief)
				text := rows(kept, func(s sdd.Spec) []any { return []any{s.Ref(), s.Name, s.Status, s.Title} }).text
				return result{l, func(w io.Writer) error {
					err := text(w)
					if err == nil && l.ArchivedLeftOut > 0 {
						_, err = fmt.Fprintf(w, "%d archived spec(s) left out (--include-archived lists them)\n", l.ArchivedLeftOut)
					}
					return err
				}}, nil
			})
		},
	}
	list.Flags().String("status", "", "only specs in this status")
	list.Flags().String("label", "", "only specs with this label")
	list.Flags().Bool("include-archived", false, "list archived specs too")
	list.Flags().Bool("brief", false, "JSON output holds only id, name, title, status and labels")

	get := &cobra.Command{
		Use:   "get <spec>",
		Short: "Show a spec: status, labels, documents, progress, blockers and last approval",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				v, err := svc.GetSpec(ctx, p, args[0])
				if err != nil {
					return result{}, err
				}
				return result{v, func(w io.Writer) error { return writeSpecView(w, v) }}, nil
			})
		},
	}

	update := &cobra.Command{
		Use:   "update <spec>",
		Short: "Change a spec's title, labels, status, base estimate or waiting note",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			patch := sdd.SpecPatch{BaseLOC: baseLOCFlag(cmd)}
			if cmd.Flags().Changed("title") {
				t, _ := cmd.Flags().GetString("title")
				patch.Title = &t
			}
			if cmd.Flags().Changed("label") {
				l, _ := cmd.Flags().GetStringArray("label")
				patch.Labels = &l
			}
			if cmd.Flags().Changed("status") {
				s, _ := cmd.Flags().GetString("status")
				st := sdd.SpecStatus(s)
				patch.Status = &st
			}
			for name, field := range map[string]**string{"waiting": &patch.Waiting, "waiting-date": &patch.WaitingDate} {
				if cmd.Flags().Changed(name) {
					v, _ := cmd.Flags().GetString(name)
					*field = &v
				}
			}
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				s, err := svc.UpdateSpec(ctx, p, args[0], patch)
				if err != nil {
					return result{}, err
				}
				return line(s, "updated %s %s [%s]\n", s.Ref(), s.Name, s.Status)
			})
		},
	}
	update.Flags().String("title", "", "new title")
	update.Flags().StringArray("label", nil, "replace the labels; repeat for several")
	update.Flags().String("status", "", "move the spec to this status")
	update.Flags().Int("base-loc", 0, "lines changed against the base so far")
	update.Flags().String("waiting", "", "note on what the spec waits for, blocking nothing; empty clears it")
	update.Flags().String("waiting-date", "", "YYYY-MM-DD on which the developer is woken once; empty removes the date")

	move := &cobra.Command{
		Use:   "move <spec>",
		Short: "Change a spec's priority: rank it before or after another spec",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			before, _ := cmd.Flags().GetString("before")
			after, _ := cmd.Flags().GetString("after")
			if (before == "") == (after == "") {
				return usagef("give exactly one of --before and --after")
			}
			rel := before
			if rel == "" {
				rel = after
			}
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				s, err := svc.MoveSpec(ctx, p, args[0], rel, before != "")
				if err != nil {
					return result{}, err
				}
				return line(s, "moved %s %s to rank %d\n", s.Ref(), s.Name, s.Priority)
			})
		},
	}
	move.Flags().String("before", "", "rank the spec directly before this spec")
	move.Flags().String("after", "", "rank the spec directly after this spec")

	cmd.AddCommand(create, list, get, update, move)
	return cmd
}

// baseLOCFlag is --base-loc, nil when not given.
func baseLOCFlag(cmd *cobra.Command) *int {
	if !cmd.Flags().Changed("base-loc") {
		return nil
	}
	n, _ := cmd.Flags().GetInt("base-loc")
	return &n
}

func writeSpecView(w io.Writer, v sdd.SpecView) error {
	s := v.Spec
	var docs []string
	for _, d := range v.Docs {
		docs = append(docs, fmt.Sprintf("%s v%d", d.Kind, d.Version))
	}
	var blocked []string
	for _, r := range v.BlockedBy {
		blocked = append(blocked, r.String())
	}
	approval := "none"
	if a := v.Approval; a != nil {
		approval = fmt.Sprintf("%s by %s", a.Verdict, a.ByName)
	}
	_, err := fmt.Fprintf(w, "%s %s [%s] %s\nlabels: %s\ndocs: %s\nprogress: %d/%d (%d%%)\nblocked by: %s\napproval: %s\n",
		s.Ref(), s.Name, s.Status, s.Title, strings.Join(s.Labels, ","), strings.Join(docs, ", "),
		v.Progress.Done, v.Progress.Total, v.Progress.Percent, strings.Join(blocked, ","), approval)
	if line := s.WaitingLine(); err == nil && line != "" {
		_, err = fmt.Fprintf(w, "waiting: %s\n", line)
	}
	if err == nil && s.LOC != nil {
		_, err = fmt.Fprintf(w, "estimated lines: %s\n", s.LOC)
	}
	if err == nil && len(v.Changes) > 0 {
		_, err = fmt.Fprintf(w, "changed since approval:\n  %s\n", strings.Join(v.Changes, "\n  "))
	}
	return err
}

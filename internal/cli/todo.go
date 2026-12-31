package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/spf13/cobra"
)

func todoLine(d sdd.Todo, verb string) (result, error) {
	return line(d, "%s to-do %s %q\n", verb, d.Ref(), d.Title)
}

func newTodoCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "todo", Short: "To-dos: what only a person can do for a spec"}
	add := &cobra.Command{
		Use:   "add <spec|task>",
		Short: "Add a to-do with a title and instructions",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var in sdd.TodoInput
			var err error
			in.Title, _ = cmd.Flags().GetString("title")
			if in.Body, err = bodyFlags(cmd); err != nil {
				return err
			}
			tasks, _ := cmd.Flags().GetStringSlice("task")
			for _, t := range tasks {
				r, err := refArg(t, sdd.NodeTask)
				if err != nil {
					return err
				}
				in.Tasks = append(in.Tasks, r)
			}
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				d, err := svc.AddTodo(ctx, p, args[0], in)
				if err != nil {
					return result{}, err
				}
				return todoLine(d, "added")
			})
		},
	}
	add.Flags().String("title", "", "what to do")
	add.Flags().String("body", "", "instructions (markdown)")
	add.Flags().String("file", "", "read the instructions from FILE, - for stdin")
	add.Flags().StringSlice("task", nil, "task of the spec that waits for this to-do, repeatable")

	list := &cobra.Command{
		Use:   "list [spec]",
		Short: "List to-dos by spec rank, then age",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var f sdd.TodoFilter
			if len(args) > 0 {
				f.Spec = args[0]
			}
			state, _ := cmd.Flags().GetString("state")
			f.State = sdd.TodoState(state)
			return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
				ds, err := svc.ListTodos(ctx, p, f)
				if err != nil {
					return result{}, err
				}
				return result{ds, func(w io.Writer) error {
					for _, d := range ds {
						if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", d.Ref(), d.State, d.Spec, d.Title); err != nil {
							return err
						}
					}
					return nil
				}}, nil
			})
		},
	}
	list.Flags().String("state", string(sdd.TodoOpen), "open, done, withdrawn or empty for all")
	cmd.AddCommand(add, list)

	change := func(verb, short string, do func(sdd.Service, context.Context, sdd.Principal, int64, string) (sdd.Todo, error)) {
		c := &cobra.Command{
			Use:   verb + " <T-n>",
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				r, err := sdd.ParseRef(args[0])
				if err != nil || r.Type != sdd.NodeTask {
					return usagef("%q: want a to-do like T-1", args[0])
				}
				note, _ := cmd.Flags().GetString("note")
				return serve(cmd, func(ctx context.Context, svc sdd.Service, p sdd.Principal) (result, error) {
					d, err := do(svc, ctx, p, r.ID, note)
					if err != nil {
						return result{}, err
					}
					return todoLine(d, verb)
				})
			},
		}
		c.Flags().String("note", "", "note or reason")
		cmd.AddCommand(c)
	}
	change("done", "Tick a to-do (persons only, note optional)", sdd.Service.TickTodo)
	change("problem", "Report why a to-do cannot be done; it stays open (persons only)", sdd.Service.TodoProblem)
	change("withdraw", "Take a to-do off the list (reason required)", sdd.Service.WithdrawTodo)
	change("reopen", "Return a done or withdrawn to-do to the list (reason required)", sdd.Service.ReopenTodo)
	return cmd
}

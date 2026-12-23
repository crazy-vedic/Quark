package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/store"
)

// RunStore is the minimum interface NewRunCmd requires.
type RunStore interface {
	store.CollectionLister
	store.RequestReader
	store.ActiveEnvironmentStore
	exec.EnvResolver
}

type requestPathResolver interface {
	ResolveRequestPath(context.Context, string) (*domain.Request, error)
}

// NewRunCmd returns the 'quark run' subcommand.
// "Collection/Request Name" is the first positional argument.
func NewRunCmd(st RunStore, e *exec.Executor) *cobra.Command {
	var namedVars []string
	var verbose bool
	var fail bool
	var envName string
	var out runOutput

	cmd := &cobra.Command{
		Use:   "run <Collection/Request> [positional-args...]",
		Short: "Execute a saved request",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if resolver, ok := st.(requestPathResolver); ok {
				found, err := resolver.ResolveRequestPath(ctx, args[0])
				if err != nil {
					return fmt.Errorf("run: resolve request: %w", err)
				}
				if err := found.CheckEnabled(); err != nil {
					return fmt.Errorf("run: %w", err)
				}
				{
					positionals, overrides, err := parseRunOverrides(args[1:], namedVars)
					if err != nil {
						return fmt.Errorf("run: %w", err)
					}
					found, err = exec.ApplyCollectionDefaults(ctx, st, found)
					if err != nil {
						return fmt.Errorf("run: collection defaults: %w", err)
					}
					colEnv, globalEnv, err := resolveRunEnvironments(
						ctx,
						st,
						found.CollectionID,
						envName,
					)
					if err != nil {
						return fmt.Errorf("run: resolve environments: %w", err)
					}
					prepared, err := exec.InterpolateRequestWithOverrides(
						found,
						positionals,
						overrides,
						colEnv,
						globalEnv,
					)
					if err != nil {
						return fmt.Errorf("run: interpolate: %w", err)
					}
					return executeRun(cmd, e, prepared, verbose, fail, out)
				}
			}
			parts := strings.SplitN(args[0], "/", 2)
			if len(parts) != 2 {
				return fmt.Errorf(
					"run: argument must be 'Collection/Request Name', got %q",
					args[0],
				)
			}
			collectionName, requestName := parts[0], parts[1]

			cols, err := st.ListCollections(ctx)
			if err != nil {
				return fmt.Errorf("run: list collections: %w", err)
			}
			var collectionID string
			for _, c := range cols {
				if c.Name == collectionName {
					collectionID = c.ID
					break
				}
			}
			if collectionID == "" {
				return fmt.Errorf("run: collection %q not found", collectionName)
			}

			reqs, err := st.ListRequests(ctx, collectionID)
			if err != nil {
				return fmt.Errorf("run: list requests: %w", err)
			}
			var found *domain.Request
			for _, r := range reqs {
				if r.Name == requestName {
					found = r
					break
				}
			}
			if found == nil {
				return fmt.Errorf("run: request %q not found in collection %q",
					requestName, collectionName)
			}
			if err := found.CheckEnabled(); err != nil {
				return fmt.Errorf("run: %w", err)
			}

			positionals, overrides, err := parseRunOverrides(args[1:], namedVars)
			if err != nil {
				return fmt.Errorf("run: %w", err)
			}

			found, err = exec.ApplyCollectionDefaults(ctx, st, found)
			if err != nil {
				return fmt.Errorf("run: collection defaults: %w", err)
			}
			colEnv, globalEnv, err := resolveRunEnvironments(ctx, st, collectionID, envName)
			if err != nil {
				return fmt.Errorf("run: resolve environments: %w", err)
			}
			prepared, err := exec.InterpolateRequestWithOverrides(
				found,
				positionals,
				overrides,
				colEnv,
				globalEnv,
			)
			if err != nil {
				return fmt.Errorf("run: interpolate: %w", err)
			}

			return executeRun(cmd, e, prepared, verbose, fail, out)
		},
	}
	cmd.ValidArgsFunction = CompleteRequestPaths(st.ListCollections, st.ListRequests)
	cmd.Flags().BoolVar(&fail, "fail", false,
		"Exit with an error when the response status is 400 or higher")
	cmd.Flags().StringArrayVarP(
		&namedVars,
		"var",
		"v",
		nil,
		"Override a request variable as key=value; overrides collection/global envs",
	)
	cmd.Flags().BoolVar(
		&verbose,
		"verbose",
		false,
		"Print request and response headers and request details (may include credentials)",
	)
	cmd.Flags().StringVarP(&out.file, "output", "o", "",
		"Write the response body to this file instead of stdout")
	cmd.Flags().BoolVarP(&out.include, "include", "i", false,
		"Print the response status and headers on stdout before the body")
	cmd.Flags().StringVar(&envName, "env", "",
		"Use the environment with this name for this run only, in each collection of the "+
			"hierarchy that has one")
	return cmd
}

// resolveRunEnvironments resolves the variables for a run. With envName set,
// the named environment replaces the active one in every collection of the
// hierarchy that has an environment with that name; the stored active
// selection is not changed.
func resolveRunEnvironments(
	ctx context.Context,
	st exec.EnvResolver,
	collectionID, envName string,
) (map[string]string, map[string]string, error) {
	if envName == "" {
		return exec.ResolveEnvVars(ctx, st, collectionID)
	}
	override := &envOverride{EnvResolver: st, name: envName}
	colEnv, globalEnv, err := exec.ResolveEnvVars(ctx, override, collectionID)
	if err != nil {
		return nil, nil, err
	}
	if !override.matched {
		return nil, nil, fmt.Errorf(
			"environment %q not found in this collection or its parents", envName)
	}
	return colEnv, globalEnv, nil
}

// envOverride answers GetActiveEnvironment with the environment named name
// when a collection has one, and with the stored selection otherwise.
type envOverride struct {
	exec.EnvResolver
	name    string
	matched bool
}

func (o *envOverride) GetActiveEnvironment(
	ctx context.Context,
	collectionID string,
) (string, error) {
	environments, err := o.ListCollectionEnvironments(ctx, collectionID)
	if err != nil {
		return "", err
	}
	for _, environment := range environments {
		if environment.Name == o.name {
			o.matched = true
			return environment.ID, nil
		}
	}
	return o.EnvResolver.GetActiveEnvironment(ctx, collectionID)
}

func parseRunOverrides(
	positionals []string,
	assignments []string,
) ([]string, map[string]string, error) {
	named := make(map[string]string, len(assignments))
	for _, assignment := range assignments {
		key, value, ok := strings.Cut(assignment, "=")
		if !ok {
			return nil, nil, fmt.Errorf("invalid --var %q: expected key=value", assignment)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, nil, fmt.Errorf("invalid --var %q: key cannot be empty", assignment)
		}
		named[key] = value
	}
	return positionals, named, nil
}

// executeRun sends the request. A text/event-stream response is written to
// stdout event by event as it arrives (one data payload per line); Ctrl+C
// ends the stream and still prints the summary. Other responses are printed
// once complete.
func executeRun(
	cmd *cobra.Command,
	e *exec.Executor,
	req *domain.Request,
	verbose, fail bool,
	runOut runOutput,
) error {
	logs := exec.NewScriptLog()
	ctx := exec.WithScriptLog(cmd.Context(), logs)
	if runOut.file != "" || runOut.include {
		// -o and -i shape the response as a whole, so they wait for it.
		result, err := e.Execute(ctx, req)
		if err != nil {
			return fmt.Errorf("run: execute: %w", err)
		}
		return finishRun(cmd, req, result, logs.Lines(), verbose, fail, runOut)
	}
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	streamed := false
	var writeErr error
	result, err := e.ExecuteStream(ctx, req, exec.StreamHandler{
		OnOpen: func(opened *exec.ExecuteResult) {
			streamed = true
			if verbose {
				printRequestDetails(errOut, req)
				printResponseDetails(errOut, opened)
			}
			fmt.Fprintf(errOut, "Status: %s (streaming events; Ctrl+C to stop)\n", opened.Status)
		},
		OnEvent: func(event exec.SSEEvent) {
			if writeErr != nil {
				return
			}
			if verbose && (event.Type != "" || event.ID != "") {
				fmt.Fprintf(errOut, "event: %s id: %s\n",
					safeText(errOut, event.Type), safeText(errOut, event.ID))
			}
			_, writeErr = fmt.Fprintln(out, safeText(out, event.Data))
		},
	})
	if err != nil {
		return fmt.Errorf("run: execute: %w", err)
	}
	if !streamed {
		return finishRun(cmd, req, result, logs.Lines(), verbose, fail, runOut)
	}
	defer func() { _ = result.Cleanup() }()
	if writeErr != nil {
		return fmt.Errorf("run: write event: %w", writeErr)
	}
	printScriptLogs(errOut, logs.Lines())
	fmt.Fprintf(errOut, "Size:   %d bytes\nTime:   %v\n",
		result.Size, result.Duration.Round(time.Millisecond))
	printOutcomes(errOut, result)
	return outcomeError(result, fail)
}

// finishRun prints the result and returns its outcomeError.
func finishRun(
	cmd *cobra.Command,
	req *domain.Request,
	result *exec.ExecuteResult,
	logs []string,
	verbose, fail bool,
	out runOutput,
) error {
	printScriptLogs(cmd.ErrOrStderr(), logs)
	if err := printRunOutput(cmd, req, result, verbose, out); err != nil {
		return err
	}
	return outcomeError(result, fail)
}

// outcomeError turns a failed assertion or script check and, with --fail, an
// HTTP error status into a command error so scripts and CI can detect it.
func outcomeError(result *exec.ExecuteResult, fail bool) error {
	if err := assertionsError(result.Assertions); err != nil {
		return err
	}
	if err := scriptChecksError(result.ScriptChecks); err != nil {
		return err
	}
	if fail && result.StatusCode >= 400 {
		return fmt.Errorf("run: HTTP %s", result.Status)
	}
	return nil
}

package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/store"
)

// runTreeImport saves trees through a command, as the importers do.
func runTreeImport(
	t *testing.T,
	st fileformat.ApplyStore,
	input string,
	trees []*fileformat.Collection,
	args ...string,
) (string, error) {
	t.Helper()
	imp := &treeImport{st: st, logger: NewDebugLogger(nil)}
	cmd := &cobra.Command{
		Use: "x", SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := imp.checkFlags(cmd); err != nil {
				return err
			}
			return imp.save(cmd, trees)
		},
	}
	imp.addFlags(cmd)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(input))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func rootNames(t *testing.T, st *store.Store) []string {
	t.Helper()
	cols, err := st.ListCollections(context.Background())
	require.NoError(t, err)
	names := make([]string, 0, len(cols))
	for _, c := range cols {
		names = append(names, c.Name)
	}
	return names
}

func TestTreeImportAsksAboutConflictsOnATerminal(t *testing.T) {
	oldProbe := terminalProbe
	terminalProbe = func(io.Reader) bool { return true }
	t.Cleanup(func() { terminalProbe = oldProbe })

	trees := func() []*fileformat.Collection {
		req := &domain.Request{Name: "new", Method: "GET", URL: "http://a.test"}
		return []*fileformat.Collection{
			{Name: "API", Requests: []*domain.Request{req}}, {Name: "Other"}, {Name: "Fresh"},
		}
	}
	for _, tc := range []struct {
		name, input string
		args        []string
		wantNames   []string
		wantOut     []string
	}{
		{
			"answer per collection", "s\nd\n", nil,
			[]string{"API", "Fresh", "Other", "Other 1"},
			[]string{`Collection "API" already exists`, `Skipped "API"`, `into "Other 1" (duplicated)`},
		},
		{
			"apply to all", "a\nm\n", nil, []string{"API", "Fresh", "Other"},
			[]string{`into "API" (merged)`, `into "Other" (merged)`},
		},
		{
			"flag answers", "", []string{"--on-duplicate", "replace"},
			[]string{"API", "Fresh", "Other"}, []string{`into "API" (replaced)`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, st.Close()) })
			for _, name := range []string{"API", "Other"} {
				require.NoError(
					t,
					st.SaveCollection(context.Background(), &domain.Collection{Name: name}),
				)
			}
			out, err := runTreeImport(t, st, tc.input, trees(), tc.args...)
			require.NoError(t, err)
			for _, want := range tc.wantOut {
				assert.Contains(t, out, want)
			}
			assert.Equal(t, tc.wantNames, rootNames(t, st))
		})
	}
}

func TestTreeImportRejectsBadFlags(t *testing.T) {
	st := newOpenAPIStore(t)
	trees := []*fileformat.Collection{{Name: "A"}, {Name: "B"}}
	_, err := runTreeImport(t, st, "", trees, "--on-duplicate", "maybe")
	require.ErrorContains(t, err, "invalid --on-duplicate")
	_, err = runTreeImport(t, st, "", trees, "--collection-name", "X")
	require.ErrorContains(t, err, "needs a single collection")
	assert.Empty(t, rootNames(t, st))
}

// failingRequestStore fails on the second request of a transaction.
type failingRequestStore struct{ *store.Store }

type failingRequestTx struct {
	store.TransactionalWriter
	saved int
}

func (s failingRequestStore) BeginTransaction(
	ctx context.Context,
) (store.TransactionalWriter, error) {
	tx, err := s.Store.BeginTransaction(ctx)
	return &failingRequestTx{TransactionalWriter: tx}, err
}

func (tx *failingRequestTx) SaveRequest(ctx context.Context, req *domain.Request) error {
	tx.saved++
	if tx.saved > 1 {
		return errors.New("disk full")
	}
	return tx.TransactionalWriter.SaveRequest(ctx, req)
}

func TestTreeImportSavesAllOrNothing(t *testing.T) {
	st := newOpenAPIStore(t)
	tree := &fileformat.Collection{Name: "A", Requests: []*domain.Request{
		{Name: "1", Method: "GET"}, {Name: "2", Method: "GET"},
	}}
	_, err := runTreeImport(t, failingRequestStore{st}, "", []*fileformat.Collection{tree})
	require.ErrorContains(t, err, "disk full")
	assert.Empty(t, rootNames(t, st))
}

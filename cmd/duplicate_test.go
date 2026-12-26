package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A malformed TSV line must reach RunE as an error, not a panic (B5).
func TestDuplicate_malformedTsvFails(t *testing.T) {
	dir := t.TempDir()
	tsv := filepath.Join(t.TempDir(), "bad.tsv")
	require.NoError(t, os.WriteFile(tsv, []byte("/a\ta\t123\n"), 0o644))
	t.Cleanup(func() {
		// flag values survive between Execute calls on the global rootCmd
		duplicateSource = ""
		checkDuplicationCmd.Flags().Lookup(Flag_duplicate_Source).Changed = false
	})

	_, _, err := runRoot(t, "duplicate", "-s", tsv, dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), tsv+":1: invalid format : ")
}

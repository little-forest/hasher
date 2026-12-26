package cmd

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/little-forest/hasher/hashcore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runRoot drives rootCmd with args and returns what it wrote to stdout
// (including os.Stdout, which some commands write to directly) and to stderr.
func runRoot(t *testing.T, args ...string) (stdout string, stderr string, err error) {
	t.Helper()

	errBuf := &bytes.Buffer{}
	rootCmd.SetOut(errBuf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs(args)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		// flag values survive between Execute calls on the global rootCmd
		f := rootCmd.PersistentFlags().Lookup(Flag_root_Algorithm)
		_ = f.Value.Set(defaultAlgorithm)
		f.Changed = false
	})

	origStdout := os.Stdout
	r, w, pipeErr := os.Pipe()
	require.NoError(t, pipeErr)
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()

	err = Execute(context.Background())

	os.Stdout = origStdout
	require.NoError(t, w.Close())
	stdout = <-done
	return stdout, errBuf.String(), err
}

func writeFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.txt")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	return path
}

func calcHashValue(t *testing.T, out string) string {
	t.Helper()
	fields := strings.Fields(out)
	require.NotEmpty(t, fields, "calc printed nothing")
	return fields[0]
}

func TestCalc_defaultIsSha1(t *testing.T) {
	path := writeFile(t, "hello")
	out, _, err := runRoot(t, "calc", path)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("%x", sha1.Sum([]byte("hello"))), calcHashValue(t, out))
}

func TestCalc_selectedAlgorithm(t *testing.T) {
	path := writeFile(t, "hello")
	for alg, digits := range map[string]int{"sha1": 40, "sha256": 64, "sha512": 128, "imohash": 32} {
		t.Run(alg, func(t *testing.T) {
			out, _, err := runRoot(t, "-a", alg, "calc", path)
			require.NoError(t, err)
			assert.Len(t, calcHashValue(t, out), digits)
		})
	}
}

func TestUnknownAlgorithm(t *testing.T) {
	const want = `Error: unknown algorithm "md5" (choose from sha1, sha256, sha512, imohash)` + "\n"
	path := writeFile(t, "hello")
	dir := t.TempDir()

	for _, args := range [][]string{
		{"calc", path},
		{"version"},
		{"compare", path, path},
		{"dirdiff", dir, dir},
	} {
		t.Run(args[0], func(t *testing.T) {
			out, stderr, err := runRoot(t, append([]string{"--algorithm", "md5"}, args...)...)
			assert.Error(t, err)
			assert.Equal(t, want, stderr)
			assert.Empty(t, out, "no command must run")
		})
	}
}

func TestUpdate_imohashWritesOnlyItsAttribute(t *testing.T) {
	path := writeFile(t, "hello")
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close() //nolint:errcheck
	if xerr := hashcore.SetXattr(f, "user.hasher.probe", "1"); xerr != nil {
		t.Skipf("extended attributes are not supported: %v", xerr)
	}
	require.NoError(t, hashcore.RemoveXattr(f, "user.hasher.probe"))

	_, _, err = runRoot(t, "-a", "imohash", "update", path)
	require.NoError(t, err)

	assert.Len(t, hashcore.GetXattr(f, "user.hasher.imohash"), 32)
	assert.Empty(t, hashcore.GetXattr(f, "user.hasher.sha1"))
}

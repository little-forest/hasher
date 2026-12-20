package hashcore

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCalcHash(t *testing.T) {
	alg := NewDefaultHashAlg()
	path, expectedHashValue := makeSingleDummyFile(t, &alg.Alg)

	hash, err := CalcHash(path, alg)
	assert.NoError(t, err)
	assert.Equal(t, expectedHashValue, hash.String())
}

func TestCalcHash_failed(t *testing.T) {
	alg := NewDefaultHashAlg()
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "dummy.txt")

	_, err := CalcHash(path, alg)
	assert.Error(t, err)
}

// CalcHash must not leave the file open: callers may unmount the filesystem
// right after hashing.
func TestCalcHash_closesFile(t *testing.T) {
	countFds := func() int {
		entries, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Skipf("cannot list open file descriptors: %v", err)
		}
		return len(entries)
	}
	// The GC closes unreachable files, which would hide a leak.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	alg := NewDefaultHashAlg()
	path, _ := makeSingleDummyFile(t, &alg.Alg)

	before := countFds()
	for range 10 {
		_, err := CalcHash(path, alg)
		assert.NoError(t, err)
	}
	assert.Equal(t, before, countFds())
}

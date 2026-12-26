package hashcore

import (
	_ "crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeXattrFile creates a file with the given contents. It skips the test when
// the filesystem does not support extended attributes.
func makeXattrFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.txt")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))

	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close() //nolint:errcheck
	if err := SetXattr(f, Xattr_prefix+".probe", "1"); err != nil {
		t.Skipf("extended attributes are not supported: %v", err)
	}
	require.NoError(t, RemoveXattr(f, Xattr_prefix+".probe"))
	return path
}

func getXattr(t *testing.T, path, attrName string) string {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close() //nolint:errcheck
	return GetXattr(f, attrName)
}

func setXattr(t *testing.T, path, attrName, value string) {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close() //nolint:errcheck
	require.NoError(t, SetXattr(f, attrName, value))
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = f.WriteString(s)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

func TestUpdateHashStrictly_cacheHit(t *testing.T) {
	path := makeXattrFile(t, "hello")
	alg := NewDefaultHashAlg()

	changed, first, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assert.True(t, changed)

	changed, second, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, first.String(), second.String())
}

// After the contents change, recalculating with one algorithm removes the hash
// values of the others, so that they are not judged valid against the updated
// shared size and mtime.
func TestUpdateHashStrictly_removesOtherAlgorithmsWhenChanged(t *testing.T) {
	path := makeXattrFile(t, "hello")
	sha1 := NewDefaultHashAlg()
	sha256 := NewHashAlgFromString("sha256")

	_, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	_, _, err = UpdateHashStrictly(path, sha256, false)
	require.NoError(t, err)
	require.NotEmpty(t, getXattr(t, path, sha1.AttrName))

	appendTo(t, path, " world")

	changed, _, err := UpdateHashStrictly(path, sha256, false)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Empty(t, getXattr(t, path, sha1.AttrName))
	assert.NotEmpty(t, getXattr(t, path, sha256.AttrName))

	changed, hash, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	assert.True(t, changed, "sha1 must be recalculated, not returned from a stale cache")
	expected, err := CalcHash(path, sha1)
	require.NoError(t, err)
	assert.Equal(t, expected.String(), hash.String())
}

// When the contents have not changed, the other algorithms' values are still
// valid and are kept, even when the hash is recalculated with forceUpdate.
func TestUpdateHashStrictly_keepsOtherAlgorithmsWhenUnchanged(t *testing.T) {
	path := makeXattrFile(t, "hello")
	sha1 := NewDefaultHashAlg()
	sha256 := NewHashAlgFromString("sha256")

	_, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	sha1Value := getXattr(t, path, sha1.AttrName)

	changed, _, err := UpdateHashStrictly(path, sha256, true)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, sha1Value, getXattr(t, path, sha1.AttrName))
}

// Every "user.hasher." attribute other than size, mtime and htime is removed,
// including those of algorithms unknown to this build. Other attributes stay.
func TestUpdateHashStrictly_removesUnknownAlgorithms(t *testing.T) {
	path := makeXattrFile(t, "hello")
	sha1 := NewDefaultHashAlg()

	_, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	setXattr(t, path, "user.hasher.unknownalg", "abcd")
	setXattr(t, path, "user.other", "keep")

	appendTo(t, path, " world")

	_, _, err = UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	assert.Empty(t, getXattr(t, path, "user.hasher.unknownalg"))
	assert.Equal(t, "keep", getXattr(t, path, "user.other"))
	assert.NotEmpty(t, getXattr(t, path, sha1.AttrName))
	assert.NotEmpty(t, getXattr(t, path, Xattr_size))
	assert.NotEmpty(t, getXattr(t, path, Xattr_modifiedTime))
	assert.NotEmpty(t, getXattr(t, path, Xattr_hashCheckedTime))
}

package hashcore

import (
	_ "crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// stubXattrWrites routes SetXattr and RemoveXattr through hook. When hook
// returns nil the real call is made; otherwise its error is returned.
// op is "set" or "remove". The original functions are restored on cleanup.
//
// Tests using it must not call t.Parallel(), because it replaces package
// variables. Prepare files and attributes before calling it: the setXattr
// helper also goes through SetXattr.
func stubXattrWrites(t *testing.T, hook func(op, attrName string) error) {
	t.Helper()
	origSet, origRemove := xattrFSet, xattrFRemove
	t.Cleanup(func() {
		xattrFSet, xattrFRemove = origSet, origRemove
	})
	xattrFSet = func(f *os.File, name string, data []byte) error {
		if err := hook("set", name); err != nil {
			return err
		}
		return origSet(f, name, data)
	}
	xattrFRemove = func(f *os.File, name string) error {
		if err := hook("remove", name); err != nil {
			return err
		}
		return origRemove(f, name)
	}
}

// recordXattrWrites is stubXattrWrites with a hook that records "op name" for
// every write and lets it through.
func recordXattrWrites(t *testing.T) *[]string {
	t.Helper()
	var writes []string
	stubXattrWrites(t, func(op, attrName string) error {
		writes = append(writes, op+" "+attrName)
		return nil
	})
	return &writes
}

// bogusSha1 is a well-formed hex value of SHA-1 length that no test input
// hashes to. Returning it means the stored value was used without recalculation.
var bogusSha1 = strings.Repeat("0", 40)

// prepareCachedFile hashes a new file with sha1 and then replaces the stored
// hash value with bogusSha1, leaving size and mtime valid.
func prepareCachedFile(t *testing.T) (string, *HashAlg) {
	t.Helper()
	path := makeXattrFile(t, "hello")
	alg := NewDefaultHashAlg()
	_, _, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	setXattr(t, path, alg.AttrName, bogusSha1)
	return path, alg
}

func assertRecalculated(t *testing.T, path string, alg *HashAlg, changed bool, hash *Hash) {
	t.Helper()
	assert.True(t, changed)
	expected, err := CalcHash(path, alg)
	require.NoError(t, err)
	require.NotNil(t, hash)
	assert.Equal(t, expected.String(), hash.String())
	assert.Equal(t, expected.String(), getXattr(t, path, alg.AttrName))
}

// Control for the recalculation tests: with nothing changed, the stored value
// is returned as is.
func TestUpdateHashStrictly_returnsCachedValue(t *testing.T) {
	path, alg := prepareCachedFile(t)

	changed, hash, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assert.False(t, changed)
	require.NotNil(t, hash)
	assert.Equal(t, bogusSha1, hash.String())
}

func TestUpdateHashStrictly_forceUpdateRecalculates(t *testing.T) {
	path, alg := prepareCachedFile(t)

	changed, hash, err := UpdateHashStrictly(path, alg, true)
	require.NoError(t, err)
	assertRecalculated(t, path, alg, changed, hash)
}

func TestUpdateHashStrictly_sizeMismatchRecalculates(t *testing.T) {
	path, alg := prepareCachedFile(t)
	size := getXattr(t, path, Xattr_size)
	setXattr(t, path, Xattr_size, "999999")

	changed, hash, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assertRecalculated(t, path, alg, changed, hash)
	assert.Equal(t, size, getXattr(t, path, Xattr_size))
}

func TestUpdateHashStrictly_mtimeMismatchRecalculates(t *testing.T) {
	path, alg := prepareCachedFile(t)
	mtime := getXattr(t, path, Xattr_modifiedTime)
	setXattr(t, path, Xattr_modifiedTime, "1")

	changed, hash, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assertRecalculated(t, path, alg, changed, hash)
	assert.Equal(t, mtime, getXattr(t, path, Xattr_modifiedTime))
}

// SPEC-XATTR-004: on a cache hit only user.hasher.htime is written.
func TestUpdateHashStrictly_cacheHitUpdatesOnlyHtime(t *testing.T) {
	path := makeXattrFile(t, "hello")
	alg := NewDefaultHashAlg()
	_, _, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	setXattr(t, path, Xattr_hashCheckedTime, "0")
	before := map[string]string{}
	for _, name := range []string{alg.AttrName, Xattr_size, Xattr_modifiedTime} {
		before[name] = getXattr(t, path, name)
	}
	writes := recordXattrWrites(t)

	changed, _, err := UpdateHashStrictly(path, alg, false)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, []string{"set " + Xattr_hashCheckedTime}, *writes)
	assert.NotEqual(t, "0", getXattr(t, path, Xattr_hashCheckedTime))
	for name, value := range before {
		assert.Equal(t, value, getXattr(t, path, name), name)
	}
}

func TestUpdateHashStrictly_updateErrorOnRecalculation(t *testing.T) {
	path := makeXattrFile(t, "hello")
	alg := NewDefaultHashAlg()
	injected := errors.New("injected write failure")
	stubXattrWrites(t, func(string, string) error { return injected })

	changed, hash, err := UpdateHashStrictly(path, alg, false)
	require.Error(t, err)
	assert.True(t, changed)
	expected, calcErr := CalcHash(path, alg)
	require.NoError(t, calcErr)
	require.NotNil(t, hash)
	assert.Equal(t, expected.String(), hash.String())
	var updateErr UpdateError
	assert.True(t, errors.As(err, &updateErr))
	assert.ErrorIs(t, err, injected)
}

func TestUpdateHashStrictly_updateErrorOnCacheHit(t *testing.T) {
	path, alg := prepareCachedFile(t)
	injected := errors.New("injected write failure")
	stubXattrWrites(t, func(op, attrName string) error {
		if attrName == Xattr_hashCheckedTime {
			return injected
		}
		return nil
	})

	changed, hash, err := UpdateHashStrictly(path, alg, false)
	require.Error(t, err)
	assert.False(t, changed)
	require.NotNil(t, hash)
	assert.Equal(t, bogusSha1, hash.String())
	var updateErr UpdateError
	assert.True(t, errors.As(err, &updateErr))
	assert.ErrorIs(t, err, injected)
}

// prepareChangedFile hashes a new file with sha1 and sha256 and then changes
// its contents, so that the next sha1 update goes through every write step.
func prepareChangedFile(t *testing.T) (string, *HashAlg, string) {
	t.Helper()
	path := makeXattrFile(t, "hello")
	sha1 := NewDefaultHashAlg()
	sha256 := NewHashAlgFromString("sha256")
	_, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	_, _, err = UpdateHashStrictly(path, sha256, false)
	require.NoError(t, err)
	appendTo(t, path, " world")
	return path, sha1, sha256.AttrName
}

// writeSteps is the order in which a recalculation that follows a content
// change writes attributes (ARCHITECTURE section 4).
func writeSteps(algAttr, otherAttr string) []string {
	return []string{
		"remove " + otherAttr,
		"set " + algAttr,
		"set " + Xattr_hashCheckedTime,
		"set " + Xattr_size,
		"set " + Xattr_modifiedTime,
	}
}

func TestUpdateHashStrictly_writeOrder(t *testing.T) {
	path, sha1, otherAttr := prepareChangedFile(t)
	writes := recordXattrWrites(t)

	changed, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, writeSteps(sha1.AttrName, otherAttr), *writes)
}

// Whichever step fails, mtime is written last and stays stale, so the next run
// recalculates and the cache recovers (ARCHITECTURE section 4).
func TestUpdateHashStrictly_recoversAfterPartialWrite(t *testing.T) {
	for k, step := range writeSteps(NewDefaultHashAlg().AttrName, NewHashAlgFromString("sha256").AttrName) {
		t.Run(step, func(t *testing.T) {
			path, sha1, otherAttr := prepareChangedFile(t)
			oldSha1 := getXattr(t, path, sha1.AttrName)
			steps := writeSteps(sha1.AttrName, otherAttr)
			require.Equal(t, step, steps[k])

			injected := errors.New("injected write failure")
			failing := true
			var writes []string
			stubXattrWrites(t, func(op, attrName string) error {
				if !failing {
					return nil
				}
				w := op + " " + attrName
				writes = append(writes, w)
				if w == step {
					return injected
				}
				return nil
			})

			// 1st run: fails at step k and writes nothing after it.
			_, _, err := UpdateHashStrictly(path, sha1, false)
			var updateErr UpdateError
			require.True(t, errors.As(err, &updateErr), "err = %v", err)
			assert.ErrorIs(t, err, injected)
			assert.Equal(t, steps[:k+1], writes)
			if k == 0 {
				// SPEC-XATTR-005: a failed removal stops every later write.
				assert.Equal(t, oldSha1, getXattr(t, path, sha1.AttrName))
			}

			// 2nd run: recalculated.
			failing = false
			changed, hash, err := UpdateHashStrictly(path, sha1, false)
			require.NoError(t, err)
			assertRecalculated(t, path, sha1, changed, hash)

			// 3rd run: the cache is valid again.
			changed, _, err = UpdateHashStrictly(path, sha1, false)
			require.NoError(t, err)
			assert.False(t, changed)
		})
	}
}

func TestUpdateHashStrictly_malformedCachedValueRecalculates(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
	}{
		{name: "invalid hex", value: "zz"},
		{name: "odd length", value: "abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, alg := prepareCachedFile(t)
			setXattr(t, path, alg.AttrName, tc.value)

			changed, hash, err := UpdateHashStrictly(path, alg, false)
			require.NoError(t, err)
			assertRecalculated(t, path, alg, changed, hash)

			changed, cached, err := UpdateHashStrictly(path, alg, false)
			require.NoError(t, err)
			assert.False(t, changed)
			require.NotNil(t, cached)
			assert.Equal(t, hash.String(), cached.String())
		})
	}
}

func TestUpdateHashStrictly_malformedCachedValueKeepsOtherAlgorithms(t *testing.T) {
	path := makeXattrFile(t, "hello")
	sha1 := NewDefaultHashAlg()
	sha256 := NewHashAlgFromString("sha256")

	_, _, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	_, _, err = UpdateHashStrictly(path, sha256, false)
	require.NoError(t, err)
	sha256Value := getXattr(t, path, sha256.AttrName)
	setXattr(t, path, sha1.AttrName, "zz")

	changed, hash, err := UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	assertRecalculated(t, path, sha1, changed, hash)
	assert.Equal(t, sha256Value, getXattr(t, path, sha256.AttrName))
}

func TestGetHash_malformedCachedValueReturnsError(t *testing.T) {
	for _, tc := range []struct {
		name     string
		value    string
		checkErr func(t *testing.T, err error)
	}{
		{
			name:  "invalid hex",
			value: "zz",
			checkErr: func(t *testing.T, err error) {
				var invalidByte hex.InvalidByteError
				assert.True(t, errors.As(err, &invalidByte), "err = %v", err)
			},
		},
		{
			name:  "odd length",
			value: "abc",
			checkErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, hex.ErrLength)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, alg := prepareCachedFile(t)
			setXattr(t, path, alg.AttrName, tc.value)

			hash, err := GetHash(path, alg)
			assert.Nil(t, hash)
			require.Error(t, err)
			tc.checkErr(t, err)
		})
	}
}

func TestGetHash_missingCachedValueReturnsNil(t *testing.T) {
	path := makeXattrFile(t, "hello")
	alg := NewDefaultHashAlg()

	hash, err := GetHash(path, alg)
	require.NoError(t, err)
	assert.Nil(t, hash)
}

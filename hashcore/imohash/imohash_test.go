package imohash_test

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	upstream "github.com/kalafut/imohash"
	"github.com/little-forest/hasher/hashcore"
	_ "github.com/little-forest/hasher/hashcore/imohash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeRandomFile(t *testing.T, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	rand.New(rand.NewSource(int64(size))).Read(data)
	path := filepath.Join(t.TempDir(), "data.bin")
	require.NoError(t, os.WriteFile(path, data, 0o644))
	return path, data
}

func TestAttrName(t *testing.T) {
	alg := hashcore.NewHashAlgFromString("imohash")
	require.NotNil(t, alg)
	assert.Equal(t, "imohash", alg.AlgName)
	assert.Equal(t, "user.hasher.imohash", alg.AttrName)
	assert.True(t, alg.Available())
}

func TestCalcHash_matchesUpstream(t *testing.T) {
	alg := hashcore.NewHashAlgFromString("imohash")
	for _, size := range []int{0, 100, upstream.SampleThreshold - 1, upstream.SampleThreshold, 1 << 20} {
		path, _ := writeRandomFile(t, size)

		hash, err := hashcore.CalcHash(path, alg)
		require.NoError(t, err, "size %d", size)
		expected, err := upstream.SumFile(path)
		require.NoError(t, err)

		assert.Equal(t, expected[:], hash.Value, "size %d", size)
		assert.Len(t, hash.String(), 32, "size %d", size)
	}
}

// Bytes outside the three samples do not affect the hash value. This is the
// basis of the limitation documented in SPECS.md SPEC-FMT-004.
func TestCalcHash_ignoresBytesOutsideSamples(t *testing.T) {
	const size = 1 << 20
	alg := hashcore.NewHashAlgFromString("imohash")
	path, data := writeRandomFile(t, size)

	before, err := hashcore.CalcHash(path, alg)
	require.NoError(t, err)

	// between the first and middle samples, and between the middle and last ones
	for _, off := range []int{upstream.SampleSize + 10, size/2 + upstream.SampleSize + 10} {
		data[off] ^= 0xff
	}
	require.NoError(t, os.WriteFile(path, data, 0o644))

	after, err := hashcore.CalcHash(path, alg)
	require.NoError(t, err)
	assert.Equal(t, before.String(), after.String())

	// a byte inside a sample does change it
	data[0] ^= 0xff
	require.NoError(t, os.WriteFile(path, data, 0o644))
	changed, err := hashcore.CalcHash(path, alg)
	require.NoError(t, err)
	assert.NotEqual(t, before.String(), changed.String())
}

func TestUpdateHashStrictly_withSha1(t *testing.T) {
	path, _ := writeRandomFile(t, 1000)
	f, err := os.Open(path)
	require.NoError(t, err)
	if xerr := hashcore.SetXattr(f, "user.hasher.probe", "1"); xerr != nil {
		_ = f.Close()
		t.Skipf("extended attributes are not supported: %v", xerr)
	}
	require.NoError(t, hashcore.RemoveXattr(f, "user.hasher.probe"))
	require.NoError(t, f.Close())

	sha1 := hashcore.NewDefaultHashAlg()
	imo := hashcore.NewHashAlgFromString("imohash")
	attr := func(name string) string {
		af, oerr := os.Open(path)
		require.NoError(t, oerr)
		defer af.Close() //nolint:errcheck
		return hashcore.GetXattr(af, name)
	}

	_, _, err = hashcore.UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	_, _, err = hashcore.UpdateHashStrictly(path, imo, false)
	require.NoError(t, err)
	assert.NotEmpty(t, attr("user.hasher.sha1"))
	imoBefore := attr("user.hasher.imohash")
	assert.Len(t, imoBefore, 32)

	af, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = af.Write([]byte{1})
	require.NoError(t, err)
	require.NoError(t, af.Close())

	changed, _, err := hashcore.UpdateHashStrictly(path, imo, false)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Empty(t, attr("user.hasher.sha1"))
	assert.NotEqual(t, imoBefore, attr("user.hasher.imohash"))

	changed, _, err = hashcore.UpdateHashStrictly(path, sha1, false)
	require.NoError(t, err)
	assert.True(t, changed)
}

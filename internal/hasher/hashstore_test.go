package hasher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/little-forest/hasher/hashcore"
	_ "github.com/little-forest/hasher/hashcore/imohash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sha1Tsv = "/path/to/a.txt\ta.txt\t1787469178\tsha1:f572d396fae9206628714fb2ce00f72e94f2258f\n"

func writeTsv(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hash.tsv")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	return path
}

func TestLoadHashData_sameAlgorithm(t *testing.T) {
	s := NewHashStore()
	require.NoError(t, s.LoadHashData(writeTsv(t, sha1Tsv), hashcore.NewDefaultHashAlg()))
	assert.Equal(t, 1, s.Size())
}

func TestLoadHashData_algorithmMismatch(t *testing.T) {
	s := NewHashStore()
	err := s.LoadHashData(writeTsv(t, sha1Tsv), hashcore.NewHashAlgFromString("imohash"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "algorithm mismatch : ")
}

func TestLoadHashData_unknownAlgorithm(t *testing.T) {
	s := NewHashStore()
	tsv := "/path/to/a.txt\ta.txt\t1787469178\tmd5:d41d8cd98f00b204e9800998ecf8427e\n"
	err := s.LoadHashData(writeTsv(t, tsv), hashcore.NewDefaultHashAlg())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown algorithm : ")
}

// Equal hex values of different algorithms must not match.
func TestHashStore_keyIncludesAlgorithm(t *testing.T) {
	value := []byte{0x01, 0x02}
	s := NewHashStore()
	s.Put(hashcore.NewHash("/a", hashcore.NewDefaultHashAlg(), value, 0))

	assert.Len(t, s.Get(hashcore.NewHash("/b", hashcore.NewDefaultHashAlg(), value, 0)), 1)
	assert.Empty(t, s.Get(hashcore.NewHash("/b", hashcore.NewHashAlgFromString("imohash"), value, 0)))
}

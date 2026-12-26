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
	assert.Contains(t, err.Error(), "hash.tsv:1: algorithm mismatch : ")
	assert.ErrorIs(t, err, errAlgorithmMismatch)
}

func TestLoadHashData_unknownAlgorithm(t *testing.T) {
	s := NewHashStore()
	tsv := "/path/to/a.txt\ta.txt\t1787469178\tmd5:d41d8cd98f00b204e9800998ecf8427e\n"
	err := s.LoadHashData(writeTsv(t, tsv), hashcore.NewDefaultHashAlg())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "hash.tsv:1: unknown algorithm : ")
	assert.ErrorIs(t, err, errUnknownAlgorithm)
}

// A malformed line fails the whole load with its position, instead of
// panicking on a nil hash (B5).
func TestLoadHashData_malformedLine(t *testing.T) {
	tests := []struct {
		name string
		tsv  string
		want string
	}{
		{"too few columns", "/a\ta\t123\n", "hash.tsv:1: invalid format : "},
		{"modTime not a number", "/a\ta\tX\tsha1:f572d396fae9206628714fb2ce00f72e94f2258f\n", "hash.tsv:1: failed to parse modTime : "},
		{"hash without algorithm", "/a\ta\t123\tf572d396fae9206628714fb2ce00f72e94f2258f\n", "hash.tsv:1: invalid hash value format : "},
		{"broken hex", "/a\ta\t123\tsha1:zz\n", "hash.tsv:1: failed to parse tsv : "},
		{"short line after a valid one", sha1Tsv + "/a\ta\t123\n", "hash.tsv:2: invalid format : "},
		{"line number counts comments", "# comment\n/a\ta\t123\n", "hash.tsv:2: invalid format : "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewHashStore()
			err := s.LoadHashData(writeTsv(t, tt.tsv), hashcore.NewDefaultHashAlg())
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.NotContains(t, err.Error(), "wrong number of fields")
		})
	}
}

// The column count of the first line must not be required of later lines.
func TestLoadHashData_columnCountNotFixed(t *testing.T) {
	tsv := "/b\tb\t1787469178\tsha1:f572d396fae9206628714fb2ce00f72e94f2258f\textra\n" + sha1Tsv
	s := NewHashStore()
	require.NoError(t, s.LoadHashData(writeTsv(t, tsv), hashcore.NewDefaultHashAlg()))
	assert.Equal(t, 2, s.Size())
}

// Equal hex values of different algorithms must not match.
func TestHashStore_keyIncludesAlgorithm(t *testing.T) {
	value := []byte{0x01, 0x02}
	s := NewHashStore()
	s.Put(hashcore.NewHash("/a", hashcore.NewDefaultHashAlg(), value, 0))

	assert.Len(t, s.Get(hashcore.NewHash("/b", hashcore.NewDefaultHashAlg(), value, 0)), 1)
	assert.Empty(t, s.Get(hashcore.NewHash("/b", hashcore.NewHashAlgFromString("imohash"), value, 0)))
}

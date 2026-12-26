package hasher

import (
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/little-forest/hasher/hashcore"
	"github.com/pkg/errors"
)

type HashStore struct {
	store map[string][]*hashcore.Hash
	size  int
}

func NewHashStore() *HashStore {
	return &HashStore{store: make(map[string][]*hashcore.Hash)}
}

// Every malformed line makes LoadHashData fail. errUnknownAlgorithm and
// errAlgorithmMismatch are distinguished from the other malformations so that
// callers and tests can tell them apart with errors.Is: they are the cases
// where reading the TSV would otherwise silently match nothing.
var (
	errUnknownAlgorithm  = errors.New("unknown algorithm")
	errAlgorithmMismatch = errors.New("algorithm mismatch")
)

// hashKey returns the key of the store, "{algorithm}:{hex}", so that equal hex
// values of different algorithms never match.
func hashKey(hash *hashcore.Hash) string {
	return hash.Alg.AlgName + ":" + hash.String()
}

func (s *HashStore) Put(hash *hashcore.Hash) {
	key := hashKey(hash)

	if s.store[key] == nil {
		s.store[key] = []*hashcore.Hash{hash}
	} else {
		s.store[key] = append(s.store[key], hash)
	}

	s.size++
}

// Get returns the stored hashes having the same algorithm and value as hash.
func (s HashStore) Get(hash *hashcore.Hash) []*hashcore.Hash {
	return s.store[hashKey(hash)]
}

func (s HashStore) KeySet() []string {
	keys := make([]string, len(s.store))
	idx := 0
	for k := range s.store {
		keys[idx] = k
		idx++
	}
	return keys
}

func (s HashStore) Size() int {
	return s.size
}

func (s HashStore) Values() []*hashcore.Hash {
	values := make([]*hashcore.Hash, s.size)

	idx := 0
	for k := range s.store {
		for _, h := range s.store[k] {
			values[idx] = h
			idx++
		}
	}

	sort.Slice(values, func(i, j int) bool {
		return strings.Compare(values[i].Path, values[j].Path) < 0
	})

	return values
}

// LoadHashData loads a TSV hash list (SPEC-FMT-001). It fails at the first
// malformed line, with an error carrying the path and line number.
func (s *HashStore) LoadHashData(path string, alg *hashcore.HashAlg) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	// nolint:errcheck
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = '\t'
	r.Comment = '#'
	r.LazyQuotes = true
	// The default (0) requires every line to have the first line's column
	// count; parseHashLine checks the count per line instead.
	r.FieldsPerRecord = -1

	for {
		line, err := r.Read()
		if err == io.EOF {
			break
		} else if err != nil {
			// csv.ParseError already carries the line number
			return fmt.Errorf("%s: %w", path, err)
		}

		hash, err := s.parseHashLine(line, alg)
		if err != nil {
			lineNo, _ := r.FieldPos(0)
			return fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}

		s.Put(hash)
	}

	return nil
}

func (s HashStore) parseHashLine(line []string, expectedAlg *hashcore.HashAlg) (*hashcore.Hash, error) {
	if len(line) < 4 {
		return nil, fmt.Errorf("invalid format : %v", line)
	}
	modTime, err := strconv.Atoi(line[2])
	if err != nil {
		return nil, fmt.Errorf("failed to parse modTime : %v", line)
	}

	pos := strings.Index(line[3], ":")
	if pos == -1 {
		return nil, fmt.Errorf("invalid hash value format : %v", line)
	}
	alg := hashcore.NewHashAlgFromString(line[3][0:pos])
	if alg == nil {
		return nil, fmt.Errorf("%w : %v", errUnknownAlgorithm, line)
	}
	if alg.AlgName != expectedAlg.AlgName {
		return nil, fmt.Errorf("%w : %v", errAlgorithmMismatch, line)
	}
	hashValue := line[3][pos+1:]

	hash, err := hashcore.NewHashFromString(line[0], alg, hashValue, int64(modTime))
	if err != nil {
		return nil, fmt.Errorf("failed to parse tsv : %v", line)
	}
	return hash, nil
}

func (s *HashStore) AppendHashDataFromDirectory(dirPath string, alg *hashcore.HashAlg, verbose bool) error {
	err := filepath.WalkDir(dirPath, func(path string, info fs.DirEntry, e error) error {
		if e != nil {
			return errors.Wrap(e, "failed to filepath.Walk")
		}

		if info.IsDir() {
			return nil
		}

		if verbose {
			// TODO: verbose
			// fmt.Printf("\x1b7\x1b[0J%d/%d %s\x1b8", count, totalCount, path)
			fmt.Printf("verbose\n")
		}
		absPath, _ := filepath.Abs(path)
		_, hash, e := UpdateHash(absPath, alg, false)
		if e != nil {
			fmt.Fprintf(os.Stderr, "Failed to update hash : %s (reason : %s)\n", absPath, e.Error())
		} else {
			s.Put(hash)
		}
		return nil
	})
	return err
}

/*
Copyright © 2022 Yusuke KOMORI

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package hashcore

import (
	"crypto"
	_ "crypto/sha1"
	"fmt"
	"io"
	"strings"
	"sync"
)

type HashAlg struct {
	// fileHasher is set for algorithms registered with RegisterFileHasher.
	// (placed first to satisfy fieldalignment)
	fileHasher func() FileHasher

	AlgName  string
	AttrName string
	// Alg is the crypto.Hash used to calculate the hash value.
	// It is 0 for algorithms registered with RegisterFileHasher.
	Alg crypto.Hash
}

// FileHasher calculates a hash value from random access to a file's contents.
// size is the size of the file in bytes.
type FileHasher func(r io.ReaderAt, size int64) ([]byte, error)

var (
	fileHashersMu sync.RWMutex
	fileHashers   = map[string]func() FileHasher{}
)

// RegisterFileHasher registers a hash algorithm that cannot be expressed as a
// crypto.Hash under the given name. newFn is called for every calculation, so
// the returned FileHasher need not be safe for concurrent use.
// It is intended to be called from an init function. Registering the same name
// twice panics, as does registering a name that is handled as a crypto.Hash.
func RegisterFileHasher(name string, newFn func() FileHasher) {
	if newFn == nil {
		panic("hashcore: RegisterFileHasher with nil function for " + name)
	}
	if cryptoHashFromString(name) != 0 {
		panic("hashcore: RegisterFileHasher for crypto hash " + name)
	}
	fileHashersMu.Lock()
	defer fileHashersMu.Unlock()
	if _, dup := fileHashers[name]; dup {
		panic(fmt.Sprintf("hashcore: RegisterFileHasher called twice for %s", name))
	}
	fileHashers[name] = newFn
}

// Available reports whether an implementation of the algorithm is linked into
// the binary.
func (a *HashAlg) Available() bool {
	if a.fileHasher != nil {
		return true
	}
	return a.Alg.Available()
}

func NewDefaultHashAlg() *HashAlg {
	return NewHashAlg(crypto.SHA1)
}

func NewHashAlg(alg crypto.Hash) *HashAlg {
	algName := strings.ToLower(strings.ReplaceAll(alg.String(), "-", ""))
	hashAlg := &HashAlg{
		Alg:      alg,
		AlgName:  algName,
		AttrName: Xattr_prefix + "." + algName,
	}
	return hashAlg
}

// NewHashAlgFromString returns the algorithm of the given name, or nil if the
// name is neither sha1, sha256, sha512 nor registered with RegisterFileHasher.
func NewHashAlgFromString(algName string) *HashAlg {
	if alg := cryptoHashFromString(algName); alg != 0 {
		return NewHashAlg(alg)
	}

	fileHashersMu.RLock()
	newFn, ok := fileHashers[algName]
	fileHashersMu.RUnlock()
	if !ok {
		return nil
	}
	return &HashAlg{
		AlgName:    algName,
		AttrName:   Xattr_prefix + "." + algName,
		fileHasher: newFn,
	}
}

func cryptoHashFromString(algName string) crypto.Hash {
	switch algName {
	case "sha1":
		return crypto.SHA1
	case "sha256":
		return crypto.SHA256
	case "sha512":
		return crypto.SHA512
	}
	return 0
}

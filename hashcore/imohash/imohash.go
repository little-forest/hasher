/*
Copyright © 2026 Yusuke KOMORI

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

// Package imohash registers the "imohash" algorithm with hashcore.
//
// Import it for its side effect:
//
//	import _ "github.com/little-forest/hasher/hashcore/imohash"
//
// imohash (https://github.com/kalafut/imohash) samples the beginning, middle
// and end of files of 128KiB or larger instead of reading them entirely. Files
// that differ only outside the samples get the same hash value, so it must not
// be used to verify file contents.
package imohash

import (
	"io"

	"github.com/kalafut/imohash"
	"github.com/little-forest/hasher/hashcore"
)

// Name is the algorithm name registered with hashcore.
const Name = "imohash"

func init() {
	hashcore.RegisterFileHasher(Name, newFileHasher)
}

func newFileHasher() hashcore.FileHasher {
	// An ImoHash resets its internal state on every call, so a new one is
	// created for every calculation.
	imo := imohash.New()
	return func(r io.ReaderAt, size int64) ([]byte, error) {
		sum, err := imo.SumSectionReader(io.NewSectionReader(r, 0, size))
		if err != nil {
			return nil, err
		}
		return sum[:], nil
	}
}

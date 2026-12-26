package hashcore

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

// hashcore itself registers no FileHasher: "imohash" is only available to
// programs that import hashcore/imohash.
func TestNewHashAlgFromString_imohashNotRegistered(t *testing.T) {
	assert.Nil(t, NewHashAlgFromString("imohash"))
}

func TestRegisterFileHasher(t *testing.T) {
	const name = "testalg-register"
	RegisterFileHasher(name, func() FileHasher {
		return func(r io.ReaderAt, size int64) ([]byte, error) {
			return []byte{byte(size)}, nil
		}
	})

	alg := NewHashAlgFromString(name)
	if assert.NotNil(t, alg) {
		assert.Equal(t, name, alg.AlgName)
		assert.Equal(t, "user.hasher."+name, alg.AttrName)
		assert.True(t, alg.Available())
	}

	assert.Panics(t, func() {
		RegisterFileHasher(name, func() FileHasher { return nil })
	}, "registering the same name twice")
	assert.Panics(t, func() {
		RegisterFileHasher("sha1", func() FileHasher { return nil })
	}, "registering a crypto hash name")
}

func TestHashAlgAvailable_crypto(t *testing.T) {
	assert.True(t, NewDefaultHashAlg().Available())
}

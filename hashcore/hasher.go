package hashcore

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"time"
)

const hashBufSize = 256 * 1024

const Xattr_prefix = "user.hasher"

// File size when hash is updated
const Xattr_size = Xattr_prefix + ".size"

// File modification time when hash is updated
const Xattr_modifiedTime = Xattr_prefix + ".mtime"

// Time of hash update
const Xattr_hashCheckedTime = Xattr_prefix + ".htime"

// UpdateHashStictly updates specified file's hash value.
// Returns an UpdateError if the update of an attribute fails.
//
//	changed : bool
//	hash value : *Hash
//	error : error
func UpdateHashStrictly(path string, alg *HashAlg, forceUpdate bool) (bool, *Hash, error) {
	file, err := OpenFile(path)
	if err != nil {
		return false, nil, err
	}
	// nolint:errcheck
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return false, nil, err
	}
	size := fmt.Sprint(info.Size())
	modTime := strconv.FormatInt(info.ModTime().UnixNano(), 10)

	// If the recorded file size and modtime match the current ones, the
	// contents are considered unchanged.
	contentChanged := GetXattr(file, Xattr_size) != size ||
		GetXattr(file, Xattr_modifiedTime) != modTime

	curHash := GetXattr(file, alg.AttrName)
	if curHash != "" {
		// check if existing hash value is valid
		if !forceUpdate && !contentChanged {
			if hash, err := NewHashFromString(path, alg, curHash, info.ModTime().Unix()); err == nil {
				// update only checked time
				var updateErr error
				if e := updateHashCheckedTime(file); e != nil {
					updateErr = NewUpdateError(e)
				}
				return false, hash, updateErr
			}
		}
	}

	// do calculate hash value
	hash, err := CalcHash(path, alg)
	if err != nil {
		return false, nil, err
	}

	// update attributes
	if contentChanged {
		// size and mtime are shared by all algorithms. Updating them would make
		// stale hash values of other algorithms look valid, so remove those first.
		if err := removeOtherHashXattrs(file, alg.AttrName); err != nil {
			return true, hash, NewUpdateError(err)
		}
	}
	if err := SetXattr(file, alg.AttrName, hash.String()); err != nil {
		return true, hash, NewUpdateError(err)
	}
	if err := updateHashCheckedTime(file); err != nil {
		return true, hash, NewUpdateError(err)
	}
	if err := SetXattr(file, Xattr_size, size); err != nil {
		return true, hash, NewUpdateError(err)
	}
	if err := SetXattr(file, Xattr_modifiedTime, modTime); err != nil {
		return true, hash, NewUpdateError(err)
	}

	return true, hash, nil
}

func updateHashCheckedTime(f *os.File) error {
	htime := strconv.FormatInt(time.Now().UTC().UnixNano(), 10)
	if err := SetXattr(f, Xattr_hashCheckedTime, htime); err != nil {
		return err
	}
	return nil
}

func CalcHash(path string, hashAlg *HashAlg) (*Hash, error) {
	if !hashAlg.Available() {
		return nil, fmt.Errorf("no implementation")
	}

	r, err := OpenFile(path)
	if err != nil {
		return nil, err
	}
	// nolint:errcheck
	defer r.Close()

	if hashAlg.fileHasher != nil {
		info, err := r.Stat()
		if err != nil {
			return nil, err
		}
		value, err := hashAlg.fileHasher()(r, info.Size())
		if err != nil {
			return nil, err
		}
		return NewHash(path, hashAlg, value, info.ModTime().Unix()), nil
	}

	hash := hashAlg.Alg.New()
	if _, err := io.CopyBuffer(hash, r, make([]byte, hashBufSize)); err != nil {
		return nil, err
	}

	info, _ := os.Stat(path)

	return NewHash(path, hashAlg, hash.Sum(nil), info.ModTime().Unix()), nil
}

// Get hash value.
// This function will not check hash is updated.
// When given file's hash has not been calculated, it will return nil.
func GetHash(path string, alg *HashAlg) (*Hash, error) {
	file, err := OpenFile(path)
	if err != nil {
		return nil, err
	}
	// nolint:errcheck
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	curHash := GetXattr(file, alg.AttrName)
	if curHash != "" {
		hash, err := NewHashFromString(path, alg, curHash, info.ModTime().Unix())
		if err != nil {
			return nil, fmt.Errorf("invalid cached hash value for %s (%s): %w", path, alg.AttrName, err)
		}
		return hash, nil
	} else {
		return nil, nil
	}
}

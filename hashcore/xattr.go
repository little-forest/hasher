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
	"os"
	"strings"

	"github.com/pkg/xattr"
)

func GetXattr(file *os.File, attrName string) string {
	v, err := xattr.FGet(file, attrName)
	if err != nil {
		return ""
	}
	return string(v)
}

// xattrFSet and xattrFRemove are replaced in tests to observe attribute
// writes or make them fail at a chosen step. Production code never changes them.
var (
	xattrFSet    = xattr.FSet
	xattrFRemove = xattr.FRemove
)

func SetXattr(file *os.File, attrName string, value string) error {
	return xattrFSet(file, attrName, []byte(value))
}

func RemoveXattr(file *os.File, attrName string) error {
	return xattrFRemove(file, attrName)
}

func ClearXattr(file *os.File) error {
	return removeXattrsIf(file, func(attrName string) bool {
		return strings.HasPrefix(attrName, Xattr_prefix)
	})
}

// removeOtherHashXattrs removes the hash value attributes of every algorithm
// except the one named keepAttrName. Every attribute starting with
// "user.hasher." other than size, mtime and htime is a hash value attribute,
// including those of algorithms unknown to this build.
func removeOtherHashXattrs(file *os.File, keepAttrName string) error {
	return removeXattrsIf(file, func(attrName string) bool {
		if !strings.HasPrefix(attrName, Xattr_prefix+".") {
			return false
		}
		switch attrName {
		case keepAttrName, Xattr_size, Xattr_modifiedTime, Xattr_hashCheckedTime:
			return false
		}
		return true
	})
}

func removeXattrsIf(file *os.File, match func(attrName string) bool) error {
	attrNames, err := xattr.FList(file)
	if err != nil {
		return err
	}

	for _, attrName := range attrNames {
		if match(attrName) {
			if err := RemoveXattr(file, attrName); err != nil {
				return err
			}
		}
	}
	return nil
}

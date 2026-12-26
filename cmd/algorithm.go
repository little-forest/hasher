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
package cmd

import (
	// Register the implementations of the selectable algorithms.
	// They live here rather than in main.go so that the cmd tests, which drive
	// rootCmd without going through main, can select them too.
	_ "crypto/sha256"
	_ "crypto/sha512"
	"fmt"
	"strings"

	"github.com/little-forest/hasher/hashcore"
	_ "github.com/little-forest/hasher/hashcore/imohash"
	"github.com/spf13/cobra"
)

const Flag_root_Algorithm = "algorithm"

const defaultAlgorithm = "sha1"

// algorithmChoices lists the values accepted by --algorithm, in the order shown
// in the help and error messages.
var algorithmChoices = []string{"sha1", "sha256", "sha512", "imohash"}

var (
	algorithmName string
	// hashAlg is the algorithm selected by --algorithm.
	// It is set by validateAlgorithm before any subcommand runs.
	hashAlg *hashcore.HashAlg
)

// validateAlgorithm resolves --algorithm into hashAlg before any subcommand
// runs. Commands with SilenceErrors (compare, dirdiff) would not show the
// returned error, so for them it prints the error itself and returns errSilent.
func validateAlgorithm(cmd *cobra.Command, _ []string) error {
	alg := hashcore.NewHashAlgFromString(algorithmName)
	if alg == nil || !alg.Available() {
		cmd.SilenceUsage = true
		err := fmt.Errorf("unknown algorithm %q (choose from %s)",
			algorithmName, strings.Join(algorithmChoices, ", "))
		if cmd.SilenceErrors {
			printErr(cmd, err)
			return errSilent
		}
		return err
	}
	hashAlg = alg
	return nil
}

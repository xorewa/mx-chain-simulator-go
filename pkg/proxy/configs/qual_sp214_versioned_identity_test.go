//go:build drwa_qualification

package configs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

// A versioned replacement is not the admitted Git checkout. Independently
// derive its entire canonical module archive from the exact immutable Git
// tree and authenticate the actual expanded source directory against that
// archive. Matching a twelve-character pseudo-version alone is insufficient.
func qualSP214CheckVersionedSource(root, pin, fork string, selected qualSP214Module) error {
	if err := qualSP214CheckCommit(root, pin, true); err != nil {
		return err
	}
	effective := selected.effective()
	if selected.Replace == nil || effective.Path != fork || effective.Sum == "" || effective.GoModSum == "" || !filepath.IsAbs(effective.Dir) || !filepath.IsAbs(effective.GoMod) {
		return fmt.Errorf("missing admitted versioned replacement for %s", selected.Path)
	}
	revision, err := module.PseudoVersionRev(effective.Version)
	if err != nil || len(revision) != 12 || !strings.HasPrefix(pin, revision) {
		return fmt.Errorf("versioned replacement revision differs from admitted source for %s", selected.Path)
	}
	rawTime, err := qualSP214Git(root, "show", "-s", "--format=%ct", pin)
	if err != nil {
		return err
	}
	unixTime, err := strconv.ParseInt(strings.TrimSpace(string(rawTime)), 10, 64)
	versionTime, versionErr := module.PseudoVersionTime(effective.Version)
	if err != nil || versionErr != nil || !versionTime.Equal(time.Unix(unixTime, 0)) {
		return fmt.Errorf("versioned replacement timestamp differs from admitted source for %s", selected.Path)
	}
	for _, path := range []string{root, effective.Dir, effective.GoMod} {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path {
			return fmt.Errorf("noncanonical versioned source directory for %s", selected.Path)
		}
	}
	// The module graph uses the separately cached .mod file. Compare it
	// directly with the immutable Git blob, not only the expanded archive.
	gitMod, err := qualSP214Git(root, "show", pin+":go.mod")
	if err != nil {
		return err
	}
	selectedMod, err := os.ReadFile(effective.GoMod)
	if err != nil || !bytes.Equal(selectedMod, gitMod) {
		return fmt.Errorf("versioned module-file bytes differ from admitted Git source for %s", selected.Path)
	}
	modSum, err := dirhash.Hash1([]string{"go.mod"}, func(string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(gitMod)), nil
	})
	if err != nil || modSum != effective.GoModSum {
		return fmt.Errorf("versioned module-file checksum differs for %s", selected.Path)
	}
	archive, err := os.CreateTemp("", "sp214-admitted-module-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	err = modzip.CreateFromVCS(archive, module.Version{Path: effective.Path, Version: effective.Version}, root, pin, "")
	closeErr := archive.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	archiveSum, err := dirhash.HashZip(archive.Name(), dirhash.Hash1)
	if err != nil || archiveSum != effective.Sum {
		return fmt.Errorf("versioned archive differs from admitted Git source for %s", selected.Path)
	}
	actualSum, err := dirhash.HashDir(effective.Dir, effective.Path+"@"+effective.Version, dirhash.Hash1)
	if err != nil || actualSum != archiveSum {
		return fmt.Errorf("versioned module source bytes differ for %s", selected.Path)
	}
	return nil
}

func (in qualSP214CaseInputs) checkNativeSelection(simulator, node map[string]qualSP214Module) error {
	if in.simWork != "off" {
		return qualSP214CheckNativeSelection(in.node, os.Getenv("SP214_COMMON_COMMIT"), simulator, node)
	}
	for _, name := range qualSP214NativeModules {
		a, aOK := simulator[name]
		b, bOK := node[name]
		if !aOK || !bOK {
			return fmt.Errorf("missing effective native graph entry for %s", name)
		}
		if name == qualSP214NodeModule {
			// Node's standalone graph describes its main module, while the
			// simulator's graph describes the immutable published replacement.
			// The archive/source check below proves their equivalence.
			if b.Path != name || b.Replace != nil || b.Version != "" || b.Dir != in.node {
				return fmt.Errorf("effective node differs from admitted config source")
			}
			continue
		}
		if a.effectiveIdentity() != b.effectiveIdentity() || a.effective().Dir != b.effective().Dir || a.effective().Sum != b.effective().Sum ||
			a.effective().GoMod != b.effective().GoMod || a.effective().GoModSum != b.effective().GoModSum {
			return fmt.Errorf("effective native graph disagrees for %s", name)
		}
	}
	vm := simulator[qualSP214VMModule].effective()
	if vm.Path != qualSP214VMModule || vm.Version != qualSP214VMVersion || vm.Sum == "" || !filepath.IsAbs(vm.Dir) {
		return fmt.Errorf("VM must be the admitted versioned module %s", qualSP214VMVersion)
	}
	if err := qualSP214CheckVersionedSource(in.node, in.pin, "github.com/xorewa/mx-chain-go", simulator[qualSP214NodeModule]); err != nil {
		return err
	}
	return qualSP214CheckVersionedSource(os.Getenv("SP214_COMMON_SOURCE"), os.Getenv("SP214_COMMON_COMMIT"),
		"github.com/xorewa/mx-chain-vm-common-go", simulator[qualSP214CommonModule])
}

func qualSP214CheckStandaloneLocks(root, prefix string) error {
	if _, err := qualSP214CheckFile(filepath.Join(root, "go.mod"), os.Getenv(prefix+"_WORKSPACE_SHA256")); err != nil {
		return err
	}
	_, err := qualSP214CheckFile(filepath.Join(root, "go.sum"), os.Getenv(prefix+"_WORKSPACE_SUM_SHA256"))
	return err
}

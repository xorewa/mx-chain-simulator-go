package configs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

// QualificationConfigPin is an independently selected versioned module and
// configuration tree identity. TreeSum uses Go's existing Hash1 format.
type QualificationConfigPin struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Sum     string `json:"sum"`
	TreeSum string `json:"tree_sum"`
}

type QualificationConfigManifest struct {
	Node  QualificationConfigPin `json:"node"`
	Proxy QualificationConfigPin `json:"proxy"`
}

// QualificationConfigTreeReceipt identifies a compiled module and its
// independently pinned local input tree without exposing paths or file values.
type QualificationConfigTreeReceipt struct {
	ModulePathSHA256 string `json:"module_path_sha256"`
	ModuleVersion    string `json:"module_version"`
	ModuleSum        string `json:"module_sum"`
	TreeSum          string `json:"tree_sum"`
	FileCount        int    `json:"file_count"`
}

// QualificationConfigInspection is read-only input binding, not a claim
// that a simulator or its native configuration loader has run.
type QualificationConfigInspection struct {
	ManifestSHA256 string                         `json:"manifest_sha256"`
	Node           QualificationConfigTreeReceipt `json:"node"`
	Proxy          QualificationConfigTreeReceipt `json:"proxy"`
}

type qualificationConfigInputs struct {
	pins        QualificationConfigManifest
	node, proxy map[string][]byte
}

// InspectQualificationConfigs uses exactly the same independent manifest,
// compiled module and local tree checks as staging, without creating output.
func InspectQualificationConfigs(info *debug.BuildInfo, manifest []byte, manifestSHA256, nodeSource, proxySource string) (QualificationConfigInspection, error) {
	inputs, err := readQualificationConfigInputs(info, manifest, manifestSHA256, nodeSource, proxySource)
	if err != nil {
		return QualificationConfigInspection{}, err
	}
	return inspectionForInputs(inputs, manifestSHA256), nil
}

func inspectionForInputs(inputs qualificationConfigInputs, manifestSHA256 string) QualificationConfigInspection {
	return QualificationConfigInspection{
		ManifestSHA256: manifestSHA256,
		Node:           qualificationTreeReceipt(inputs.pins.Node, len(inputs.node)),
		Proxy:          qualificationTreeReceipt(inputs.pins.Proxy, len(inputs.proxy)),
	}
}

func qualificationTreeReceipt(pin QualificationConfigPin, count int) QualificationConfigTreeReceipt {
	pathDigest := sha256.Sum256([]byte(pin.Path))
	return QualificationConfigTreeReceipt{
		ModulePathSHA256: hex.EncodeToString(pathDigest[:]),
		ModuleVersion:    pin.Version,
		ModuleSum:        pin.Sum,
		TreeSum:          pin.TreeSum,
		FileCount:        count,
	}
}

func readQualificationConfigInputs(info *debug.BuildInfo, manifest []byte, manifestSHA256, nodeSource, proxySource string) (qualificationConfigInputs, error) {
	var none qualificationConfigInputs
	digest := sha256.Sum256(manifest)
	if manifestSHA256 != hex.EncodeToString(digest[:]) {
		return none, fmt.Errorf("qualification configuration manifest digest differs")
	}
	var pins QualificationConfigManifest
	decoder := json.NewDecoder(bytes.NewReader(manifest))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&pins); err != nil {
		return none, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return none, fmt.Errorf("qualification manifest must contain one document")
	}
	if err := checkQualificationModule(info, "github.com/multiversx/mx-chain-go", pins.Node); err != nil {
		return none, err
	}
	if err := checkQualificationModule(info, "github.com/multiversx/mx-chain-proxy-go", pins.Proxy); err != nil {
		return none, err
	}
	node, err := readPinnedQualificationTree(nodeSource, pins.Node.TreeSum)
	if err != nil {
		return none, fmt.Errorf("node configuration: %w", err)
	}
	proxy, err := readPinnedQualificationTree(proxySource, pins.Proxy.TreeSum)
	if err != nil {
		return none, fmt.Errorf("proxy configuration: %w", err)
	}
	return qualificationConfigInputs{pins: pins, node: node, proxy: proxy}, nil
}

// StageQualificationConfigs prepares both pinned local configuration trees.
// It neither starts a simulator nor invokes the ordinary configuration fetcher.
// The caller must independently select/admit the manifest and its SHA-256.
func StageQualificationConfigs(info *debug.BuildInfo, manifest []byte, manifestSHA256, nodeSource, proxySource, target string) (resultErr error) {
	inputs, err := readQualificationConfigInputs(info, manifest, manifestSHA256, nodeSource, proxySource)
	if err != nil {
		return err
	}
	// Reserve only a fresh output root; never replace an existing directory or
	// modify either input tree.
	if err = checkQualificationOutput(nodeSource, proxySource, target); err != nil {
		return err
	}
	if err = os.Mkdir(target, 0700); err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			resultErr = errors.Join(resultErr, os.RemoveAll(target))
		}
	}()
	for _, role := range []struct {
		name  string
		files map[string][]byte
	}{{"node", inputs.node}, {"proxy", inputs.proxy}} {
		root := filepath.Join(target, role.name)
		if err = os.Mkdir(root, 0700); err != nil {
			return err
		}
		for rel, body := range role.files {
			dest := filepath.Join(root, filepath.FromSlash(rel))
			if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
				return err
			}
			if err = os.WriteFile(dest, body, 0600); err != nil {
				return err
			}
		}
	}
	complete = true
	return nil
}

func checkQualificationModule(info *debug.BuildInfo, path string, pin QualificationConfigPin) error {
	if info == nil || pin.Path == "" || pin.Version == "" || pin.Sum == "" || pin.TreeSum == "" {
		return fmt.Errorf("missing qualification module identity: %s", path)
	}
	var selected *debug.Module
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != path {
			continue
		}
		if selected != nil {
			return fmt.Errorf("ambiguous qualification module identity: %s", path)
		}
		selected = dep
	}
	if selected == nil {
		return fmt.Errorf("missing compiled module: %s", path)
	}
	if selected.Replace != nil {
		selected = selected.Replace
	}
	if selected.Path != pin.Path || selected.Version != pin.Version || selected.Sum != pin.Sum {
		return fmt.Errorf("compiled module differs from selected qualification identity: %s", path)
	}
	return nil
}

func checkQualificationOutput(node, proxy, target string) error {
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return err
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return err
	}
	for _, source := range []string{node, proxy} {
		canonical, err := filepath.EvalSymlinks(source)
		if err != nil {
			return err
		}
		canonical, err = filepath.Abs(canonical)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(canonical, parent)
		if err != nil {
			return err
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return fmt.Errorf("qualification output must not change a pinned input tree")
		}
	}
	return nil
}

func readPinnedQualificationTree(root, expected string) (map[string][]byte, error) {
	anchor, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer anchor.Close()
	files := make(map[string][]byte)
	dirs := make(map[string]bool)
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			dirs[rel] = false
			return nil
		}
		if !entry.Type().IsRegular() || rel == "." || strings.Contains(rel, "\n") {
			return fmt.Errorf("unsupported qualification config member")
		}
		body, err := anchor.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		files[rel] = body
		for parent := filepath.ToSlash(filepath.Dir(rel)); ; parent = filepath.ToSlash(filepath.Dir(parent)) {
			dirs[parent] = true
			if parent == "." {
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, populated := range dirs {
		if !populated {
			return nil, fmt.Errorf("empty qualification config directory")
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("empty qualification config tree")
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sum, err := dirhash.Hash1(names, func(name string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(files[name])), nil })
	if err != nil {
		return nil, err
	}
	if sum != expected {
		return nil, fmt.Errorf("qualification configuration tree digest differs")
	}
	return files, nil
}

package configs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

const (
	qualSP214ReviewedParent    = "665cc63a7016682e0aec40dae443191c9bb15551"
	qualSP214ReviewedPublicSHA = "4545beffe78770b3a8c6d24eefffd7652d1d89f3a0ba2a2588529e81ba5eb2ab"
	qualSP214ReviewedNativeSHA = "a8f7cd04f6a2165f3a51eceaef559d57627c52b3b6e2565f74b4a6155755b1e4"
)

// Exact-candidate oracle binding remains the default. The coordinator may
// explicitly request a comparison against the immutable reviewed parent
// oracle for this single test-harness repair. Bind both identities; this
// does not grant independent admission of a successor or change the oracle.
func qualSP214OracleBasis(digest, reviewedDigest string) (string, string, error) {
	candidate := os.Getenv("SP214_SIMULATOR_COMMIT")
	sourceSum := os.Getenv("SP214_SIMULATOR_SOURCE_SUM")
	parent := os.Getenv("SP214_REFERENCE_ORACLE_COMMIT")
	if parent == "" {
		return candidate, sourceSum, nil
	}
	if parent != qualSP214ReviewedParent || digest != reviewedDigest {
		return "", "", fmt.Errorf("reference oracle is not the exact reviewed parent artifact")
	}
	root := os.Getenv("SP214_SIMULATOR_SOURCE")
	if err := qualSP214CheckCommit(root, candidate, true); err != nil {
		return "", "", err
	}
	parents, err := qualSP214Git(root, "show", "-s", "--format=%P", candidate)
	if err != nil || strings.TrimSpace(string(parents)) != parent {
		return "", "", fmt.Errorf("reference oracle requires the exact direct successor")
	}
	signature, err := qualSP214Git(root, "show", "-s", "--format=%G?", candidate)
	if err != nil || strings.TrimSpace(string(signature)) != "G" {
		return "", "", fmt.Errorf("reference oracle requires a verified signed successor")
	}
	tree, err := qualSP214Git(root, "rev-parse", candidate+"^{tree}")
	if err != nil || strings.TrimSpace(string(tree)) != os.Getenv("SP214_REFERENCE_CANDIDATE_TREE") {
		return "", "", fmt.Errorf("reference oracle successor tree differs")
	}
	delta, err := qualSP214Git(root, "diff", "--no-ext-diff", "--no-color", "--binary", parent, candidate, "--")
	if err != nil || len(delta) == 0 || qualSP214PublicSHA256(delta) != os.Getenv("SP214_REFERENCE_DELTA_SHA256") {
		return "", "", fmt.Errorf("reference oracle successor test delta differs")
	}
	names, err := qualSP214Git(root, "diff", "--name-only", "-z", parent, candidate, "--")
	if err != nil {
		return "", "", err
	}
	allowed := map[string]bool{
		"pkg/proxy/configs/qual_sp214_cli_binding_test.go":     true,
		"pkg/proxy/configs/qual_sp214_oracle_basis_test.go":    true,
		"pkg/proxy/configs/qual_sp214_public_oracle_test.go":   true,
		"pkg/proxy/configs/qual_sp214_native_assembly_test.go": true,
		"pkg/proxy/configs/qual_sp214_g1703_oracle_test.go":    true,
	}
	for _, name := range strings.Split(strings.TrimSuffix(string(names), "\x00"), "\x00") {
		if !allowed[name] {
			return "", "", fmt.Errorf("reference oracle delta outside scoped test harness: %s", name)
		}
		delete(allowed, name)
	}
	if len(allowed) != 0 {
		return "", "", fmt.Errorf("reference oracle delta is not the scoped harness repair")
	}
	// Compare the independently admitted reference hash with its immutable Git
	// tree, not with the successor or a caller-supplied checkout.
	parentSum, err := qualSP214CommittedSourceSum(root, parent)
	if err != nil || parentSum != os.Getenv("SP214_REFERENCE_ORACLE_SOURCE_SUM") {
		return "", "", fmt.Errorf("reference oracle parent source bytes differ")
	}
	candidateSum, err := qualSP214CommittedSourceSum(root, candidate)
	if err != nil || candidateSum != sourceSum {
		return "", "", fmt.Errorf("reference oracle candidate source bytes differ")
	}
	return parent, parentSum, nil
}

func qualSP214CommittedSourceSum(root, commit string) (string, error) {
	raw, err := qualSP214Git(root, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return "", err
	}
	objects := make(map[string]string)
	names := []string{}
	for _, row := range bytes.Split(raw, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		parts := bytes.SplitN(row, []byte{'\t'}, 2)
		if len(parts) != 2 {
			return "", fmt.Errorf("invalid reference tree")
		}
		meta := strings.Fields(string(parts[0]))
		if len(meta) != 3 || meta[1] != "blob" || (meta[0] != "100644" && meta[0] != "100755") {
			return "", fmt.Errorf("unsupported reference tree entry")
		}
		name := string(parts[1])
		names = append(names, name)
		objects[name] = meta[2]
	}
	return dirhash.Hash1(names, func(name string) (io.ReadCloser, error) {
		body, err := qualSP214Git(root, "cat-file", "blob", objects[name])
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(body)), nil
	})
}

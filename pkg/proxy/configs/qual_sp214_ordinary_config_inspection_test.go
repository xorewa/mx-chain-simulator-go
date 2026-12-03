package configs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// Tiny ordinary text-tree specimen; expected Hash1 constants were derived
// independently from sorted name/content-digest lines. The same checked
// input feeds both inspection and the existing offline staging operation.
func TestQualSP214OrdinaryQualificationInspectionParity(t *testing.T) {
	root := t.TempDir()
	node := filepath.Join(root, "node")
	proxy := filepath.Join(root, "proxy")
	require.NoError(t, os.MkdirAll(filepath.Join(node, "nested"), 0700))
	require.NoError(t, os.Mkdir(proxy, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(node, "a.toml"), []byte("ordinary = 1\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(node, "nested", "b.txt"), []byte("example\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(proxy, "proxy.toml"), []byte("ordinary = 2\n"), 0600))

	pins := QualificationConfigManifest{
		Node: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-go", Version: "v1.0.0", Sum: "fixture-node-sum",
			TreeSum: "h1:oeRaQah3BJonSHUqwDXUaIvgXFXj6Y8dqjcwfkcN7VY="},
		Proxy: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "fixture-proxy-sum",
			TreeSum: "h1:C0Nk9o/YfW+I62VRXc4iDDddpujNWiVQa6duDYj6kX0="},
	}
	manifest, err := json.Marshal(pins)
	require.NoError(t, err)
	digest := sha256.Sum256(manifest)
	manifestHash := hex.EncodeToString(digest[:])
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: pins.Node.Path, Version: pins.Node.Version, Sum: pins.Node.Sum},
		{Path: pins.Proxy.Path, Version: pins.Proxy.Version, Sum: pins.Proxy.Sum},
	}}
	nodePathSum, proxyPathSum := sha256.Sum256([]byte(pins.Node.Path)), sha256.Sum256([]byte(pins.Proxy.Path))
	want := QualificationConfigInspection{ManifestSHA256: manifestHash,
		Node: QualificationConfigTreeReceipt{ModulePathSHA256: hex.EncodeToString(nodePathSum[:]), ModuleVersion: "v1.0.0",
			ModuleSum: "fixture-node-sum", TreeSum: pins.Node.TreeSum, FileCount: 2},
		Proxy: QualificationConfigTreeReceipt{ModulePathSHA256: hex.EncodeToString(proxyPathSum[:]), ModuleVersion: "v1.0.0",
			ModuleSum: "fixture-proxy-sum", TreeSum: pins.Proxy.TreeSum, FileCount: 1},
	}
	before, err := os.ReadDir(root)
	require.NoError(t, err)
	got, err := InspectQualificationConfigs(info, manifest, manifestHash, node, proxy)
	require.NoError(t, err)
	require.Equal(t, want, got)
	after, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Equal(t, before, after)
	target := filepath.Join(root, "staged")
	require.NoError(t, StageQualificationConfigs(info, manifest, manifestHash, node, proxy, target))
	again, err := InspectQualificationConfigs(info, manifest, manifestHash, filepath.Join(target, "node"), filepath.Join(target, "proxy"))
	require.NoError(t, err)
	require.Equal(t, want, again)

	// A missing ordinary input directory gives no inspection receipt.
	missing := filepath.Join(root, "missing")
	unavailable, err := InspectQualificationConfigs(info, manifest, manifestHash, missing, proxy)
	require.ErrorContains(t, err, "node configuration")
	require.Empty(t, unavailable)

	// A normal unavailable output parent must not change either input.
	badTarget := filepath.Join(missing, "staged")
	require.Error(t, StageQualificationConfigs(info, manifest, manifestHash, node, proxy, badTarget))
	require.NoDirExists(t, missing)
	final, err := InspectQualificationConfigs(info, manifest, manifestHash, node, proxy)
	require.NoError(t, err)
	require.Equal(t, want, final)

	// Ordinary Linux path-length I/O failure: the fresh output root fits
	// PATH_MAX but a role directory does not. Staging owns that new root
	// and must remove its incomplete output, preserving both source trees.
	const targetLength = 4094
	parent := filepath.Join(root, "long-output")
	for targetLength-len(parent)-1 > 255 {
		parent = filepath.Join(parent, strings.Repeat("d", 200))
	}
	require.NoError(t, os.MkdirAll(parent, 0700))
	longTarget := filepath.Join(parent, strings.Repeat("t", targetLength-len(parent)-1))
	require.Len(t, longTarget, targetLength)
	err = StageQualificationConfigs(info, manifest, manifestHash, node, proxy, longTarget)
	require.True(t, errors.Is(err, syscall.ENAMETOOLONG), "ordinary output path is too long")
	_, err = os.Stat(longTarget)
	require.ErrorIs(t, err, os.ErrNotExist)
	unchanged, err := InspectQualificationConfigs(info, manifest, manifestHash, node, proxy)
	require.NoError(t, err)
	require.Equal(t, want, unchanged)
}

package configs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/dirhash"
)

func TestQualificationConfigLocalTrees(t *testing.T) {
	node, proxy := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(node, "nested"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(node, "nested", "config.toml"), []byte("name = 'node'\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(proxy, "config.toml"), []byte("name = 'proxy'\n"), 0600))
	nodeHash, err := dirhash.HashDir(node, "", dirhash.Hash1)
	require.NoError(t, err)
	proxyHash, err := dirhash.HashDir(proxy, "", dirhash.Hash1)
	require.NoError(t, err)
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: "example.test/node", Version: "v1.0.0", Sum: "h1:synthetic-node"}},
		{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "h1:synthetic-proxy"},
	}}
	pins := QualificationConfigManifest{Node: QualificationConfigPin{Path: "example.test/node", Version: "v1.0.0", Sum: "h1:synthetic-node", TreeSum: nodeHash}, Proxy: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "h1:synthetic-proxy", TreeSum: proxyHash}}
	manifest, err := json.Marshal(pins)
	require.NoError(t, err)
	h := sha256.Sum256(manifest)
	digest := hex.EncodeToString(h[:])
	target := filepath.Join(t.TempDir(), "qualification")
	require.NoError(t, StageQualificationConfigs(info, manifest, digest, node, proxy, target))
	for role, want := range map[string]string{"node": nodeHash, "proxy": proxyHash} {
		got, e := dirhash.HashDir(filepath.Join(target, role), "", dirhash.Hash1)
		require.NoError(t, e)
		require.Equal(t, want, got)
	}
	require.Error(t, StageQualificationConfigs(info, manifest, digest, node, proxy, target))
	got, err := os.ReadFile(filepath.Join(target, "node", "nested", "config.toml"))
	require.NoError(t, err)
	require.Equal(t, "name = 'node'\n", string(got))
	invalid := filepath.Join(t.TempDir(), "not-created")
	require.Error(t, StageQualificationConfigs(info, manifest, "bad-digest", node, proxy, invalid))
	require.NoDirExists(t, invalid)
	require.NoError(t, os.WriteFile(filepath.Join(proxy, "config.toml"), []byte("name = 'different ordinary fixture'\n"), 0600))
	require.Error(t, StageQualificationConfigs(info, manifest, digest, node, proxy, invalid))
	require.NoDirExists(t, invalid)
}

func TestQualificationConfigManifestAndTreeErrors(t *testing.T) {
	node, proxy := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(node, "config.toml"), []byte("id = 'node'\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(proxy, "config.toml"), []byte("id = 'proxy'\n"), 0600))
	nodeHash, err := dirhash.HashDir(node, "", dirhash.Hash1)
	require.NoError(t, err)
	proxyHash, err := dirhash.HashDir(proxy, "", dirhash.Hash1)
	require.NoError(t, err)
	nodePin := QualificationConfigPin{Path: "example.test/node", Version: "v1.0.0", Sum: "h1:synthetic", TreeSum: nodeHash}
	proxyPin := QualificationConfigPin{Path: "example.test/proxy", Version: "v1.0.0", Sum: "h1:synthetic", TreeSum: proxyHash}
	nodeDep := &debug.Module{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: nodePin.Path, Version: nodePin.Version, Sum: nodePin.Sum}}
	proxyDep := &debug.Module{Path: "github.com/multiversx/mx-chain-proxy-go", Replace: &debug.Module{Path: proxyPin.Path, Version: proxyPin.Version, Sum: proxyPin.Sum}}
	info := &debug.BuildInfo{Deps: []*debug.Module{nil, nodeDep, proxyDep}}
	raw, err := json.Marshal(QualificationConfigManifest{Node: nodePin, Proxy: proxyPin})
	require.NoError(t, err)
	digest := func(body []byte) string { h := sha256.Sum256(body); return hex.EncodeToString(h[:]) }
	fresh := filepath.Join(t.TempDir(), "fresh")
	for _, body := range [][]byte{[]byte("{"), append(append([]byte(nil), raw...), []byte(" {}")...)} {
		require.Error(t, StageQualificationConfigs(info, body, digest(body), node, proxy, fresh))
		require.NoDirExists(t, fresh)
	}
	for _, tc := range []struct {
		name string
		run  func() error
	}{
		{"missing build identity", func() error {
			return StageQualificationConfigs(nil, raw, digest(raw), node, proxy, fresh)
		}},
		{"missing compiled proxy module", func() error {
			return StageQualificationConfigs(&debug.BuildInfo{Deps: []*debug.Module{nodeDep}}, raw, digest(raw), node, proxy, fresh)
		}},
		{"missing input tree", func() error {
			return StageQualificationConfigs(info, raw, digest(raw), filepath.Join(t.TempDir(), "missing"), proxy, fresh)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var refusal error
			require.NotPanics(t, func() { refusal = tc.run() })
			require.Error(t, refusal)
		})
	}
	require.Error(t, StageQualificationConfigs(info, raw, digest(raw), node, proxy, filepath.Join(node, "fresh")))
	require.NoDirExists(t, filepath.Join(node, "fresh"))
	require.NoDirExists(t, fresh)
	require.Error(t, checkQualificationModule(&debug.BuildInfo{Deps: []*debug.Module{nodeDep, nodeDep}}, nodeDep.Path, nodePin))
	changed := nodePin
	changed.Version = "v2.0.0"
	require.Error(t, checkQualificationModule(info, nodeDep.Path, changed))
	require.Error(t, checkQualificationOutput(node, proxy, filepath.Join(t.TempDir(), "missing", "fresh")))
	require.Error(t, checkQualificationOutput(filepath.Join(t.TempDir(), "missing"), proxy, fresh))
	empty := t.TempDir()
	_, err = readPinnedQualificationTree(empty, nodeHash)
	require.Error(t, err)
	require.NotPanics(t, func() {
		_, err = readPinnedQualificationTree(filepath.Join(t.TempDir(), "missing"), nodeHash)
	})
	require.Error(t, err)
}

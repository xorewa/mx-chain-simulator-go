package configs

import (
	"errors"
	"fmt"
	"github.com/multiversx/mx-chain-core-go/core"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	nativeConfigs "github.com/multiversx/mx-chain-go/node/chainSimulator/configs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

// UQ-06: the configuration source must follow the code actually selected by
// Go, including replacements. These are synthetic config bodies, not a profile.
func TestQualSP214NodeReplacementConfiguration(t *testing.T) {
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: "v1.11.12-0.20260925100659-38884820159e", Replace: &debug.Module{Path: "github.com/xorewa/mx-chain-go", Version: "v0.0.0-20261104070344-9e22a9f8a362"}}}}
	cloned, checked := "", ""
	git := &testscommon.GitFetcherStub{
		CloneCalled: func(repo, dir string) error {
			cloned = repo
			cfg := filepath.Join(dir, "cmd", "node", "config")
			require.NoError(t, os.MkdirAll(cfg, 0700))
			return os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("[Hasher]\nType = \"blake2b\"\n"), 0600)
		},
		CheckoutCalled: func(_ string, revision string) error { checked = revision; return nil },
	}
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, git)
	require.NoError(t, err)
	target := filepath.Join(t.TempDir(), "config")
	require.NoError(t, fetcher.FetchNodeConfigs(info, target))
	require.Equal(t, "https://github.com/xorewa/mx-chain-go", cloned)
	require.Equal(t, "9e22a9f8a362", checked)
	loaded, err := common.LoadMainConfig(filepath.Join(target, "config.toml"))
	require.NoError(t, err)
	require.Equal(t, "blake2b", loaded.Hasher.Type)
}

func TestQualSP214LocalNodeReplacementConfiguration(t *testing.T) {
	source := t.TempDir()
	cfg := filepath.Join(source, "cmd", "node", "config")
	require.NoError(t, os.MkdirAll(cfg, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("[Hasher]\nType = \"sha256\"\n"), 0600))
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: "v1.11.12-0.20260925100659-38884820159e", Replace: &debug.Module{Path: source}}}}
	git := &testscommon.GitFetcherStub{CloneCalled: func(string, string) error {
		t.Error("a local compiled replacement must not fetch a different node")
		return os.ErrNotExist
	}}
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, git)
	require.NoError(t, err)
	target := filepath.Join(t.TempDir(), "config")
	require.NoError(t, fetcher.FetchNodeConfigs(info, target))
	loaded, err := common.LoadMainConfig(filepath.Join(target, "config.toml"))
	require.NoError(t, err)
	require.Equal(t, "sha256", loaded.Hasher.Type)
}

func TestQualSP214MissingCompiledDependencyDeniesFetch(t *testing.T) {
	for _, info := range []*debug.BuildInfo{nil, {}, {Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go-extra", Version: "v1.0.0"}}}, {Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: "../unlocated-node"}}}}} {
		fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error {
			t.Error("unresolved code must not choose a configuration source")
			return nil
		}})
		require.NoError(t, err)
		require.Error(t, fetcher.FetchNodeConfigs(info, filepath.Join(t.TempDir(), "config")))
	}
}

// Opt-in source-bound smoke: native config assembly only, without a node,
// service, transaction, finality or restart claim. The caller pins this input.
func TestQualSP214SelectedNodeRuntimeConfiguration(t *testing.T) {
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	source := inputs.node
	source, err := filepath.Abs(source)
	require.NoError(t, err)
	codeFile, _ := runtime.FuncForPC(reflect.ValueOf(nativeConfigs.CreateChainSimulatorConfigs).Pointer()).FileLine(0)
	require.True(t, strings.HasPrefix(codeFile, source+string(filepath.Separator)), "actual native factory: %s", codeFile)
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error { t.Fatal("offline smoke must not fetch"); return nil }})
	require.NoError(t, err)
	copied := filepath.Join(t.TempDir(), "configs")
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: source}}}}
	require.NoError(t, fetcher.FetchNodeConfigs(info, copied))
	require.NoError(t, qualSP214AdmitNodeConfigs(inputs, copied))
	original, err := common.LoadMainConfig(filepath.Join(source, "cmd", "node", "config", "config.toml"))
	require.NoError(t, err)
	output, err := nativeConfigs.CreateChainSimulatorConfigs(nativeConfigs.ArgsChainSimulatorConfigs{
		NumOfShards: 1, OriginalConfigsPath: copied, TempDir: t.TempDir(), MinNodesPerShard: 1, ConsensusGroupSize: 1, MetaChainMinNodes: 1, MetaChainConsensusGroupSize: 1,
		RoundDurationInMillis: 6000, SupernovaRoundDurationInMillis: 600, RoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 20}, SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 200},
		AlterConfigsFunction: func(cfg *nodeConfig.Configs) { cfg.GeneralConfig.GeneralSettings.ChainID = "synthetic-sp214" },
	})
	require.NoError(t, err)
	require.Equal(t, "synthetic-sp214", output.Configs.GeneralConfig.GeneralSettings.ChainID)
	require.Equal(t, original.VirtualMachine, output.Configs.GeneralConfig.VirtualMachine)
	require.Equal(t, original.Hasher, output.Configs.GeneralConfig.Hasher)
	require.Equal(t, original.Marshalizer, output.Configs.GeneralConfig.Marshalizer)
	require.False(t, output.Configs.GeneralConfig.GeneralSettings.StartInEpochEnabled)
	require.NotEmpty(t, output.GasScheduleFilename)
	t.Logf("native_factory=%s vm=%+v gas=%s", codeFile, output.Configs.GeneralConfig.VirtualMachine, output.GasScheduleFilename)
}

func TestQualSP214FetchDoesNotDeleteAnotherCheckout(t *testing.T) {
	scratch := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	existing := filepath.Join(scratch, "repo")
	require.NoError(t, os.MkdirAll(existing, 0700))
	marker := filepath.Join(existing, "unrelated-source")
	require.NoError(t, os.WriteFile(marker, []byte("preserve"), 0600))
	var checkout string
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(_ string, dir string) error {
		checkout = dir
		cfg := filepath.Join(dir, "cmd", "node", "config")
		require.NoError(t, os.MkdirAll(cfg, 0700))
		return os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("[Hasher]\nType=\"blake2b\"\n"), 0600)
	}})
	require.NoError(t, err)
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: "v2.1.9"}}}
	require.NoError(t, fetcher.FetchNodeConfigs(info, filepath.Join(t.TempDir(), "configs")))
	retained, err := os.ReadFile(marker)
	require.NoError(t, err, "fetch may remove only its own temporary checkout")
	require.Equal(t, []byte("preserve"), retained)
	require.NotEqual(t, existing, checkout)
	_, err = os.Stat(checkout)
	require.True(t, os.IsNotExist(err), "owned scratch checkout must be released")
}

func TestQualSP214FailedFetchReleasesOnlyOwnedCheckout(t *testing.T) {
	for _, stage := range []string{"clone", "checkout", "copy"} {
		t.Run(stage, func(t *testing.T) {
			var checkout string
			fault := errors.New("synthetic fetch refusal")
			fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
				CloneCalled: func(_ string, dir string) error {
					checkout = dir
					if stage == "clone" {
						return fault
					}
					return nil
				},
				CheckoutCalled: func(string, string) error {
					if stage == "checkout" {
						return fault
					}
					return nil
				},
			})
			require.NoError(t, err)
			info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: "v2.1.9"}}}
			err = fetcher.FetchNodeConfigs(info, filepath.Join(t.TempDir(), "configs"))
			require.Error(t, err)
			if stage != "copy" {
				require.ErrorIs(t, err, fault)
			}
			require.NotEmpty(t, checkout)
			_, err = os.Stat(checkout)
			require.True(t, os.IsNotExist(err), "failed fetch retains no temporary checkout")
		})
	}
}

func TestQualSP214ConcurrentFetchesKeepTheirSelectedConfigs(t *testing.T) {
	var clones sync.WaitGroup
	clones.Add(2)
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
		CloneCalled: func(_ string, dir string) error {
			err := os.MkdirAll(filepath.Join(dir, "cmd", "node", "config"), 0700)
			clones.Done()
			clones.Wait()
			return err
		},
		CheckoutCalled: func(dir, revision string) error {
			return os.WriteFile(filepath.Join(dir, "cmd", "node", "config", "selected"), []byte(revision), 0600)
		},
	})
	require.NoError(t, err)
	root := t.TempDir()
	var workers sync.WaitGroup
	workers.Add(2)
	for _, revision := range []string{"v2.1.8", "v2.1.9"} {
		go func(revision string) {
			defer workers.Done()
			info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: revision}}}
			target := filepath.Join(root, revision)
			if err := fetcher.FetchNodeConfigs(info, target); err != nil {
				t.Error(err)
				return
			}
			actual, err := os.ReadFile(filepath.Join(target, "selected"))
			if err != nil {
				t.Error(err)
				return
			}
			if string(actual) != revision {
				t.Errorf("selected %s loaded %s", revision, actual)
			}
		}(revision)
	}
	workers.Wait()
}

func TestQualSP214RejectsNonDirectoryConfigTarget(t *testing.T) {
	for _, app := range []string{"node", "proxy"} {
		for _, nested := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/nested_%t", app, nested), func(t *testing.T) {
				marker := []byte("caller-owned file must remain untouched")
				file := filepath.Join(t.TempDir(), "config path with spaces")
				require.NoError(t, os.WriteFile(file, marker, 0600))
				target := file
				if nested {
					target = filepath.Join(file, "child")
				}
				exists, statErr := folderExists(target)
				require.Error(t, statErr)
				require.False(t, exists)
				fetches := 0
				f, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error { fetches++; return errors.New("unexpected configuration fetch") }})
				require.NoError(t, err)
				if app == "node" {
					err = f.FetchNodeConfigs(nil, target)
				} else {
					err = f.FetchProxyConfigs(nil, target)
				}
				require.Error(t, err, "a regular file or invalid parent is not an existing configuration directory")
				require.Zero(t, fetches)
				retained, readErr := os.ReadFile(file)
				require.NoError(t, readErr)
				require.Equal(t, marker, retained)
			})
		}
	}
}

func TestQualSP214FailedCopyDoesNotPublishPartialConfiguration(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("local_%t", local), func(t *testing.T) {
			source := t.TempDir()
			cfg := filepath.Join(source, "cmd", "node", "config")
			require.NoError(t, os.MkdirAll(cfg, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(cfg, "a-config.toml"), []byte("selected configuration"), 0600))
			require.NoError(t, os.Symlink(filepath.Join(source, "missing"), filepath.Join(cfg, "z-broken")))
			targetRoot := t.TempDir()
			marker := filepath.Join(targetRoot, "unrelated")
			require.NoError(t, os.WriteFile(marker, []byte("preserve"), 0600))
			target := filepath.Join(targetRoot, "configs")
			clones := 0
			f, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
				CloneCalled: func(_ string, dir string) error {
					clones++
					return copyFolderWithAllFiles(source, dir)
				},
			})
			require.NoError(t, err)
			dep := &debug.Module{Path: "github.com/multiversx/mx-chain-go", Version: "v2.1.9"}
			if local {
				dep.Replace = &debug.Module{Path: source}
			}
			info := &debug.BuildInfo{Deps: []*debug.Module{dep}}
			// For a remote checkout the failing link must survive clone, as real git
			// does; the stub's checkout prepares the same failing configuration.
			if !local {
				f.gitFetcher = &testscommon.GitFetcherStub{CloneCalled: func(_ string, dir string) error {
					clones++
					dest := filepath.Join(dir, "cmd", "node", "config")
					if err := os.MkdirAll(dest, 0700); err != nil {
						return err
					}
					if err := os.WriteFile(filepath.Join(dest, "a-config.toml"), []byte("selected configuration"), 0600); err != nil {
						return err
					}
					if _, err := os.Lstat(filepath.Join(cfg, "z-broken")); err == nil {
						return os.Symlink(filepath.Join(source, "missing"), filepath.Join(dest, "z-broken"))
					}
					return nil
				}}
			}
			require.Error(t, f.FetchNodeConfigs(info, target))
			_, err = os.Stat(target)
			require.True(t, os.IsNotExist(err), "failed copy must not become an apparently usable config directory")
			entries, err := os.ReadDir(targetRoot)
			require.NoError(t, err)
			require.Len(t, entries, 1, "failed staging must release only its own scratch")
			require.NoError(t, os.Remove(filepath.Join(cfg, "z-broken")))
			require.NoError(t, f.FetchNodeConfigs(info, target))
			raw, err := os.ReadFile(filepath.Join(target, "a-config.toml"))
			require.NoError(t, err)
			require.Equal(t, "selected configuration", string(raw))
			sourceInfo, err := os.Stat(cfg)
			require.NoError(t, err)
			targetInfo, err := os.Stat(target)
			require.NoError(t, err)
			require.Equal(t, sourceInfo.Mode().Perm(), targetInfo.Mode().Perm())
			require.NoError(t, os.WriteFile(filepath.Join(target, "caller-customization"), []byte("retained"), 0600))
			require.NoError(t, f.FetchNodeConfigs(nil, target))
			raw, err = os.ReadFile(filepath.Join(target, "caller-customization"))
			require.NoError(t, err)
			require.Equal(t, "retained", string(raw))
			raw, err = os.ReadFile(marker)
			require.NoError(t, err)
			require.Equal(t, "preserve", string(raw))
			if local {
				require.Zero(t, clones)
			} else {
				require.Equal(t, 2, clones)
			}
		})
	}
}

func TestQualSP214TrailingTargetSeparators(t *testing.T) {
	for _, suffix := range []string{string(filepath.Separator), string(filepath.Separator) + string(filepath.Separator), string(filepath.Separator) + "."} {
		t.Run(fmt.Sprintf("suffix_%q", suffix), func(t *testing.T) {
			source := t.TempDir()
			cfg := filepath.Join(source, "cmd", "node", "config")
			require.NoError(t, os.MkdirAll(cfg, 0751))
			require.NoError(t, os.Chmod(cfg, 0751))
			require.NoError(t, os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("selected"), 0600))
			target := filepath.Join(t.TempDir(), "config")
			f, e := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error { t.Fatal("local source must not fetch"); return nil }})
			require.NoError(t, e)
			info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: source}}}}
			require.NoError(t, f.FetchNodeConfigs(info, target+suffix))
			raw, e := os.ReadFile(filepath.Join(target, "config.toml"))
			require.NoError(t, e)
			require.Equal(t, "selected", string(raw))
			mode, e := os.Stat(target)
			require.NoError(t, e)
			require.Equal(t, os.FileMode(0751), mode.Mode().Perm())
		})
	}
}

func TestQualSP214RelativeReplacementRefusedEvenWhenPresent(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	cfg := filepath.Join(root, "relative-node", "cmd", "node", "config")
	require.NoError(t, os.MkdirAll(cfg, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("unbound relative source"), 0600))
	f, e := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error { t.Fatal("unresolved source must not fetch"); return nil }})
	require.NoError(t, e)
	target := filepath.Join(root, "target")
	require.Error(t, f.FetchNodeConfigs(&debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: "./relative-node"}}}}, target))
	_, e = os.Stat(target)
	require.True(t, os.IsNotExist(e))
}

func TestQualSP214PublishPreservesExistingEmptyDirectory(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.Chmod(source, 0751))
	require.NoError(t, os.Chmod(target, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(source, "config.toml"), []byte("do not overwrite"), 0600))
	before, e := os.Stat(target)
	require.NoError(t, e)
	require.Error(t, publishConfigFolder(source, target))
	after, e := os.Stat(target)
	require.NoError(t, e)
	require.True(t, os.SameFile(before, after))
	require.Equal(t, os.FileMode(0700), after.Mode().Perm())
	files, e := os.ReadDir(target)
	require.NoError(t, e)
	require.Empty(t, files)
}

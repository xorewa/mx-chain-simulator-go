package configs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	nativeVM "github.com/multiversx/mx-chain-go/vm"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/facade"
	nativeSimulator "github.com/multiversx/mx-chain-go/node/chainSimulator"
	nativeAPI "github.com/multiversx/mx-chain-go/node/chainSimulator/components/api"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

// UQ-06/G17.03: actual native factories and live-state isolation, not the
// configuration builder alone. All identities/bounds are synthetic test inputs.
// No HTTP/P2P service, broadcast transaction, DRWA admission or restart credit.
func TestQualSP214NativeFactoryLiveStateAssembly(t *testing.T) {
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	source := inputs.node
	require.True(t, filepath.IsAbs(source))
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(string, string) error { t.Fatal("local factory test must not fetch"); return nil }})
	require.NoError(t, err)
	// Exercise the same effective-source copier before entering native assembly.
	target := filepath.Join(t.TempDir(), "configs")
	require.NoError(t, fetcher.FetchNodeConfigs(&debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: source}}}}, target))
	require.NoError(t, qualSP214AdmitNodeConfigs(inputs, target))
	args := nativeSimulator.ArgsChainSimulator{
		TempDir: t.TempDir(), PathToInitialConfig: target, NumOfShards: 3, MinNodesPerShard: 1, MetaChainMinNodes: 1,
		InitialRound: 7, RoundDurationInMillis: 6000, SupernovaRoundDurationInMillis: 600,
		RoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 20}, SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 200},
		ApiInterface:              nativeAPI.NewNoApiInterface(),
		CreateBlockMaxTimePercent: 0.25,
		AlterConfigsFunction: func(c *nodeConfig.Configs) {
			c.GeneralConfig.GeneralSettings.ChainID = "synthetic-sp214-native"
			c.GeneralConfig.Hasher.Type = "sha256"
			// Explicit synthetic ordinary-ESDT activation, not a DRWA profile or
			// production default. The source config activates ESDT at epoch one.
			c.EpochConfig.EnableEpochs.ESDTEnableEpoch = 0
		},
	}
	for _, mode := range []string{"missing-config", "malformed-config"} {
		t.Run(mode, func(t *testing.T) {
			bad := args
			bad.TempDir = t.TempDir()
			bad.PathToInitialConfig = filepath.Join(t.TempDir(), "absent")
			if mode == "malformed-config" {
				bad.PathToInitialConfig = filepath.Join(t.TempDir(), "configs")
				require.NoError(t, copyFolderWithAllFiles(target, bad.PathToInitialConfig))
				require.NoError(t, os.WriteFile(filepath.Join(bad.PathToInitialConfig, "config.toml"), []byte("[broken"), 0600))
			}
			instance, e := nativeSimulator.NewChainSimulator(bad)
			require.Error(t, e)
			require.Nil(t, instance, "invalid config must reject before a native node can be published")
		})
	}
	simulator, err := nativeSimulator.NewChainSimulator(args)
	require.NoError(t, err)
	require.NotNil(t, simulator)
	t.Cleanup(simulator.Close)
	// Linux/amd64 is the pinned qualification host. Bind the actually mapped
	// C library to Go's selected VM module; a version string alone cannot do so.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	selectedVM, err := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "list", "-m", "-json", "github.com/multiversx/mx-chain-vm-go").Output()
	require.NoError(t, err)
	var module qualSP214Module
	require.NoError(t, json.Unmarshal(selectedVM, &module))
	if module.Replace != nil {
		module = *module.Replace
	}
	require.Equal(t, "v1.5.52", module.Version)
	require.True(t, filepath.IsAbs(module.Dir))
	library := filepath.Join(module.Dir, "wasmer2", "libvmexeccapi.so")
	maps, err := os.ReadFile("/proc/self/maps")
	require.NoError(t, err)
	mapped := false
	for _, line := range strings.Split(string(maps), "\n") {
		if strings.Contains(line, "libvmexeccapi.so") {
			require.True(t, strings.HasSuffix(line, " "+library), "foreign/deleted VM library mapping: %s", line)
			mapped = true
		}
	}
	require.True(t, mapped, "selected native VM library is not mapped")
	// Negative control for the actual startup boundary: the dry-run API has
	// no current root until the CLI's empty-block prelude. It must not mutate
	// live state or be credited as a successful simulation before that step.
	beforeNode := simulator.GetNodeHandler(0)
	beforeStore := beforeNode.GetStateComponents().AccountsAdapter()
	beforeRoot, err := beforeStore.RootHash()
	require.NoError(t, err)
	beforeJournal := beforeStore.JournalLen()
	beforeSender := simulator.GetInitialWalletKeys().BalanceWallets[0].Address.Bytes
	beforeAccount, err := beforeStore.GetExistingAccount(beforeSender)
	require.NoError(t, err)
	refused, err := beforeNode.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(&transaction.Transaction{
		Nonce: beforeAccount.GetNonce(), SndAddr: bytes.Clone(beforeSender), RcvAddr: bytes.Clone(beforeSender), Value: big.NewInt(1),
		GasPrice: beforeNode.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: 1000000, Version: core.InitialVersionOfTransaction, ChainID: []byte("synthetic-sp214-native"),
	})
	require.NoError(t, err)
	require.Equal(t, transaction.TxStatusFail, refused.Status)
	require.Contains(t, refused.FailReason, state.ErrNilRootHash.Error())
	afterRoot, err := beforeStore.RootHash()
	require.NoError(t, err)
	require.Equal(t, beforeRoot, afterRoot)
	require.Equal(t, beforeJournal, beforeStore.JournalLen())
	// The unchanged CLI initializes one empty block before exposing simulation
	// and query APIs. This is the same in-process prelude, not a submitted tx.
	require.NoError(t, simulator.GenerateBlocks(1))
	require.Len(t, simulator.GetRestAPIInterfaces(), 4)
	for _, address := range simulator.GetRestAPIInterfaces() {
		require.Equal(t, facade.DefaultRestPortOff, address)
	}
	probe := []byte("independent-sp214-hasher-probe")
	expectedHash := sha256.Sum256(probe)
	type storeView struct {
		root    []byte
		journal int
	}
	stores := []state.AccountsAdapter{}
	snapshots := []storeView{}
	for _, shard := range []uint32{core.MetachainShardId, 0, 1, 2} {
		node := simulator.GetNodeHandler(shard)
		require.NotNil(t, node)
		require.Equal(t, "synthetic-sp214-native", node.GetCoreComponents().ChainID())
		require.Equal(t, expectedHash[:], node.GetCoreComponents().Hasher().Compute(string(probe)))
		require.Equal(t, int64(8), node.GetCoreComponents().RoundHandler().Index())
		require.NotNil(t, node.GetProcessComponents().BlockProcessor())
		require.NotNil(t, node.GetProcessComponents().BlockchainHook())
		require.Same(t, node.GetStateComponents().AccountsAdapter(), node.GetProcessComponents().BlockchainHook().GetAccountsAdapter())
		require.NotNil(t, node.GetProcessComponents().APITransactionEvaluator())
		require.NotNil(t, node.GetChainHandler().GetGenesisHeader())
		for _, store := range []state.AccountsAdapter{node.GetStateComponents().AccountsAdapter(), node.GetStateComponents().PeerAccounts()} {
			root, e := store.RootHash()
			require.NoError(t, e)
			stores = append(stores, store)
			snapshots = append(snapshots, storeView{bytes.Clone(root), store.JournalLen()})
		}
	}
	unchanged := func() {
		t.Helper()
		for i, store := range stores {
			root, e := store.RootHash()
			require.NoError(t, e)
			require.Equal(t, snapshots[i].root, root)
			require.Equal(t, snapshots[i].journal, store.JournalLen())
		}
	}
	wallets := simulator.GetInitialWalletKeys().BalanceWallets
	sender := wallets[0].Address.Bytes
	node := simulator.GetNodeHandler(0)
	account, err := node.GetStateComponents().AccountsAdapter().GetExistingAccount(sender)
	require.NoError(t, err)
	live := account.(state.UserAccountHandler)
	nonce, balance := live.GetNonce(), new(big.Int).Set(live.GetBalance())
	for _, receiver := range [][]byte{sender, wallets[1].Address.Bytes} {
		// This is the native dry-run evaluator only: nothing is sent to a pool/network.
		tx := &transaction.Transaction{Nonce: nonce, SndAddr: bytes.Clone(sender), RcvAddr: bytes.Clone(receiver), Value: big.NewInt(1), GasPrice: node.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: 1000000, Version: core.InitialVersionOfTransaction, ChainID: []byte("synthetic-sp214-native")}
		for attempt := 0; attempt < 2; attempt++ {
			result, e := node.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(tx)
			require.NoError(t, e)
			require.Equal(t, transaction.TxStatusSuccess, result.Status, "native refusal: %s", result.FailReason)
			require.Empty(t, result.FailReason)
			unchanged()
			after, e := node.GetStateComponents().AccountsAdapter().GetExistingAccount(sender)
			require.NoError(t, e)
			require.Equal(t, nonce, after.GetNonce())
			require.Zero(t, balance.Cmp(after.(state.UserAccountHandler).GetBalance()))
		}
		tx.Nonce = nonce + 1
		denied, e := node.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(tx)
		require.NoError(t, e)
		require.Equal(t, transaction.TxStatusFail, denied.Status)
		require.NotEmpty(t, denied.FailReason)
		unchanged()
	}
	// Missing query inputs reject at the actual API resolver and leave live stores
	// untouched. A valid SystemVM call is checked separately below.
	meta := simulator.GetNodeHandler(core.MetachainShardId)
	_, _, err = meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{FuncName: "getTokenProperties"})
	require.ErrorIs(t, err, process.ErrNilScAddress)
	unchanged()
	_, _, err = meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(core.ESDTSCAddress)})
	require.ErrorIs(t, err, process.ErrEmptyFunctionName)
	unchanged()
	for _, arguments := range [][][]byte{nil, {[]byte("SYNTHETIC-absent")}} {
		output, _, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(core.ESDTSCAddress), FuncName: "getTokenProperties", Arguments: arguments})
		require.NoError(t, e)
		require.NotNil(t, output)
		require.Equal(t, vmcommon.UserError.String(), output.ReturnCode)
		if len(arguments) == 0 {
			require.Equal(t, nativeVM.ErrInvalidNumOfArguments.Error(), output.ReturnMessage)
		}
		unchanged()
	}
	// Two concurrent API dry runs must independently see the original nonce;
	// native evaluator/cache locking, rather than a test mutex, owns isolation.
	var workers sync.WaitGroup
	errors := make(chan error, 2)
	statuses := make(chan transaction.TxStatus, 2)
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			tx := &transaction.Transaction{Nonce: nonce, SndAddr: bytes.Clone(sender), RcvAddr: bytes.Clone(wallets[1].Address.Bytes), Value: big.NewInt(1), GasPrice: node.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: 1000000, Version: core.InitialVersionOfTransaction, ChainID: []byte("synthetic-sp214-native")}
			result, e := node.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(tx)
			errors <- e
			if result != nil {
				statuses <- result.Status
			} else {
				statuses <- "missing"
			}
		}()
	}
	workers.Wait()
	for i := 0; i < 2; i++ {
		require.NoError(t, <-errors)
		require.Equal(t, transaction.TxStatusSuccess, <-statuses)
	}
	unchanged()
}

//go:build drwa_qualification

package configs

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	apiData "github.com/multiversx/mx-chain-core-go/data/api"
	"io/fs"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/config/overridableConfig"
	"github.com/multiversx/mx-chain-go/facade"
	nativeSimulator "github.com/multiversx/mx-chain-go/node/chainSimulator"
	nativeAPI "github.com/multiversx/mx-chain-go/node/chainSimulator/components/api"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	nativeVM "github.com/multiversx/mx-chain-go/vm"
	simulatorConfig "github.com/multiversx/mx-chain-simulator-go/config"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/blake2b"
)

// UQ-06/G17.03: actual native factories and live-state isolation, not the
// configuration builder alone. Both profiles use admitted configuration inputs.
// No HTTP/P2P service, broadcast transaction, DRWA admission or restart credit.
func TestQualSP214NativeFactoryLiveStateAssembly(t *testing.T) {
	require.NoError(t, qualSP214CheckCaseOracle())
	require.Equal(t, "fec652a9658b069c2162f174d5aec8493b0917dc819b3d22faf8c7ecb8a2815e", os.Getenv("SP214_CASE_ORACLE_SHA256"), "model-lane artifact identity; independent admission remains required")
	_, err := qualSP214CheckFile(os.Getenv("SP214_CASE_MODEL"), "0a4e2885629934f0a12669ab754b8ebe2bfe78bad384b9a116fd66b7877e4968")
	require.NoError(t, err)
	model, err := readG1703Oracle(os.Getenv("SP214_CASE_ORACLE"), os.Getenv("SP214_CASE_ORACLE_SHA256"))
	require.NoError(t, err)
	require.Equal(t, "12b79ab5dd327a7ef8605eb0ef571715d55f3f62", g1703Expected[string](t, model, "basis.simulator"))
	require.Equal(t, os.Getenv("SP214_NODE_COMMIT"), g1703Expected[string](t, model, "basis.node"))
	require.Equal(t, os.Getenv("SP214_COMMON_COMMIT"), g1703Expected[string](t, model, "basis.vmcommon"))
	require.Equal(t, []int{164, 165}, g1703Expected[[]int](t, model, "basis.owner_entries"))
	require.Equal(t, "normal-offline", g1703Expected[string](t, model, "basis.mode"))
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	for _, profile := range []string{"selected", "cli"} {
		t.Run(profile, func(t *testing.T) { qualSP214G1703Profile(t, inputs, model, profile) })
	}
}

func qualSP214G1703Profile(t *testing.T, inputs qualSP214CaseInputs, model g1703Oracle, profile string) {
	// The selected source is unmodified; the CLI profile applies its actual
	// default override file. REST remains disabled in this in-process harness.
	var cfg simulatorConfig.Config
	mainPath := filepath.Join(inputs.simulator, "cmd", "chainsimulator", "config", "config.toml")
	if profile == "cli" {
		_, err := qualSP214CheckFile(mainPath, g1703Expected[string](t, model, "profiles.cli.main_config_sha256"))
		require.NoError(t, err)
	}
	require.NoError(t, core.LoadTomlFile(&cfg, mainPath))
	cli := cfg.Config.Simulator
	require.Equal(t, 3, cli.NumOfShards)
	require.Equal(t, g1703Expected[[]uint32](t, model, "shared_configuration.shard_ids"), []uint32{0, 1, 2, core.MetachainShardId})
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.validators_per_shard"), 1)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.validators_meta"), 1)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.initial_round"), int(cli.InitialRound))
	require.Equal(t, g1703Expected[uint64](t, model, "shared_configuration.initial_nonce"), cli.InitialNonce)
	require.Equal(t, g1703Expected[uint32](t, model, "shared_configuration.initial_epoch"), cli.InitialEpoch)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.round_duration_ms"), cli.RoundDurationInMs)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.supernova_round_duration_ms"), cli.SupernovaRoundDurationInMs)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.rounds_per_epoch"), cli.RoundsPerEpoch)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.supernova_rounds_per_epoch"), cli.SupernovaRoundsPerEpoch)
	var overrides simulatorConfig.OverrideConfigs
	if profile == "cli" {
		var err error
		overridePath := filepath.Join(inputs.simulator, "cmd", "chainsimulator", "config", "nodeOverrideDefault.toml")
		_, err = qualSP214CheckFile(overridePath, g1703Expected[string](t, model, "profiles.cli.override_config_sha256"))
		require.NoError(t, err)
		overrides, err = simulatorConfig.NewOverrideConfigsHandler().ReadAll(overridePath)
		require.NoError(t, err)
	}
	var overrideErr error
	var effective *nodeConfig.Configs
	chainID := g1703Expected[string](t, model, "shared_configuration.chain_id")
	// Exercise the same effective-source copier before entering native assembly.
	target := filepath.Join(t.TempDir(), "configs")
	require.NoError(t, qualSP214CopyNodeConfigs(inputs, target))
	count := 0
	require.NoError(t, filepath.WalkDir(target, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			count++
		}
		return err
	}))
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.selected_node_config_file_count"), count)
	gasRel := g1703Expected[string](t, model, "shared_configuration.gas_schedule")
	require.Equal(t, "gasSchedules/gasScheduleV9.toml", gasRel)
	_, err := qualSP214CheckFile(filepath.Join(target, gasRel), g1703Expected[string](t, model, "shared_configuration.gas_schedule_sha256"))
	require.NoError(t, err)
	args := nativeSimulator.ArgsChainSimulator{
		TempDir: t.TempDir(), PathToInitialConfig: target,
		NumOfShards: uint32(cli.NumOfShards), MinNodesPerShard: g1703Expected[uint32](t, model, "shared_configuration.validators_per_shard"), MetaChainMinNodes: g1703Expected[uint32](t, model, "shared_configuration.validators_meta"),
		NumNodesWaitingListShard: g1703Expected[uint32](t, model, "shared_configuration.waiting_per_shard"), NumNodesWaitingListMeta: g1703Expected[uint32](t, model, "shared_configuration.waiting_meta"),
		GenesisTimestamp: 1, InitialRound: cli.InitialRound, InitialNonce: cli.InitialNonce, InitialEpoch: cli.InitialEpoch,
		RoundDurationInMillis: uint64(cli.RoundDurationInMs), SupernovaRoundDurationInMillis: uint64(cli.SupernovaRoundDurationInMs),
		RoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: uint64(cli.RoundsPerEpoch)}, SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: uint64(cli.SupernovaRoundsPerEpoch)},
		ApiInterface: nativeAPI.NewNoApiInterface(), CreateBlockMaxTimePercent: 0.25,
		AlterConfigsFunction: func(c *nodeConfig.Configs) {
			if profile == "cli" {
				overrideErr = overridableConfig.OverrideConfigValues(overrides.OverridableConfigTomlValues, c)
			}
			effective = c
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
			if mode == "missing-config" {
				var exit *exec.ExitError
				require.ErrorAs(t, e, &exit)
				require.Equal(t, "*exec.ExitError", g1703Expected[string](t, model, "rejections.missing_config_directory.error_type"))
				require.Equal(t, g1703Expected[int](t, model, "rejections.missing_config_directory.exit_code"), exit.ExitCode())
				require.EqualError(t, e, g1703Expected[string](t, model, "rejections.missing_config_directory.error"))
			}
			require.Nil(t, instance, "invalid config must reject before a native node can be published")
		})
	}
	simulator, err := nativeSimulator.NewChainSimulator(args)
	require.NoError(t, err)
	require.NotNil(t, simulator)
	require.NoError(t, overrideErr)
	require.NotNil(t, effective)
	require.Equal(t, chainID, effective.GeneralConfig.GeneralSettings.ChainID)
	require.Equal(t, g1703Expected[string](t, model, "shared_configuration.marshalizer"), effective.GeneralConfig.Marshalizer.Type)
	require.Equal(t, g1703Expected[uint64](t, model, "query_gas.configured_meta_max_gas_per_vm_query"), effective.GeneralConfig.VirtualMachine.GasConfig.MetaMaxGasPerVmQuery)
	require.Equal(t, g1703Expected[string](t, model, "shared_configuration.hasher"), effective.GeneralConfig.Hasher.Type)
	require.Equal(t, g1703Expected[bool](t, model, "shared_configuration.start_in_epoch"), effective.GeneralConfig.GeneralSettings.StartInEpochEnabled)
	require.Equal(t, g1703Expected[uint32](t, model, "shared_configuration.esdt_enable_epoch"), effective.EpochConfig.EnableEpochs.ESDTEnableEpoch)
	require.NotEmpty(t, effective.GeneralConfig.VirtualMachine.Execution.WasmVMVersions)
	require.NotEmpty(t, effective.GeneralConfig.VirtualMachine.Querying.WasmVMVersions)
	require.Equal(t, g1703Expected[string](t, model, "profiles."+profile+".execution_wasm_version"), effective.GeneralConfig.VirtualMachine.Execution.WasmVMVersions[0].Version)
	require.Equal(t, g1703Expected[string](t, model, "profiles."+profile+".query_wasm_version"), effective.GeneralConfig.VirtualMachine.Querying.WasmVMVersions[0].Version)
	require.Equal(t, g1703Expected[int](t, model, "shared_configuration.query_vm_count"), effective.GeneralConfig.VirtualMachine.Querying.NumConcurrentVMs)
	require.Equal(t, g1703Expected[string](t, model, "profiles."+profile+".base_issuing_cost"), effective.SystemSCConfig.ESDTSystemSCConfig.BaseIssuingCost)
	t.Cleanup(simulator.Close)
	// Negative control for the actual startup boundary: the dry-run API has
	// no current root until the CLI's empty-block prelude. It must not mutate
	// live state or be credited as a successful simulation before that step.
	shardIDs := g1703Expected[[]uint32](t, model, "shared_configuration.shard_ids")
	stores := []state.AccountsAdapter{}
	wrapperIDs := map[uintptr]bool{}
	for _, shard := range shardIDs {
		handler := simulator.GetNodeHandler(shard)
		require.NotNil(t, handler)
		require.Equal(t, shard, handler.GetShardCoordinator().SelfId())
		eligible, waiting, err := handler.GetCoreComponents().GenesisNodesSetup().InitialNodesInfoForShard(shard)
		require.NoError(t, err)
		suffix := "per_shard"
		if shard == core.MetachainShardId {
			suffix = "meta"
		}
		require.Len(t, eligible, g1703Expected[int](t, model, "shared_configuration.validators_"+suffix))
		require.Len(t, waiting, g1703Expected[int](t, model, "shared_configuration.waiting_"+suffix))
		stores = append(stores, handler.GetStateComponents().AccountsAdapter(), handler.GetStateComponents().PeerAccounts())
		for _, id := range g1703WrapperIdentity(t, handler.GetProcessComponents().APITransactionEvaluator(), handler.GetStateComponents().AccountsAdapterAPI(), handler.GetStateComponents().PeerAccounts(), shard == core.MetachainShardId) {
			require.False(t, wrapperIDs[id], "independent factory wrapper identity")
			wrapperIDs[id] = true
		}
	}
	require.Len(t, stores, g1703Expected[int](t, model, "isolation.live_user_and_peer_store_count"))
	require.Len(t, wrapperIDs, len(shardIDs)+1)
	wallets := simulator.GetInitialWalletKeys().BalanceWallets
	receiverFor := func(shard uint32) []byte {
		sender := wallets[shard].Address.Bytes
		receiver := bytes.Clone(sender)
		receiver[0] ^= 0x80
		require.NotEqual(t, sender, receiver)
		require.Equal(t, shard, simulator.GetNodeHandler(shard).GetShardCoordinator().ComputeId(receiver))
		return receiver
	}
	metaHandler := simulator.GetNodeHandler(core.MetachainShardId)
	initialEligible, _, e := metaHandler.GetCoreComponents().GenesisNodesSetup().InitialNodesInfoForShard(core.MetachainShardId)
	require.NoError(t, e)
	require.Len(t, initialEligible, g1703Expected[int](t, model, "shared_configuration.validators_meta"))
	key := bytes.Clone(initialEligible[0].PubKeyBytes())
	type recordTarget struct {
		store            state.AccountsAdapter
		address, dataKey []byte
		shard            uint32
		name             string
	}
	targets := []recordTarget{}
	for _, shard := range g1703Expected[[]uint32](t, model, "shard_dry_run.shards") {
		store := simulator.GetNodeHandler(shard).GetStateComponents().AccountsAdapter()
		targets = append(targets, recordTarget{store: store, address: wallets[shard].Address.Bytes, shard: shard, name: "sender"}, recordTarget{store: store, address: receiverFor(shard), shard: shard, name: "receiver"})
	}
	targets = append(targets, recordTarget{store: metaHandler.GetStateComponents().PeerAccounts(), address: key, shard: core.MetachainShardId, name: "peer"}, recordTarget{store: metaHandler.GetStateComponents().AccountsAdapter(), address: nativeVM.StakingSCAddress, dataKey: key, shard: core.MetachainShardId, name: "staking"})
	recordCapture := func() []g1703RecordView {
		t.Helper()
		views := make([]g1703RecordView, len(targets))
		for i, target := range targets {
			acc, e := target.store.GetExistingAccount(target.address)
			if e == state.ErrAccNotFound && target.name == "receiver" {
				continue
			}
			require.NoError(t, e, "shard %d %s", target.shard, target.name)
			bytesValue, e := simulator.GetNodeHandler(target.shard).GetCoreComponents().InternalMarshalizer().Marshal(acc)
			require.NoError(t, e)
			views[i] = g1703RecordView{Present: true, AccountBytes: bytes.Clone(bytesValue)}
			if target.dataKey != nil {
				data, _, e := acc.(state.UserAccountHandler).RetrieveValue(target.dataKey)
				require.NoError(t, e)
				require.NotEmpty(t, data)
				views[i].DataValue = bytes.Clone(data)
			}
		}
		return views
	}
	type headerView struct {
		Hash, Root   []byte
		Nonce, Round uint64
		Epoch        uint32
		Present      bool
	}
	capture := func() ([]g1703View, []headerView) {
		t.Helper()
		views := make([]g1703View, len(stores))
		for i, store := range stores {
			root, e := store.RootHash()
			require.NoError(t, e)
			views[i] = g1703View{Root: bytes.Clone(root), Journal: store.JournalLen()}
		}
		headers := make([]headerView, len(shardIDs))
		for i, shard := range shardIDs {
			chain := simulator.GetNodeHandler(shard).GetChainHandler()
			h := chain.GetCurrentBlockHeader()
			headers[i].Hash = bytes.Clone(chain.GetCurrentBlockHeaderHash())
			if h != nil {
				headers[i] = headerView{headers[i].Hash, bytes.Clone(h.GetRootHash()), h.GetNonce(), h.GetRound(), h.GetEpoch(), true}
			}
		}
		return views, headers
	}
	snapshots, headerSnapshots := capture()
	records := recordCapture()
	unchanged := func() {
		t.Helper()
		views, headers := capture()
		for i := range views {
			require.NoError(t, g1703CompareView(snapshots[i], views[i]), "live store %d", i)
		}
		require.Equal(t, headerSnapshots, headers, "committed block identity changed")
		currentRecords := recordCapture()
		for i := range currentRecords {
			require.NoError(t, g1703CompareRecord(records[i], currentRecords[i]), "shard %d %s", targets[i].shard, targets[i].name)
		}
		records = currentRecords
		snapshots, headerSnapshots = views, headers
	}
	observe := g1703CoverageObserver(t, inputs.node)
	beforeMethods := observe()
	phase := func(label string, saveExpected bool, singleWrapper bool) {
		t.Helper()
		after := observe()
		delta := g1703CountDelta(t, beforeMethods, after)
		for _, method := range []string{"SaveAccount", "RemoveAccount", "Commit", "RevertToSnapshot"} {
			require.False(t, g1703Expected[bool](t, model, "isolation.wrapper_mutators."+method+".underlying_database_write"))
			if method != "SaveAccount" || !saveExpected {
				// A case that does not reach a method receives no execution credit.
				if delta[method] == 0 {
					t.Logf("%s %s: not called (zero native entry count)", label, method)
				} else {
					t.Logf("%s %s: %d entries; live checkpoint unchanged", label, method, delta[method])
				}
			}
		}
		if saveExpected {
			require.Positive(t, delta["SaveAccount"], label)
		}
		t.Logf("%s: native method entries=%v, single-wrapper phase=%t", label, delta, singleWrapper)
		beforeMethods = after
	}
	beforeNode := simulator.GetNodeHandler(0)
	beforeStore := beforeNode.GetStateComponents().AccountsAdapter()
	beforeSender := wallets[0].Address.Bytes
	beforeAccount, err := beforeStore.GetExistingAccount(beforeSender)
	require.NoError(t, err)
	refused, err := beforeNode.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(&transaction.Transaction{
		Nonce: beforeAccount.GetNonce(), SndAddr: bytes.Clone(beforeSender), RcvAddr: receiverFor(0), Value: big.NewInt(1),
		GasPrice: beforeNode.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: g1703Expected[uint64](t, model, "rejections.pre_root_shard.gas_limit"), Version: core.InitialVersionOfTransaction, ChainID: []byte(chainID),
	})
	require.NoError(t, err)
	require.Equal(t, transaction.TxStatusFail, refused.Status)
	require.Contains(t, refused.FailReason, state.ErrNilRootHash.Error())
	require.Contains(t, refused.FailReason, g1703Expected[string](t, model, "rejections.pre_root_shard.reason"))
	require.Equal(t, g1703Expected[string](t, model, "rejections.pre_root_shard.status"), string(refused.Status))
	unchanged()
	phase("pre-root shard 0", false, true)
	// The CLI profile reproduces main.go's per-shard system-account setup and
	// block generation. The selected profile generates the block only.
	setupShards := g1703Expected[[]uint32](t, model, "profiles."+profile+".cli_system_account_setup_shards")
	if profile == "cli" {
		require.Len(t, setupShards, cli.NumOfShards)
		require.Zero(t, g1703Expected[int](t, model, "profiles.cli.cli_system_account_setup_key_count"))
		for shard := uint32(0); shard < uint32(cli.NumOfShards); shard++ {
			require.Equal(t, shard, setupShards[shard])
			handler := simulator.GetNodeHandler(shard)
			require.NoError(t, handler.SetKeyValueForAddress(core.SystemAccountAddress, map[string]string{}))
			_, err := handler.GetStateComponents().AccountsAdapter().GetExistingAccount(core.SystemAccountAddress)
			require.NoError(t, err)
			require.Zero(t, handler.GetStateComponents().AccountsAdapter().JournalLen())
		}
	} else {
		require.Empty(t, setupShards)
	}
	require.Equal(t, 1, g1703Expected[int](t, model, "profiles."+profile+".generated_blocks"))
	require.NoError(t, simulator.GenerateBlocks(1))
	require.Equal(t, "off (offline in-process harness only)", g1703Expected[string](t, model, "shared_configuration.rest"))
	require.Len(t, simulator.GetRestAPIInterfaces(), g1703Expected[int](t, model, "shared_configuration.handlers"))
	for _, address := range simulator.GetRestAPIInterfaces() {
		require.Equal(t, facade.DefaultRestPortOff, address)
	}
	probe := []byte("independent-sp214-hasher-probe")
	require.Equal(t, "blake2b", g1703Expected[string](t, model, "shared_configuration.hasher"))
	expectedHash := blake2b.Sum256(probe)

	for _, shard := range g1703Expected[[]uint32](t, model, "shared_configuration.shard_ids") {
		node := simulator.GetNodeHandler(shard)
		require.NotNil(t, node)
		require.Equal(t, chainID, node.GetCoreComponents().ChainID())
		require.Equal(t, expectedHash[:], node.GetCoreComponents().Hasher().Compute(string(probe)))
		require.NotNil(t, node.GetDataComponents())
		require.NotNil(t, node.GetFacadeHandler())
		require.NotNil(t, node.GetCoreComponents().InternalMarshalizer())
		require.Equal(t, g1703Expected[int64](t, model, "shared_configuration.post_prelude_round"), node.GetCoreComponents().RoundHandler().Index())
		current := node.GetChainHandler().GetCurrentBlockHeader()
		require.NotNil(t, current)
		require.NotEmpty(t, current.GetRootHash())
		require.Equal(t, g1703Expected[uint32](t, model, "shared_configuration.post_prelude_epoch"), current.GetEpoch())
		require.NotNil(t, node.GetProcessComponents().BlockProcessor())
		require.NotNil(t, node.GetProcessComponents().BlockchainHook())
		require.Same(t, node.GetStateComponents().AccountsAdapter(), node.GetProcessComponents().BlockchainHook().GetAccountsAdapter())
		require.NotNil(t, node.GetProcessComponents().APITransactionEvaluator())
		require.NotNil(t, node.GetChainHandler().GetGenesisHeader())
	}
	snapshots, headerSnapshots = capture()
	records = recordCapture()
	beforeMethods = observe()
	gasLimit := g1703Expected[uint64](t, model, "shard_dry_run.gas_limit")
	gasPrice, ok := new(big.Int).SetString(g1703Expected[string](t, model, "shard_dry_run.gas_price"), 10)
	require.True(t, ok)
	require.Equal(t, gasPrice.Uint64(), beforeNode.GetCoreComponents().EconomicsData().MinGasPrice())
	value, ok := new(big.Int).SetString(g1703Expected[string](t, model, "shard_dry_run.value"), 10)
	require.True(t, ok)
	for _, shard := range g1703Expected[[]uint32](t, model, "shard_dry_run.shards") {
		node := simulator.GetNodeHandler(shard)
		sender := wallets[shard].Address.Bytes
		receiver := receiverFor(shard)
		store := node.GetStateComponents().AccountsAdapter()
		account, e := store.GetExistingAccount(sender)
		require.NoError(t, e)
		nonce, balance := account.GetNonce(), account.(state.UserAccountHandler).GetBalance().String()
		receiverBalance := func() string {
			acc, e := store.GetExistingAccount(receiver)
			if e == state.ErrAccNotFound {
				return "0"
			}
			require.NoError(t, e)
			return acc.(state.UserAccountHandler).GetBalance().String()
		}
		receiverBefore := receiverBalance()
		checkAccounts := func() {
			t.Helper()
			acc, e := store.GetExistingAccount(sender)
			require.NoError(t, e)
			require.NoError(t, g1703CompareView(g1703View{Nonce: nonce, Balance: balance}, g1703View{Nonce: acc.GetNonce(), Balance: acc.(state.UserAccountHandler).GetBalance().String()}))
			require.Equal(t, receiverBefore, receiverBalance(), "live receiver balance changed")
		}
		tx := &transaction.Transaction{Nonce: nonce, SndAddr: bytes.Clone(sender), RcvAddr: receiver, Value: new(big.Int).Set(value), GasPrice: gasPrice.Uint64(), GasLimit: gasLimit, Version: core.InitialVersionOfTransaction, ChainID: []byte(chainID)}
		run := func(expected string) {
			t.Helper()
			result, e := node.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(tx)
			require.NoError(t, e)
			require.NotNil(t, result)
			require.Equal(t, expected, string(result.Status), "native refusal: %s", result.FailReason)
			require.Equal(t, g1703Expected[string](t, model, "shard_dry_run.fail_reason"), result.FailReason)
			unchanged()
			checkAccounts()
		}
		run(g1703Expected[string](t, model, "shard_dry_run.status"))
		run(g1703Expected[string](t, model, "shard_dry_run.repeat_status"))
		reject := func(path string, n uint64) {
			tx.Nonce = n
			tx.GasLimit = g1703Expected[uint64](t, model, path+".gas_limit")
			denied, e := node.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(tx)
			require.NoError(t, e)
			require.NotNil(t, denied)
			require.Equal(t, g1703Expected[string](t, model, path+".status"), string(denied.Status))
			require.Equal(t, g1703Expected[string](t, model, path+".reason"), denied.FailReason)
			unchanged()
			checkAccounts()
			tx.Nonce = nonce
			tx.GasLimit = gasLimit
			run(g1703Expected[string](t, model, "shard_dry_run.repeat_status"))
		}
		reject("rejections.higher_nonce", nonce+1)
		if nonce > 0 {
			reject("rejections.lower_nonce_if_committed_nonce_positive", nonce-1)
		}
		require.Contains(t, g1703Expected[[]uint32](t, model, "successful_queries.shard_account.shards"), shard)
		response, block, e := node.GetFacadeHandler().GetAccount(context.Background(), wallets[shard].Address.Bech32, apiData.AccountQueryOptions{})
		require.NoError(t, e)
		require.Equal(t, nonce, response.Nonce)
		require.Equal(t, balance, response.Balance)
		current := node.GetChainHandler().GetCurrentBlockHeader()
		require.Equal(t, current.GetNonce(), block.Nonce)
		require.Equal(t, hex.EncodeToString(current.GetRootHash()), block.RootHash)
		require.Equal(t, hex.EncodeToString(node.GetChainHandler().GetCurrentBlockHeaderHash()), block.Hash)
		unchanged()
		checkAccounts()
		phase(fmt.Sprintf("shard %d user wrapper", shard), true, true)
	}
	sender := wallets[0].Address.Bytes
	node := simulator.GetNodeHandler(0)
	account, err := node.GetStateComponents().AccountsAdapter().GetExistingAccount(sender)
	require.NoError(t, err)
	nonce := account.GetNonce()
	// Missing query inputs reject at the actual API resolver and leave live stores
	// untouched. A valid SystemVM call is checked separately below.
	meta := simulator.GetNodeHandler(core.MetachainShardId)
	queryBudget := g1703Expected[uint64](t, model, "query_gas.meta_vm_gas_provided")
	checkQueryGas := func(path string) {
		t.Helper()
		require.Equal(t, queryBudget, g1703Expected[uint64](t, model, path+".vm_gas_provided"))
		require.LessOrEqual(t, g1703Expected[uint64](t, model, path+".minimum_vm_gas"), queryBudget)
		require.Equal(t, queryBudget, g1703ResolverBudget(t, meta.GetFacadeHandler(), g1703Expected[int](t, model, "shared_configuration.query_vm_count")))
	}
	checkQueryResult := func(path string, code vmcommon.ReturnCode, actual string, remaining uint64) {
		t.Helper()
		checkQueryGas(path)
		require.Equal(t, "query_resolver", g1703Expected[string](t, model, path+".native_return_code_surface"))
		require.Equal(t, int(code), g1703Expected[int](t, model, path+".native_return_code_value"))
		name := "UserError"
		if code == vmcommon.Ok {
			name = "Ok"
			require.Equal(t, queryBudget-g1703Expected[uint64](t, model, path+".minimum_vm_gas"), remaining)
		} else {
			// Native error VMOutput does not retain the unused budget.
			require.Zero(t, remaining)
		}
		require.Equal(t, name, g1703Expected[string](t, model, path+".native_return_code_name"))
		require.Equal(t, code.String(), actual)
		t.Logf("%s: assembled budget=%d facade return=%q remaining=%d (enum projection, not direct typed output)", path, queryBudget, actual, remaining)
	}
	// Wait for the actual readiness guard to open; even a rejected probe must
	// preserve the checkpoint.
	require.Eventually(t, func() bool {
		result, _, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{FuncName: "getTokenProperties"})
		return result == nil && e == process.ErrNilScAddress
	}, 5*time.Second, 10*time.Millisecond)
	unchanged()
	nilOutput, _, err := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{FuncName: "getTokenProperties"})
	require.ErrorIs(t, err, process.ErrNilScAddress)
	require.Nil(t, nilOutput)
	unchanged()
	nilOutput, _, err = meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(core.ESDTSCAddress)})
	require.ErrorIs(t, err, process.ErrEmptyFunctionName)
	require.Nil(t, nilOutput)
	unchanged()
	for _, tc := range []struct {
		name      string
		arguments [][]byte
	}{
		{"esdt_epoch_0_wrong_argument_count", nil}, {"esdt_epoch_0_absent_token", [][]byte{[]byte("SYNTHETIC-absent")}},
	} {
		checkQueryGas("rejections." + tc.name)
		output, _, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(core.ESDTSCAddress), FuncName: "getTokenProperties", Arguments: tc.arguments})
		require.NoError(t, e)
		require.NotNil(t, output)
		require.Equal(t, "query_facade", g1703Expected[string](t, model, "rejections."+tc.name+".return_code_surface"))
		require.Equal(t, vmcommon.UserError.String(), output.ReturnCode)
		checkQueryResult("rejections."+tc.name, vmcommon.UserError, output.ReturnCode, output.GasRemaining)
		require.Equal(t, g1703Expected[string](t, model, "rejections."+tc.name+".return_code"), output.ReturnCode)
		require.Equal(t, g1703Expected[string](t, model, "rejections."+tc.name+".message"), output.ReturnMessage)
		unchanged()
	}
	// A successful ordinary read of committed genesis staking state. The
	// expected address comes from the genesis nodes setup, not the query.
	eligible, _, e := meta.GetCoreComponents().GenesisNodesSetup().InitialNodesInfoForShard(core.MetachainShardId)
	require.NoError(t, e)
	require.NotEmpty(t, eligible)
	genesis := eligible[0]
	peers := meta.GetStateComponents().PeerAccounts()
	peerAccount, e := peers.GetExistingAccount(genesis.PubKeyBytes())
	require.NoError(t, e)
	peer, ok := peerAccount.(state.PeerAccountHandler)
	require.True(t, ok)
	require.Equal(t, string(common.EligibleList), peer.GetList())
	peerBytes, e := meta.GetCoreComponents().InternalMarshalizer().Marshal(peerAccount)
	require.NoError(t, e)
	peerBytes = bytes.Clone(peerBytes)

	queryPath := "successful_queries.staking_reward_address"
	checkQueryGas(queryPath)
	require.Equal(t, "getRewardAddress", g1703Expected[string](t, model, queryPath+".function"))
	output, block, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(nativeVM.StakingSCAddress), FuncName: "getRewardAddress", SameScState: true, Arguments: [][]byte{bytes.Clone(genesis.PubKeyBytes())}})
	require.NoError(t, e)
	require.NotNil(t, output)
	require.Equal(t, "query_facade", g1703Expected[string](t, model, queryPath+".return_code_surface"))
	require.Equal(t, vmcommon.Ok.String(), output.ReturnCode)
	checkQueryResult(queryPath, vmcommon.Ok, output.ReturnCode, output.GasRemaining)
	require.Equal(t, g1703Expected[string](t, model, queryPath+".return_code"), output.ReturnCode)
	require.Equal(t, g1703Expected[string](t, model, queryPath+".return_message"), output.ReturnMessage)
	require.Len(t, output.ReturnData, g1703Expected[int](t, model, queryPath+".return_data_count"))
	require.Equal(t, "UTF-8 lowercase hexadecimal", g1703Expected[string](t, model, queryPath+".return_data_encoding"))
	require.Equal(t, [][]byte{[]byte(hex.EncodeToString(genesis.AddressBytes()))}, output.ReturnData)
	header := meta.GetChainHandler().GetCurrentBlockHeader()
	require.NotNil(t, header)
	require.Equal(t, header.GetNonce(), block.Nonce)
	require.Equal(t, hex.EncodeToString(header.GetRootHash()), block.RootHash)
	require.Equal(t, hex.EncodeToString(meta.GetChainHandler().GetCurrentBlockHeaderHash()), block.Hash)
	unchanged()

	for _, tc := range []struct {
		path string
		args [][]byte
		code vmcommon.ReturnCode
	}{
		{"successful_queries.staking_status", [][]byte{bytes.Clone(genesis.PubKeyBytes())}, vmcommon.Ok},
		{"rejections.staking_wrong_argument_count", nil, vmcommon.UserError},
		{"rejections.staking_unregistered_key", [][]byte{make([]byte, len(genesis.PubKeyBytes()))}, vmcommon.UserError},
	} {
		checkQueryGas(tc.path)
		result, block, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(nativeVM.StakingSCAddress), FuncName: "getBLSKeyStatus", Arguments: tc.args, SameScState: true})
		require.NoError(t, e)
		require.NotNil(t, result)
		require.Equal(t, "query_facade", g1703Expected[string](t, model, tc.path+".return_code_surface"))
		require.Equal(t, tc.code.String(), result.ReturnCode)
		checkQueryResult(tc.path, tc.code, result.ReturnCode, result.GasRemaining)
		require.Equal(t, g1703Expected[string](t, model, tc.path+".return_code"), result.ReturnCode)
		if tc.code == vmcommon.Ok {
			expected := g1703Expected[[]string](t, model, tc.path+".return_data_utf8")
			require.Len(t, result.ReturnData, len(expected))
			for i, want := range expected {
				require.Equal(t, []byte(want), result.ReturnData[i])
			}
			require.Equal(t, g1703Expected[string](t, model, tc.path+".return_message"), result.ReturnMessage)
		} else {
			require.Equal(t, g1703Expected[string](t, model, tc.path+".message"), result.ReturnMessage)
		}
		current := meta.GetChainHandler().GetCurrentBlockHeader()
		require.Equal(t, current.GetNonce(), block.Nonce)
		require.Equal(t, hex.EncodeToString(current.GetRootHash()), block.RootHash)
		require.Equal(t, hex.EncodeToString(meta.GetChainHandler().GetCurrentBlockHeaderHash()), block.Hash)
		unchanged()
	}

	phase("meta facade queries", false, false)

	// Ordinary read-only SystemVM operation, on the actual meta evaluator.
	// No transaction is submitted. This asserts the modeled result and the
	// observed live-store invariant, not reachability of any peer mutator.
	metaTx := &transaction.Transaction{Nonce: nonce, SndAddr: bytes.Clone(sender), RcvAddr: bytes.Clone(nativeVM.StakingSCAddress), Value: big.NewInt(0), GasPrice: node.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: g1703Expected[uint64](t, model, "meta_dry_run.gas_limit"), Version: core.InitialVersionOfTransaction, ChainID: []byte(chainID), Data: []byte("getBLSKeyStatus@" + hex.EncodeToString(genesis.PubKeyBytes()))}
	for attempt := 0; attempt < 2; attempt++ {
		result, e := meta.GetProcessComponents().APITransactionEvaluator().SimulateTransactionExecution(metaTx)
		require.NoError(t, e)
		require.NotNil(t, result)
		require.Equal(t, transaction.TxStatusSuccess, result.Status)
		require.Equal(t, g1703Expected[string](t, model, "meta_dry_run.status"), string(result.Status))
		require.Equal(t, g1703Expected[string](t, model, "meta_dry_run.fail_reason"), result.FailReason)
		require.NotNil(t, result.VMOutput)
		require.Equal(t, "dry_run_vm", g1703Expected[string](t, model, "meta_dry_run.expected_vm_return_code_surface"))
		require.Equal(t, vmcommon.Ok, result.VMOutput.ReturnCode)
		require.Equal(t, g1703Expected[int](t, model, "meta_dry_run.native_return_code_value"), int(result.VMOutput.ReturnCode))
		require.Equal(t, "Ok", g1703Expected[string](t, model, "meta_dry_run.native_return_code_name"))
		require.Equal(t, g1703Expected[string](t, model, "meta_dry_run.expected_vm_return_code"), result.VMOutput.ReturnCode.String())
		expectedData := g1703Expected[[]string](t, model, "meta_dry_run.expected_return_data_utf8")
		require.Len(t, result.VMOutput.ReturnData, len(expectedData))
		for i, want := range expectedData {
			require.Equal(t, []byte(want), result.VMOutput.ReturnData[i])
		}
		unchanged()
		livePeer, e := peers.GetExistingAccount(genesis.PubKeyBytes())
		require.NoError(t, e)
		got, e := meta.GetCoreComponents().InternalMarshalizer().Marshal(livePeer)
		require.NoError(t, e)
		require.Equal(t, peerBytes, got)
	}

	phase("meta user and peer wrappers (aggregate)", false, false)

	// Two concurrent API dry runs must independently see the original nonce;
	// native evaluator/cache locking, rather than a test mutex, owns isolation.
	concurrentReceiver := receiverFor(0)
	var workers sync.WaitGroup
	errors := make(chan error, 2)
	statuses := make(chan transaction.TxStatus, 2)
	for i := 0; i < g1703Expected[int](t, model, "shard_dry_run.concurrent_call_count"); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			tx := &transaction.Transaction{Nonce: nonce, SndAddr: bytes.Clone(sender), RcvAddr: bytes.Clone(concurrentReceiver), Value: big.NewInt(1), GasPrice: node.GetCoreComponents().EconomicsData().MinGasPrice(), GasLimit: gasLimit, Version: core.InitialVersionOfTransaction, ChainID: []byte(chainID)}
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
	for i := 0; i < g1703Expected[int](t, model, "shard_dry_run.concurrent_call_count"); i++ {
		require.NoError(t, <-errors)
		status := <-statuses
		require.Equal(t, transaction.TxStatusSuccess, status)
		require.Equal(t, g1703Expected[string](t, model, "shard_dry_run.concurrent_each_status"), string(status))
	}
	unchanged()
	phase("concurrent shard 0 user wrapper", true, true)
	// Preserve the original argument/token rejection coverage under native
	// activation, rather than overriding the ESDT activation epoch.
	require.NoError(t, simulator.GenerateBlocksUntilEpochIsReached(int32(g1703Expected[uint32](t, model, "shared_configuration.esdt_enable_epoch"))))
	require.GreaterOrEqual(t, meta.GetChainHandler().GetCurrentBlockHeader().GetEpoch(), g1703Expected[uint32](t, model, "shared_configuration.esdt_enable_epoch"))
	snapshots, headerSnapshots = capture()
	records = recordCapture()
	beforeMethods = observe()
	for _, tc := range []struct {
		name      string
		arguments [][]byte
	}{
		{"esdt_active_wrong_argument_count", nil}, {"esdt_active_absent_token", [][]byte{[]byte("SYNTHETIC-absent")}},
	} {
		checkQueryGas("rejections." + tc.name)
		output, _, e := meta.GetFacadeHandler().ExecuteSCQuery(&process.SCQuery{ScAddress: bytes.Clone(core.ESDTSCAddress), FuncName: "getTokenProperties", Arguments: tc.arguments})
		require.NoError(t, e)
		require.NotNil(t, output)
		require.Equal(t, "query_facade", g1703Expected[string](t, model, "rejections."+tc.name+".return_code_surface"))
		require.Equal(t, vmcommon.UserError.String(), output.ReturnCode)
		checkQueryResult("rejections."+tc.name, vmcommon.UserError, output.ReturnCode, output.GasRemaining)
		require.Equal(t, g1703Expected[string](t, model, "rejections."+tc.name+".return_code"), output.ReturnCode)
		require.Equal(t, g1703Expected[string](t, model, "rejections."+tc.name+".message"), output.ReturnMessage)
		unchanged()
	}
	phase("activated meta facade queries", false, false)
}

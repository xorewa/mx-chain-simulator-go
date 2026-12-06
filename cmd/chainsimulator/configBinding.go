package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/node/chainSimulator"
	"github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs"
	"github.com/urfave/cli"
)

const qualificationConfigBindingScope = "ordinary startup input binding; not effective native runtime configuration or qualification acceptance"

type selectedStartupInputs struct {
	config                          config.Config
	overrides                       config.OverrideConfigs
	members                         []configInputIdentity
	nodeConfigPath, proxyConfigPath string
	skipDownload, fetchOnly         bool
}

func loadMainConfigWithIdentity(path string) (config.Config, config.TOMLFileIdentity, error) {
	cfg := config.Config{}
	identity, err := config.LoadTOMLWithIdentity(&cfg, path)
	return cfg, identity, err
}

// loadSelectedStartupInputs is the original startup's selection path,
// including normal override ordering and explicit scalar flag application.
// The read-only command uses precisely the same loader without initializing
// logging, fetching configuration, creating nodes or invoking their loader.
func loadSelectedStartupInputs(ctx *cli.Context, onOverrides func([]string)) (selectedStartupInputs, error) {
	// A command context has its own flag set. Startup options are defined
	// on the app, so use its context for both explicit flag detection and
	// values, just as the normal top-level Action does.
	if ctx.Parent() != nil {
		ctx = ctx.Parent()
	}
	cfg, main, err := loadMainConfigWithIdentity(ctx.GlobalString(configurationFile.Name))
	if err != nil {
		return selectedStartupInputs{}, fmt.Errorf("%w while loading the config file", err)
	}
	overrideFiles := determineOverrideConfigFiles(ctx)
	if onOverrides != nil {
		onOverrides(overrideFiles)
	}
	overrides, identities, err := config.NewOverrideConfigsHandler().ReadAllWithIdentities(overrideFiles...)
	if err != nil {
		return selectedStartupInputs{}, fmt.Errorf("%w while loading the node override config files", err)
	}
	applyFlags(ctx, &cfg)

	members := make([]configInputIdentity, 0, len(identities)+1)
	members = append(members, configInputIdentity{Role: "main", Ordinal: 0, Size: main.Size, SHA256: main.SHA256})
	for i, identity := range identities {
		members = append(members, configInputIdentity{Role: "node_override", Ordinal: i + 1, Size: identity.Size, SHA256: identity.SHA256})
	}
	return selectedStartupInputs{
		config: cfg, overrides: overrides, members: members,
		nodeConfigPath: ctx.GlobalString(pathToNodeConfigs.Name), proxyConfigPath: ctx.GlobalString(pathToProxyConfigs.Name),
		skipDownload: ctx.GlobalBool(skipConfigsDownload.Name), fetchOnly: ctx.GlobalBool(fetchConfigsAndClose.Name),
	}, nil
}

// This deliberately reports only ordinary scalar DTO settings after normal
// flag application, not paths, arbitrary config values, security settings,
// credentials, effective node/proxy configuration, or a launch receipt.
type ordinaryStartupProjection struct {
	NumOfShards                int    `json:"num_of_shards"`
	RoundsPerEpoch             int    `json:"rounds_per_epoch"`
	SupernovaRoundsPerEpoch    int    `json:"supernova_rounds_per_epoch"`
	RoundDurationInMs          int    `json:"round_duration_in_ms"`
	SupernovaRoundDurationInMs int    `json:"supernova_round_duration_in_ms"`
	InitialRound               int64  `json:"initial_round"`
	InitialNonce               uint64 `json:"initial_nonce"`
	InitialEpoch               uint32 `json:"initial_epoch"`
	ServerPort                 int    `json:"server_port"`
	AutoGenerateBlocks         bool   `json:"auto_generate_blocks"`
	BlockTimeInMs              uint64 `json:"block_time_in_ms"`
	OverrideEntries            int    `json:"override_entries"`
	SkipConfigsDownload        bool   `json:"skip_configs_download"`
	FetchConfigsAndClose       bool   `json:"fetch_configs_and_close"`
}

type qualificationConfigBindingReport struct {
	Scope      string                                `json:"scope"`
	Trees      configs.QualificationConfigInspection `json:"pinned_trees"`
	Members    []configInputIdentity                 `json:"members"`
	Projection ordinaryStartupProjection             `json:"ordinary_startup_projection"`
}

func startupProjection(inputs selectedStartupInputs) ordinaryStartupProjection {
	sim := inputs.config.Config.Simulator
	blocks := inputs.config.Config.BlocksGenerator
	return ordinaryStartupProjection{
		NumOfShards: sim.NumOfShards, RoundsPerEpoch: sim.RoundsPerEpoch,
		SupernovaRoundsPerEpoch: sim.SupernovaRoundsPerEpoch, RoundDurationInMs: sim.RoundDurationInMs,
		SupernovaRoundDurationInMs: sim.SupernovaRoundDurationInMs, InitialRound: sim.InitialRound,
		InitialNonce: sim.InitialNonce, InitialEpoch: sim.InitialEpoch, ServerPort: sim.ServerPort,
		AutoGenerateBlocks: blocks.AutoGenerateBlocks, BlockTimeInMs: blocks.BlockTimeInMs,
		OverrideEntries:     len(inputs.overrides.OverridableConfigTomlValues),
		SkipConfigsDownload: inputs.skipDownload, FetchConfigsAndClose: inputs.fetchOnly,
	}
}

// applyNativeStartupScalars applies the exact ordinary selected values to
// the actual node constructor arguments. Keep the upstream conversions and
// optional-value semantics; the other constructor inputs remain owned by
// the normal startup path. No node or listener is constructed here.
func (projection ordinaryStartupProjection) applyNativeStartupScalars(args *chainSimulator.ArgsChainSimulator) {
	args.NumOfShards = uint32(projection.NumOfShards)
	args.RoundDurationInMillis = uint64(projection.RoundDurationInMs)
	args.SupernovaRoundDurationInMillis = uint64(projection.SupernovaRoundDurationInMs)
	args.RoundsPerEpoch = core.OptionalUint64{HasValue: true, Value: uint64(projection.RoundsPerEpoch)}
	args.SupernovaRoundsPerEpoch = core.OptionalUint64{HasValue: true, Value: uint64(projection.SupernovaRoundsPerEpoch)}
	args.InitialRound = projection.InitialRound
	args.InitialNonce = projection.InitialNonce
	args.InitialEpoch = projection.InitialEpoch
}

func (projection ordinaryStartupProjection) blocksGeneratorConfig() config.BlocksGeneratorConfig {
	return config.BlocksGeneratorConfig{AutoGenerateBlocks: projection.AutoGenerateBlocks, BlockTimeInMs: projection.BlockTimeInMs}
}

// qualificationBindingSelection loads the same selected app flag inputs
// for both independent metadata-only reports.
func qualificationBindingSelection(ctx *cli.Context) (*debug.BuildInfo, []byte, string, selectedStartupInputs, error) {
	for _, key := range []string{"manifest", "manifest-sha256"} {
		if ctx.String(key) == "" {
			return nil, nil, "", selectedStartupInputs{}, fmt.Errorf("missing qualification argument %s", key)
		}
	}
	raw, err := os.ReadFile(ctx.String("manifest"))
	if err != nil {
		return nil, nil, "", selectedStartupInputs{}, fmt.Errorf("cannot read qualification configuration manifest")
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil, nil, "", selectedStartupInputs{}, fmt.Errorf("compiled module identity unavailable")
	}
	inputs, err := loadSelectedStartupInputs(ctx, nil)
	if err != nil {
		return nil, nil, "", selectedStartupInputs{}, fmt.Errorf("cannot load selected ordinary startup inputs")
	}
	return info, raw, ctx.String("manifest-sha256"), inputs, nil
}

func qualificationBindingFlags() []cli.Flag {
	return []cli.Flag{cli.StringFlag{Name: "manifest"}, cli.StringFlag{Name: "manifest-sha256"}}
}

func qualificationConfigBindingCommand() cli.Command {
	return cli.Command{
		Name:  "qualification-config-binding",
		Usage: "Read-only bind independently pinned local trees and selected ordinary startup inputs; no simulator start",
		Flags: qualificationBindingFlags(),
		Action: func(ctx *cli.Context) error {
			info, raw, digest, inputs, err := qualificationBindingSelection(ctx)
			if err != nil {
				return err
			}
			// The local trees are the very same global CLI paths which normal
			// startup passes to its configuration fetcher and native loader.
			trees, err := configs.InspectQualificationConfigs(info, raw, digest, inputs.nodeConfigPath, inputs.proxyConfigPath)
			if err != nil {
				return fmt.Errorf("cannot bind pinned qualification configuration trees")
			}
			return json.NewEncoder(ctx.App.Writer).Encode(qualificationConfigBindingReport{
				Scope: qualificationConfigBindingScope, Trees: trees, Members: inputs.members,
				Projection: startupProjection(inputs),
			})
		},
	}
}

const qualificationNativeOrdinaryScope = "ordinary typed native source inputs before simulator adjustment and override; not effective native runtime configuration or qualification acceptance"

type qualificationNativeOrdinaryReport struct {
	Scope      string                                        `json:"scope"`
	Members    []configInputIdentity                         `json:"members"`
	Projection ordinaryStartupProjection                     `json:"ordinary_startup_projection"`
	Native     configs.QualificationNativeOrdinaryInspection `json:"typed_native_source"`
}

func qualificationNativeOrdinaryInputsCommand() cli.Command {
	return cli.Command{
		Name:  "qualification-native-ordinary-inputs",
		Usage: "Load selected pinned ordinary source inputs with native typed loaders; no simulator start",
		Flags: qualificationBindingFlags(),
		Action: func(ctx *cli.Context) error {
			info, raw, digest, inputs, err := qualificationBindingSelection(ctx)
			if err != nil {
				return err
			}
			native, err := configs.InspectQualificationNativeOrdinaryInputs(info, raw, digest, inputs.nodeConfigPath, inputs.proxyConfigPath)
			if err != nil {
				return fmt.Errorf("cannot load pinned ordinary native source inputs")
			}
			return json.NewEncoder(ctx.App.Writer).Encode(qualificationNativeOrdinaryReport{
				Scope: qualificationNativeOrdinaryScope, Members: inputs.members,
				Projection: startupProjection(inputs), Native: native,
			})
		},
	}
}

package configs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"

	"github.com/multiversx/mx-chain-core-go/core"
	native "github.com/multiversx/mx-chain-go/common"
)

// OrdinaryNativeSourceMember identifies the exact pinned bytes delivered
// to a native typed file loader. Roles and ordinals are local report labels.
type OrdinaryNativeSourceMember struct {
	Role    string `json:"role"`
	Ordinal int    `json:"ordinal"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
}

type OrdinaryChainPeriod struct {
	EnableEpoch    uint32 `json:"enable_epoch"`
	RoundDuration  uint64 `json:"round_duration_ms"`
	RoundsPerEpoch int64  `json:"rounds_per_epoch"`
}

type OrdinaryFeeSource struct {
	GasPerDataByte   uint64  `json:"gas_per_data_byte"`
	MinGasPrice      uint64  `json:"min_gas_price"`
	GasPriceModifier float64 `json:"gas_price_modifier"`
}

type OrdinaryGasSource struct {
	StartEpoch           uint32 `json:"start_epoch"`
	NameSHA256           string `json:"name_sha256"`
	SourceSHA256         string `json:"source_sha256"`
	ESDTTransfer         uint64 `json:"esdt_transfer"`
	ESDTNFTMultiTransfer uint64 `json:"esdt_nft_multi_transfer"`
	ESDTLocalMint        uint64 `json:"esdt_local_mint"`
	StorePerByte         uint64 `json:"store_per_byte"`
}

type OrdinaryProxySource struct {
	ServerPort        int `json:"server_port"`
	RequestTimeoutSec int `json:"request_timeout_sec"`
	BlockCacheSec     int `json:"block_cache_sec"`
}

// QualificationNativeOrdinaryInspection is a typed read of ordinary fields
// in pinned source inputs, before simulator adjustment or override. It is
// neither effective native configuration nor a simulator launch receipt.
type QualificationNativeOrdinaryInspection struct {
	Trees        QualificationConfigInspection `json:"pinned_trees"`
	Members      []OrdinaryNativeSourceMember  `json:"native_source_members"`
	ChainPeriods []OrdinaryChainPeriod         `json:"node_chain_periods"`
	Fees         OrdinaryFeeSource             `json:"node_fee_source"`
	Schedules    []OrdinaryGasSource           `json:"node_schedule_sources"`
	Proxy        OrdinaryProxySource           `json:"proxy_source"`
}

// InspectQualificationNativeOrdinaryInputs loads a narrow ordinary
// projection through loaders used by the native node and proxy assembly.
// Use only the bytes retained by the existing compiled-module/tree check.
// Native loaders take filenames, so materialize those selected members only
// into an owned, private temporary directory and remove it before returning.
// Neither the configuration fetcher nor any node/proxy constructor is run.
func InspectQualificationNativeOrdinaryInputs(info *debug.BuildInfo, manifest []byte, digest, nodeSource, proxySource string) (out QualificationNativeOrdinaryInspection, resultErr error) {
	inputs, err := readQualificationConfigInputs(info, manifest, digest, nodeSource, proxySource)
	if err != nil {
		return out, err
	}
	root, err := os.MkdirTemp("", "ordinary-native-config-")
	if err != nil {
		return out, err
	}
	defer func() {
		resultErr = errors.Join(resultErr, os.RemoveAll(root))
		if resultErr != nil {
			out = QualificationNativeOrdinaryInspection{}
		}
	}()

	out.Trees = inspectionForInputs(inputs, digest)
	out.Members = make([]OrdinaryNativeSourceMember, 0)
	out.ChainPeriods = make([]OrdinaryChainPeriod, 0)
	out.Schedules = make([]OrdinaryGasSource, 0)

	// Only fixed local filenames reach the native parsers; a source member's
	// name never becomes an arbitrary filesystem path.
	stage := func(tree map[string][]byte, member, role string) (string, OrdinaryNativeSourceMember, error) {
		body, ok := tree[member]
		if !ok {
			return "", OrdinaryNativeSourceMember{}, fmt.Errorf("ordinary source member unavailable")
		}
		receipt := OrdinaryNativeSourceMember{Role: role, Ordinal: len(out.Members), Size: len(body), SHA256: digestBytes(body)}
		file := filepath.Join(root, strconv.Itoa(receipt.Ordinal)+".toml")
		if err := os.WriteFile(file, body, 0600); err != nil {
			return "", OrdinaryNativeSourceMember{}, err
		}
		out.Members = append(out.Members, receipt)
		return file, receipt, nil
	}

	main, _, err := stage(inputs.node, "config.toml", "node-main")
	if err != nil {
		return out, err
	}
	node, err := native.LoadMainConfig(main)
	if err != nil {
		return out, err
	}
	for _, period := range node.GeneralSettings.ChainParametersByEpoch {
		out.ChainPeriods = append(out.ChainPeriods, OrdinaryChainPeriod{period.EnableEpoch, period.RoundDuration, period.RoundsPerEpoch})
	}

	economics, _, err := stage(inputs.node, "economics.toml", "node-economics")
	if err != nil {
		return out, err
	}
	fees, err := native.LoadEconomicsConfig(economics)
	if err != nil {
		return out, err
	}
	// These are ordinary numeric input fields, never arbitrary source text.
	perByte, err := strconv.ParseUint(fees.FeeSettings.GasPerDataByte, 10, 64)
	if err != nil {
		return out, fmt.Errorf("ordinary gas-per-byte source is not a uint64")
	}
	minimum, err := strconv.ParseUint(fees.FeeSettings.MinGasPrice, 10, 64)
	if err != nil {
		return out, fmt.Errorf("ordinary minimum gas-price source is not a uint64")
	}
	out.Fees = OrdinaryFeeSource{perByte, minimum, fees.FeeSettings.GasPriceModifier}

	epochs, _, err := stage(inputs.node, "enableEpochs.toml", "node-epochs")
	if err != nil {
		return out, err
	}
	epochConfig, err := native.LoadEpochConfig(epochs)
	if err != nil {
		return out, err
	}
	for _, selection := range epochConfig.GasSchedule.GasScheduleByEpochs {
		filename := selection.FileName
		if filename == "" || filepath.Base(filename) != filename || filepath.Ext(filename) != ".toml" {
			return out, fmt.Errorf("unsupported ordinary schedule source member name")
		}
		file, receipt, stageErr := stage(inputs.node, "gasSchedules/"+filename, "node-gas-schedule")
		if stageErr != nil {
			return out, stageErr
		}
		schedule, loadErr := loadOrdinaryGasSource(file)
		if loadErr != nil {
			return out, loadErr
		}
		source := OrdinaryGasSource{StartEpoch: selection.StartEpoch, NameSHA256: digestBytes([]byte(filename)), SourceSHA256: receipt.SHA256}
		if source.ESDTTransfer, err = ordinaryCost(schedule, "BuiltInCost", "ESDTTransfer"); err != nil {
			return out, err
		}
		if source.ESDTNFTMultiTransfer, err = ordinaryCost(schedule, "BuiltInCost", "ESDTNFTMultiTransfer"); err != nil {
			return out, err
		}
		if source.ESDTLocalMint, err = ordinaryCost(schedule, "BuiltInCost", "ESDTLocalMint"); err != nil {
			return out, err
		}
		if source.StorePerByte, err = ordinaryCost(schedule, "BaseOperationCost", "StorePerByte"); err != nil {
			return out, err
		}
		out.Schedules = append(out.Schedules, source)
	}

	proxy, _, err := stage(inputs.proxy, "config.toml", "proxy-main")
	if err != nil {
		return out, err
	}
	proxyConfig, err := loadProxyMainConfig(proxy)
	if err != nil {
		return out, err
	}
	settings := proxyConfig.GeneralSettings
	out.Proxy = OrdinaryProxySource{settings.ServerPort, settings.RequestTimeoutSec, settings.BlockCacheDurationSec}
	return out, nil
}

func digestBytes(body []byte) string {
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

func loadOrdinaryGasSource(filename string) (map[string]map[string]uint64, error) {
	// The pinned native loader expects a table of nonnegative integer
	// tables. Check that ordinary source shape before invoking that exact
	// loader, against our owned immutable staged file.
	raw, err := core.LoadTomlFileToMap(filename)
	if err != nil {
		return nil, err
	}
	for _, value := range raw {
		group, ok := value.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("ordinary gas source must contain integer tables")
		}
		for _, cost := range group {
			n, ok := cost.(int64)
			if !ok || n < 0 {
				return nil, fmt.Errorf("ordinary gas source entries must be nonnegative integers")
			}
		}
	}
	return native.LoadGasScheduleConfig(filename)
}

func ordinaryCost(schedule map[string]map[string]uint64, group, name string) (uint64, error) {
	cost, ok := schedule[group][name]
	if !ok {
		return 0, fmt.Errorf("ordinary gas source entry unavailable")
	}
	return cost, nil
}

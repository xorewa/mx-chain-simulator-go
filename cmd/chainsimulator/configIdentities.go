package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/pelletier/go-toml"
	"github.com/urfave/cli"

	"github.com/multiversx/mx-chain-simulator-go/config"
)

const configIdentitiesScope = "selected local simulator configuration inputs; not effective runtime configuration"

type configInputIdentity struct {
	Role    string `json:"role"`
	Ordinal int    `json:"ordinal"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
}

type configInputIdentityReport struct {
	Scope   string                `json:"scope"`
	Members []configInputIdentity `json:"members"`
}

func configIdentitiesCommand() cli.Command {
	return cli.Command{
		Name:  "config-identities",
		Usage: "Report selected local main and override configuration file identities without starting the simulator",
		Action: func(ctx *cli.Context) error {
			report, err := selectedConfigIdentities(ctx.GlobalString(configurationFile.Name), determineOverrideConfigFiles(ctx))
			if err != nil {
				return err
			}
			return json.NewEncoder(ctx.App.Writer).Encode(report)
		},
	}
}

func selectedConfigIdentities(mainPath string, overridePaths []string) (configInputIdentityReport, error) {
	report := configInputIdentityReport{Scope: configIdentitiesScope}
	mainIdentity, err := readConfigIdentity(mainPath, "main", 0, &config.Config{})
	if err != nil {
		return configInputIdentityReport{}, err
	}
	report.Members = append(report.Members, mainIdentity)

	for i, path := range overridePaths {
		identity, err := readConfigIdentity(path, "node_override", i+1, &config.OverrideConfigs{})
		if err != nil {
			return configInputIdentityReport{}, err
		}
		report.Members = append(report.Members, identity)
	}

	return report, nil
}

func readConfigIdentity(path, role string, ordinal int, target interface{}) (configInputIdentity, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return configInputIdentity{}, fmt.Errorf("cannot read selected %s configuration member %d", role, ordinal)
	}
	// Decode exactly the bytes that are hashed, using the same TOML decoder as the
	// ordinary loader. Do not serialize decoded values or report machine paths.
	if err = toml.NewDecoder(bytes.NewReader(raw)).Decode(target); err != nil {
		return configInputIdentity{}, fmt.Errorf("cannot decode selected %s configuration member %d", role, ordinal)
	}
	sum := sha256.Sum256(raw)
	return configInputIdentity{
		Role: role, Ordinal: ordinal, Size: len(raw), SHA256: hex.EncodeToString(sum[:]),
	}, nil
}

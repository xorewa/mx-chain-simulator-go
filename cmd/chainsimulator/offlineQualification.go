package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs"
	"github.com/urfave/cli"
)

// This separate command only stages qualification inputs. The normal simulator
// action, ordinary fetch and skip-download semantics remain unchanged.
func qualificationConfigsCommand() cli.Command {
	return cli.Command{
		Name:  "qualification-configs",
		Usage: "Stage independently pinned local node and proxy configuration without launching the simulator",
		Flags: []cli.Flag{
			cli.StringFlag{Name: "manifest"}, cli.StringFlag{Name: "manifest-sha256"},
			cli.StringFlag{Name: "node-source"}, cli.StringFlag{Name: "proxy-source"}, cli.StringFlag{Name: "output"},
		},
		Action: func(ctx *cli.Context) error {
			for _, key := range []string{"manifest", "manifest-sha256", "node-source", "proxy-source", "output"} {
				if ctx.String(key) == "" {
					return fmt.Errorf("missing qualification argument %s", key)
				}
			}
			raw, err := os.ReadFile(ctx.String("manifest"))
			if err != nil {
				return err
			}
			info, ok := debug.ReadBuildInfo()
			if !ok {
				return fmt.Errorf("compiled module identity unavailable")
			}
			return configs.StageQualificationConfigs(info, raw, ctx.String("manifest-sha256"), ctx.String("node-source"), ctx.String("proxy-source"), ctx.String("output"))
		},
	}
}

package main

import (
	"flag"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

// Exercise only in-memory configuration field precedence; no app action or listener.
func TestQualSP214OrdinaryPortConfigDTO(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantPort int
	}{
		{"unset preserves config", nil, 8123},
		{"explicit overrides config", []string{"--server-port", "8124"}, 8124},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := flag.NewFlagSet("ordinary-config", flag.ContinueOnError)
			serverPort.Apply(set)
			require.NoError(t, set.Parse(tc.args))
			ctx := cli.NewContext(cli.NewApp(), set, nil)

			var got config.Config
			got.Config.Simulator.ServerPort = 8123
			got.Config.Logs.LogFilePrefix = "ordinary-report"
			want := got
			want.Config.Simulator.ServerPort = tc.wantPort

			applyFlags(ctx, &got)
			require.Equal(t, want, got)
		})
	}
}

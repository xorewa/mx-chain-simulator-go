//go:build drwa_sp214_local_lifecycle

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

// This explicitly selected local lifecycle check is not a selected-release
// qualification. The proxy binds a wildcard address, so fail closed unless
// the test process is in a network namespace containing loopback only.
func TestQualR24SP214LocalNativeLifecycle(t *testing.T) {
	interfaces, err := net.Interfaces()
	require.NoError(t, err)
	require.NotEmpty(t, interfaces)
	for _, iface := range interfaces {
		require.NotZero(t, iface.Flags&net.FlagLoopback, "isolated loopback namespace required")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("TMPDIR", t.TempDir())

	moduleConfig := func(module, component string) string {
		t.Helper()
		body, e := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module).Output()
		require.NoError(t, e)
		dir := strings.TrimSpace(string(body))
		require.True(t, filepath.IsAbs(dir))
		path := filepath.Join(dir, "cmd", component, "config")
		require.DirExists(t, path)
		return path
	}
	nodeConfig := moduleConfig("github.com/multiversx/mx-chain-go", "node")
	proxyConfig := moduleConfig("github.com/multiversx/mx-chain-proxy-go", "proxy")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())

	app := newSimulatorApp()
	flags := flag.NewFlagSet("local-lifecycle", flag.ContinueOnError)
	for _, f := range app.Flags {
		f.Apply(flags)
	}
	require.NoError(t, flags.Parse([]string{
		"--config", "./config/config.toml",
		"--node-override-config", "./config/nodeOverrideDefault.toml",
		"--node-configs", nodeConfig, "--proxy-configs", proxyConfig,
		"--skip-configs-download", "--server-port", strconv.Itoa(port),
		"--num-of-shards", "1", "--auto-generate-blocks=false", "--log-level", "*:ERROR",
	}))
	ctx := cli.NewContext(app, flags, nil)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(transport.CloseIdleConnections)

	done := make(chan error, 1)
	go func() { done <- startChainSimulator(ctx) }()
	finished := false
	shutdown := func() (*http.Response, error) {
		return client.Post(base+"/simulator/shutdown", "application/json", nil)
	}
	t.Cleanup(func() {
		if finished {
			return
		}
		response, e := shutdown()
		if e == nil {
			_ = response.Body.Close()
		}
		select {
		case <-done:
		case <-time.After(15 * time.Second):
		}
	})

	type observer struct {
		Port int `json:"api-port"`
	}
	type responseDTO struct {
		Data  map[uint32]observer `json:"data"`
		Error string              `json:"error"`
		Code  string              `json:"code"`
	}
	var observations responseDTO
	deadline := time.After(90 * time.Second)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	ready := false
	for !ready {
		select {
		case e := <-done:
			finished = true
			require.NoError(t, e)
			t.Fatal("native startup returned before proxy became available")
		case <-deadline:
			t.Fatal("local native proxy did not become available")
		case <-ticker.C:
			response, e := client.Get(base + "/simulator/observers")
			if e != nil {
				continue
			}
			e = json.NewDecoder(response.Body).Decode(&observations)
			_ = response.Body.Close()
			require.NoError(t, e)
			require.Equal(t, http.StatusOK, response.StatusCode)
			ready = true
		}
	}
	require.Equal(t, "successful", observations.Code)
	require.Empty(t, observations.Error)
	require.Len(t, observations.Data, 2)
	ports := map[int]bool{port: true}
	for _, shardID := range []uint32{0, core.MetachainShardId} {
		entry, ok := observations.Data[shardID]
		require.True(t, ok)
		require.Positive(t, entry.Port)
		require.False(t, ports[entry.Port], "native and proxy listeners must be distinct")
		ports[entry.Port] = true
		// Read the actual ordinary block produced by the startup prelude.
		response, e := client.Get(fmt.Sprintf("http://127.0.0.1:%d/block/by-nonce/1", entry.Port))
		require.NoError(t, e)
		var block struct {
			Data struct {
				Block struct {
					Nonce uint64 `json:"nonce"`
					Shard uint32 `json:"shard"`
					Hash  string `json:"hash"`
				} `json:"block"`
			} `json:"data"`
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		e = json.NewDecoder(response.Body).Decode(&block)
		_ = response.Body.Close()
		require.NoError(t, e)
		require.Equal(t, http.StatusOK, response.StatusCode)
		require.Equal(t, "successful", block.Code)
		require.Empty(t, block.Error)
		require.Equal(t, uint64(1), block.Data.Block.Nonce)
		require.Equal(t, shardID, block.Data.Block.Shard)
		require.Len(t, block.Data.Block.Hash, 64)
	}
	response, err := shutdown()
	require.NoError(t, err)
	var message map[string]string
	err = json.NewDecoder(response.Body).Decode(&message)
	_ = response.Body.Close()
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, map[string]string{"message": "shutdown initiated"}, message)
	select {
	case e := <-done:
		finished = true
		require.NoError(t, e)
	case <-time.After(30 * time.Second):
		t.Fatal("simulator did not shut down")
	}
	for p := range ports {
		conn, e := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", p), time.Second)
		if conn != nil {
			_ = conn.Close()
		}
		require.ErrorIs(t, e, syscall.ECONNREFUSED, "native and proxy listeners must be closed after startup returns")
	}
}

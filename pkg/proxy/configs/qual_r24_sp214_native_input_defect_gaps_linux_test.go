package configs

import (
	"encoding/json"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	native "github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

type r24SP214OrdinaryFixture struct {
	node, proxy, scratch  string
	nodeFiles, proxyFiles map[string]string
	info                  *debug.BuildInfo
}

func newR24SP214OrdinaryFixture(t *testing.T) r24SP214OrdinaryFixture {
	t.Helper()
	f := r24SP214OrdinaryFixture{node: t.TempDir(), proxy: t.TempDir(), scratch: t.TempDir()}
	f.nodeFiles, f.proxyFiles = ordinaryNativeFixtureFiles()
	t.Setenv("TMPDIR", f.scratch)
	for root, files := range map[string]map[string]string{f.node: f.nodeFiles, f.proxy: f.proxyFiles} {
		for name, body := range files {
			file := filepath.Join(root, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
			require.NoError(t, os.WriteFile(file, []byte(body), 0600))
		}
	}
	f.info = &debug.BuildInfo{Deps: []*debug.Module{
		{Path: "github.com/multiversx/mx-chain-go", Version: "v1.0.0", Sum: "ordinary-node-specimen"},
		{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "ordinary-proxy-specimen"},
	}}
	return f
}
func (f r24SP214OrdinaryFixture) manifest(t *testing.T) []byte {
	t.Helper()
	pin := func(i int, files map[string]string) QualificationConfigPin {
		d := f.info.Deps[i]
		return QualificationConfigPin{Path: d.Path, Version: d.Version, Sum: d.Sum, TreeSum: ordinaryFixtureTreeSum(files)}
	}
	raw, err := json.Marshal(QualificationConfigManifest{Node: pin(0, f.nodeFiles), Proxy: pin(1, f.proxyFiles)})
	require.NoError(t, err)
	return raw
}
func (f r24SP214OrdinaryFixture) inspect(t *testing.T) (QualificationNativeOrdinaryInspection, error) {
	t.Helper()
	raw := f.manifest(t)
	return InspectQualificationNativeOrdinaryInputs(f.info, raw, digestBytes(raw), f.node, f.proxy)
}
func (f r24SP214OrdinaryFixture) unchanged(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(f.scratch)
	require.NoError(t, err)
	require.Empty(t, entries)
	for root, files := range map[string]map[string]string{f.node: f.nodeFiles, f.proxy: f.proxyFiles} {
		for name, body := range files {
			r24SP214CheckFile(t, filepath.Join(root, name), []byte(body))
		}
	}
}
func (f r24SP214OrdinaryFixture) control(t *testing.T) {
	t.Helper()
	got, err := f.inspect(t)
	require.NoError(t, err)
	require.Equal(t, []OrdinaryChainPeriod{{EnableEpoch: 2, RoundDuration: 6000, RoundsPerEpoch: 12}}, got.ChainPeriods)
	require.Equal(t, OrdinaryFeeSource{GasPerDataByte: 17, MinGasPrice: 23, GasPriceModifier: 0.25}, got.Fees)
	require.Len(t, got.Schedules, 1)
	require.EqualValues(t, 17, got.Schedules[0].ESDTTransfer)
	require.Equal(t, OrdinaryProxySource{ServerPort: 8123, RequestTimeoutSec: 5, BlockCacheSec: 13}, got.Proxy)
	f.unchanged(t)
}

func TestQualR24SP214NativeInputExactLoaderRefusals(t *testing.T) {
	const schedule = "gasSchedules/gasScheduleV1.toml"
	for _, tc := range []struct {
		name, member string
		proxy        bool
		loader       func(string) error
	}{
		{"main", "config.toml", false, func(p string) error { _, e := native.LoadMainConfig(p); return e }},
		{"economics", "economics.toml", false, func(p string) error { _, e := native.LoadEconomicsConfig(p); return e }},
		{"epochs", "enableEpochs.toml", false, func(p string) error { _, e := native.LoadEpochConfig(p); return e }},
		{"schedule", schedule, false, func(p string) error { _, e := loadOrdinaryGasSource(p); return e }},
		{"proxy", "config.toml", true, func(p string) error { _, e := loadProxyMainConfig(p); return e }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newR24SP214OrdinaryFixture(t)
			f.control(t)
			root, files := f.node, f.nodeFiles
			if tc.proxy {
				root, files = f.proxy, f.proxyFiles
			}
			p := filepath.Join(root, tc.member)
			before := files[tc.member]
			files[tc.member] = "label = [\n"
			require.NoError(t, os.WriteFile(p, []byte(files[tc.member]), 0600))
			// The exact native loader's parse result is the expected diagnostic,
			// independent of the staging/inspection wrapper under test.
			expected := tc.loader(p)
			require.Error(t, expected)
			var got QualificationNativeOrdinaryInspection
			var err error
			require.NotPanics(t, func() { got, err = f.inspect(t) })
			require.EqualError(t, err, expected.Error())
			require.Equal(t, QualificationNativeOrdinaryInspection{}, got)
			f.unchanged(t)
			files[tc.member] = before
			require.NoError(t, os.WriteFile(p, []byte(before), 0600))
			f.control(t)
		})
	}
}
func TestQualR24SP214NativeInputManifestAndScheduleRefusals(t *testing.T) {
	f := newR24SP214OrdinaryFixture(t)
	f.control(t)
	manifest := f.manifest(t)
	got, err := InspectQualificationNativeOrdinaryInputs(f.info, manifest, "invalid", f.node, f.proxy)
	require.EqualError(t, err, "qualification configuration manifest digest differs")
	require.Equal(t, QualificationNativeOrdinaryInspection{}, got)
	f.unchanged(t)
	f.control(t)
	original := f.nodeFiles["enableEpochs.toml"]
	scheduleBody := f.nodeFiles["gasSchedules/gasScheduleV1.toml"]
	for _, member := range []string{"gasScheduleV1.txt", "nested/gasScheduleV1.toml"} {
		t.Run(member, func(t *testing.T) {
			// The real pinned tree contains the selected member. Only its
			// ordinary name is invalid, not its presence or digest.
			rel := "gasSchedules/" + member
			p := filepath.Join(f.node, rel)
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0700))
			require.NoError(t, os.WriteFile(p, []byte(scheduleBody), 0600))
			f.nodeFiles[rel] = scheduleBody
			f.nodeFiles["enableEpochs.toml"] = strings.Replace(original, "gasScheduleV1.toml", member, 1)
			require.NoError(t, os.WriteFile(filepath.Join(f.node, "enableEpochs.toml"), []byte(f.nodeFiles["enableEpochs.toml"]), 0600))
			raw := f.manifest(t)
			_, err := InspectQualificationConfigs(f.info, raw, digestBytes(raw), f.node, f.proxy)
			require.NoError(t, err)
			got, err := f.inspect(t)
			require.EqualError(t, err, "unsupported ordinary schedule source member name")
			require.Equal(t, QualificationNativeOrdinaryInspection{}, got)
			f.unchanged(t)
			require.NoError(t, os.Remove(p))
			delete(f.nodeFiles, rel)
			if member == "nested/gasScheduleV1.toml" {
				require.NoError(t, os.Remove(filepath.Dir(p)))
			}
			f.nodeFiles["enableEpochs.toml"] = original
			require.NoError(t, os.WriteFile(filepath.Join(f.node, "enableEpochs.toml"), []byte(original), 0600))
			f.control(t)
		})
	}
	for _, tc := range []struct{ body, expected string }{
		{"label = \"ordinary\"\n", "ordinary gas source must contain integer tables"},
		{"[BuiltInCost]\nESDTTransfer = \"ordinary\"\n", "ordinary gas source entries must be nonnegative integers"},
	} {
		t.Run(tc.expected, func(t *testing.T) {
			rel := "gasSchedules/gasScheduleV1.toml"
			p := filepath.Join(f.node, rel)
			f.nodeFiles[rel] = tc.body
			require.NoError(t, os.WriteFile(p, []byte(tc.body), 0600))
			var got QualificationNativeOrdinaryInspection
			var err error
			require.NotPanics(t, func() { got, err = f.inspect(t) })
			require.EqualError(t, err, tc.expected)
			require.Equal(t, QualificationNativeOrdinaryInspection{}, got)
			f.unchanged(t)
			f.nodeFiles[rel] = scheduleBody
			require.NoError(t, os.WriteFile(p, []byte(scheduleBody), 0600))
			f.control(t)
		})
	}
}

// The process-local file-size limit is applied only to an isolated child
// containing test-owned ordinary inputs. The child restores its limit before
// checking conformance, so failure is an assertion rather than a signal.
func TestQualR24SP214NativeInputStageWriteRefusal(t *testing.T) {
	const child = "R24_SP214_NATIVE_WRITE_CHILD"
	if os.Getenv(child) != "1" {
		exe, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.Command(exe, "-test.run=^TestQualR24SP214NativeInputStageWriteRefusal$")
		cmd.Env = append(os.Environ(), child+"=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Equal(t, 0, cmd.ProcessState.ExitCode())
		return
	}
	f := newR24SP214OrdinaryFixture(t)
	f.control(t)
	var prior syscall.Rlimit
	require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &prior))
	signal.Ignore(syscall.SIGXFSZ)
	limited := prior
	limited.Cur = 1
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited))
	got, err := f.inspect(t)
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &prior))
	require.ErrorIs(t, err, syscall.EFBIG)
	var pe *os.PathError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "write", pe.Op)
	require.Equal(t, "0.toml", filepath.Base(pe.Path))
	require.Equal(t, QualificationNativeOrdinaryInspection{}, got)
	f.unchanged(t)
	f.control(t)
}

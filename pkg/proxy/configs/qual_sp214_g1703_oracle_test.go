//go:build drwa_qualification

package configs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The independently admitted digest is supplied by the coordinator, not by
// this producer. Hash exactly the bytes that are parsed, not a second read.
type g1703Oracle map[string]json.RawMessage

func readG1703Oracle(path, digest string) (g1703Oracle, error) {
	return readG1703OracleWithCheck(path, digest, nil)
}

func readG1703OracleWithCheck(path, digest string, check func([]byte) error) (g1703Oracle, error) {
	if path == "" || digest == "" {
		return nil, fmt.Errorf("missing admitted G17.03 model")
	}
	if !qualSP214PublicIsSHA256(digest) {
		return nil, fmt.Errorf("invalid admitted G17.03 SHA-256")
	}
	if _, err := qualSP214CheckFile(path, digest); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 1<<20 {
		return nil, fmt.Errorf("G17.03 model exceeds size bound")
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("admitted G17.03 model SHA-256 mismatch")
	}
	if check != nil {
		if err := check(body); err != nil {
			return nil, err
		}
	}
	var expected g1703Oracle
	dec := json.NewDecoder(bytes.NewReader(body))
	if err = dec.Decode(&expected); err != nil {
		return nil, err
	}
	if err = dec.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing G17.03 model data")
	}
	if string(expected["schema"]) != `"sp214-g1703-expected-v3"` || string(expected["case"]) != `"G17.03"` {
		return nil, fmt.Errorf("incorrect G17.03 model identity")
	}
	return expected, nil
}

// The previous round-22 expectation bytes are still pinned. Only the exact
// simulator identity field may change; pinning the new full-file digest in
// the same Git commit would introduce a circular commit-hash dependency.
// The independently admitted full digest is checked on the bytes parsed.
const (
	g1703PreviousSimulator         = "dfc2d039d97eaa82e475351e995d50b4d260b6d7"
	g1703Round22ExpectationsSHA256 = "6d6d48ca5fbd7e1aaf335019cf4d3a0add0010a5dc27b30101caac4be53d7906"
)

func g1703CheckSimulatorRebinding(body []byte, candidate, previousDigest string) error {
	revision, err := hex.DecodeString(candidate)
	if err != nil || len(revision) != 20 || candidate != strings.ToLower(candidate) {
		return fmt.Errorf("exact candidate simulator commit required")
	}
	field := []byte(fmt.Sprintf(`"simulator": %q`, candidate))
	if bytes.Count(body, field) != 1 {
		return fmt.Errorf("G17.03 model simulator identity differs from admitted candidate")
	}
	previous := []byte(fmt.Sprintf(`"simulator": %q`, g1703PreviousSimulator))
	normalized := bytes.Replace(body, field, previous, 1)
	if qualSP214PublicSHA256(normalized) != previousDigest {
		return fmt.Errorf("G17.03 model bytes differ beyond simulator rebinding")
	}
	return nil
}

func TestG1703CandidateBindingControls(t *testing.T) {
	// Inert expectations, never an admitted case oracle.
	previous := []byte(fmt.Sprintf(`{"basis":{"simulator": %q},"outcome":7}`, g1703PreviousSimulator))
	digest := qualSP214PublicSHA256(previous)
	candidate := strings.Repeat("a", 40)
	rebound := bytes.Replace(previous, []byte(g1703PreviousSimulator), []byte(candidate), 1)
	require.NoError(t, g1703CheckSimulatorRebinding(rebound, candidate, digest))
	require.ErrorContains(t, g1703CheckSimulatorRebinding(previous, candidate, digest), "identity differs")
	require.ErrorContains(t, g1703CheckSimulatorRebinding(rebound, strings.Repeat("b", 40), digest), "identity differs")
	require.ErrorContains(t, g1703CheckSimulatorRebinding(rebound, "", digest), "exact candidate")
	require.ErrorContains(t, g1703CheckSimulatorRebinding(bytes.Replace(rebound, []byte("7"), []byte("8"), 1), candidate, digest), "bytes differ")
	duplicate := bytes.Replace(rebound, []byte(`"outcome":7`), []byte(fmt.Sprintf(`"simulator": %q,"outcome":7`, candidate)), 1)
	require.ErrorContains(t, g1703CheckSimulatorRebinding(duplicate, candidate, digest), "identity differs")

	// Explicit producer readback of the candidate artifacts, without entering
	// any runtime case or granting independent admission.
	if path := os.Getenv("SP214_REBINDING_MODEL_ORACLE"); path != "" {
		t.Run("candidate artifact readback", func(t *testing.T) {
			candidate, _, err := qualSP214OracleBasis(os.Getenv("SP214_REBINDING_MODEL_SHA256"), qualSP214ReviewedNativeSHA)
			require.NoError(t, err)
			model, err := readG1703OracleWithCheck(path, os.Getenv("SP214_REBINDING_MODEL_SHA256"), func(body []byte) error {
				return g1703CheckSimulatorRebinding(body, candidate, g1703Round22ExpectationsSHA256)
			})
			require.NoError(t, err)
			require.Equal(t, candidate, g1703Expected[string](t, model, "basis.simulator"))
			require.Equal(t, os.Getenv("SP214_NODE_COMMIT"), g1703Expected[string](t, model, "basis.node"))
			require.Equal(t, os.Getenv("SP214_COMMON_COMMIT"), g1703Expected[string](t, model, "basis.vmcommon"))
			t.Setenv("SP214_CASE_ORACLE", os.Getenv("SP214_REBINDING_PUBLIC_ORACLE"))
			t.Setenv("SP214_CASE_ORACLE_SHA256", os.Getenv("SP214_REBINDING_PUBLIC_SHA256"))
			require.NoError(t, qualSP214CheckCaseOracle())
			public := qualSP214LoadPublicExpectedOracle(t)
			require.NotNil(t, public.SelectedNodeConfig)
			require.NotNil(t, public.CompiledCLIConfig)
			qualSP214RequirePublicConfigExpected(t, *public.SelectedNodeConfig)
			qualSP214RequirePublicConfigExpected(t, public.CompiledCLIConfig.InProcess)
			qualSP214RequirePublicAcquisitionExpected(t, public.CompiledCLIConfig.Acquisition)
			if os.Getenv("SP214_REFERENCE_ORACLE_COMMIT") != "" {
				t.Run("reference rejects wrong delta", func(t *testing.T) {
					t.Setenv("SP214_REFERENCE_DELTA_SHA256", strings.Repeat("0", 64))
					_, _, err := qualSP214OracleBasis(os.Getenv("SP214_REBINDING_MODEL_SHA256"), qualSP214ReviewedNativeSHA)
					require.ErrorContains(t, err, "test delta differs")
				})
				t.Run("reference rejects wrong parent", func(t *testing.T) {
					t.Setenv("SP214_REFERENCE_ORACLE_COMMIT", strings.Repeat("0", 40))
					_, _, err := qualSP214OracleBasis(os.Getenv("SP214_REBINDING_MODEL_SHA256"), qualSP214ReviewedNativeSHA)
					require.ErrorContains(t, err, "exact reviewed parent")
				})
				t.Run("reference rejects wrong oracle", func(t *testing.T) {
					_, _, err := qualSP214OracleBasis(strings.Repeat("0", 64), qualSP214ReviewedNativeSHA)
					require.ErrorContains(t, err, "exact reviewed parent")
				})
			}
		})
	}
}

// Missing keys, nulls and wrong field types fail rather than becoming Go zero
// values. Expected values are read from the model, never from simulator output.
func g1703Expected[T any](t *testing.T, model g1703Oracle, path string) T {
	t.Helper()
	keys := strings.Split(path, ".")
	for i, key := range keys {
		raw, ok := model[key]
		require.True(t, ok, "missing model field %s", path)
		require.NotEqual(t, "null", string(raw), "null model field %s", path)
		if i == len(keys)-1 {
			var v T
			require.NoError(t, json.Unmarshal(raw, &v), "model field %s", path)
			return v
		}
		model = nil
		require.NoError(t, json.Unmarshal(raw, &model), "model object %s", key)
	}
	panic("unreachable")
}

func TestG1703OracleReaderRefusesUnboundInput(t *testing.T) {
	// Inert parser-control fixture, not a qualification oracle.
	body := []byte(`{"schema":"sp214-g1703-expected-v3","case":"G17.03","fixture":{"value":7}}`)
	path := filepath.Join(t.TempDir(), "g1703-expected-v3.json")
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	_, err := readG1703Oracle("", digest)
	require.ErrorContains(t, err, "missing admitted")
	_, err = readG1703Oracle(path, digest)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, body, 0600))
	_, err = readG1703Oracle(path, "")
	require.ErrorContains(t, err, "missing admitted")
	_, err = readG1703Oracle(path, strings.Repeat("0", 64))
	require.ErrorContains(t, err, "SHA-256 mismatch")
	model, err := readG1703Oracle(path, digest)
	require.NoError(t, err)
	require.Equal(t, 7, g1703Expected[int](t, model, "fixture.value"))
	wrong := []byte(`{"schema":"other","case":"G17.03"}`)
	require.NoError(t, os.WriteFile(path, wrong, 0600))
	_, err = readG1703Oracle(path, fmt.Sprintf("%x", sha256.Sum256(wrong)))
	require.ErrorContains(t, err, "incorrect G17.03 model identity")
}

// A pure comparator for observations. Its controls do not change native node
// wiring or exercise a production isolation fault.
type g1703View struct {
	Root    []byte
	Journal int
	Nonce   uint64
	Balance string
}

func g1703CompareView(before, after g1703View) error {
	if !bytes.Equal(before.Root, after.Root) {
		return fmt.Errorf("live root differs")
	}
	if before.Journal != after.Journal {
		return fmt.Errorf("live journal differs")
	}
	if before.Nonce != after.Nonce {
		return fmt.Errorf("live nonce differs")
	}
	if before.Balance != after.Balance {
		return fmt.Errorf("live balance differs")
	}
	return nil
}

func TestG1703ObservationComparator(t *testing.T) {
	before := g1703View{Root: []byte("inert root"), Journal: 7, Nonce: 8, Balance: "9"}
	require.NoError(t, g1703CompareView(before, before))
	for _, tc := range []struct {
		name    string
		perturb func(*g1703View)
	}{
		{"root", func(v *g1703View) { v.Root = []byte("different fixture root") }},
		{"journal", func(v *g1703View) { v.Journal++ }},
		{"nonce", func(v *g1703View) { v.Nonce++ }},
		{"balance", func(v *g1703View) { v.Balance = "10" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := before
			tc.perturb(&after)
			require.ErrorContains(t, g1703CompareView(before, after), "live "+tc.name+" differs")
		})
	}
}

// A missing account is distinguishable from an existing account whose
// serialized representation or balance happens to be empty.
type g1703RecordView struct {
	Present      bool
	AccountBytes []byte
	DataValue    []byte
}

func g1703CompareRecord(before, after g1703RecordView) error {
	if before.Present != after.Present {
		return fmt.Errorf("live account presence differs")
	}
	if !bytes.Equal(before.AccountBytes, after.AccountBytes) {
		return fmt.Errorf("live account bytes differ")
	}
	if !bytes.Equal(before.DataValue, after.DataValue) {
		return fmt.Errorf("live selected record differs")
	}
	return nil
}

func TestG1703RecordComparator(t *testing.T) {
	before := g1703RecordView{Present: true, AccountBytes: []byte("synthetic account"), DataValue: []byte("synthetic record")}
	require.NoError(t, g1703CompareRecord(before, before))
	for _, tc := range []struct {
		name    string
		perturb func(*g1703RecordView)
	}{
		{"account presence", func(v *g1703RecordView) { v.Present = false }},
		{"account bytes", func(v *g1703RecordView) { v.AccountBytes = []byte("other synthetic account") }},
		{"selected record", func(v *g1703RecordView) { v.DataValue = []byte("other synthetic record") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := before
			tc.perturb(&after)
			expected := "live " + tc.name + " differs"
			if tc.name == "account bytes" {
				expected = "live account bytes differ"
			}
			require.EqualError(t, g1703CompareRecord(before, after), expected)
		})
	}
}

// Direct block identity uses the independently captured current header, not
// the query response. Controls below perturb only synthetic observations.
type g1703HeaderView struct {
	Hash, Root   []byte
	Nonce, Round uint64
	Epoch        uint32
	Present      bool
}

func g1703CompareHeaders(before, after []g1703HeaderView) error {
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("committed block identity changed")
	}
	return nil
}

func TestG1703HeaderComparator(t *testing.T) {
	before := []g1703HeaderView{{Hash: []byte("synthetic hash"), Root: []byte("synthetic root"), Nonce: 4, Round: 5, Epoch: 6, Present: true}}
	require.NoError(t, g1703CompareHeaders(before, before))
	for _, tc := range []struct {
		name    string
		perturb func(*g1703HeaderView)
	}{
		{"hash", func(v *g1703HeaderView) { v.Hash = []byte("other synthetic hash") }},
		{"root", func(v *g1703HeaderView) { v.Root = []byte("other synthetic root") }},
		{"nonce", func(v *g1703HeaderView) { v.Nonce++ }},
		{"round", func(v *g1703HeaderView) { v.Round++ }},
		{"epoch", func(v *g1703HeaderView) { v.Epoch++ }},
		{"presence", func(v *g1703HeaderView) { v.Present = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := append([]g1703HeaderView(nil), before...)
			tc.perturb(&after[0])
			require.EqualError(t, g1703CompareHeaders(before, after), "committed block identity changed")
		})
	}
	require.EqualError(t, g1703CompareHeaders(before, nil), "committed block identity changed")
}

//go:build drwa_qualification

package configs

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/coverage"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Source coverage observes exact method entry counters in the admitted node,
// without editing or replacing any node code. Counts are process-wide, not
// receiver-address counters. Each phase is bracketed around one evaluator
// (or read-only query); a zero count applies to every instance in that phase.
var g1703Methods = []string{"SaveAccount", "RemoveAccount", "Commit", "RevertToSnapshot", "LoadAccount", "GetExistingAccount", "CleanCache"}

type g1703MethodCounts map[string]uint64

func g1703CoverageObserver(t *testing.T, nodeSource string) func() g1703MethodCounts {
	t.Helper()
	require.Equal(t, "atomic", testing.CoverMode(),
		"G17.03 method evidence requires -covermode=atomic -coverpkg=github.com/multiversx/mx-chain-go/process/transactionEvaluator")
	source := filepath.Join(nodeSource, "process", "transactionEvaluator", "simulationAccountsDB.go")
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, source, nil, 0)
	require.NoError(t, err)
	targetLines := map[int]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Body == nil || len(fn.Recv.List) != 1 {
			continue
		}
		typ, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		name, ok := typ.X.(*ast.Ident)
		if !ok || name.Name != "simulationAccountsDB" {
			continue
		}
		for _, method := range g1703Methods {
			if fn.Name.Name == method {
				targetLines[files.Position(fn.Body.Lbrace).Line] = method
			}
		}
	}
	require.Len(t, targetLines, len(g1703Methods), "one native function entry per method")
	return func() g1703MethodCounts {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, coverage.WriteMetaDir(dir))
		require.NoError(t, coverage.WriteCountersDir(dir))
		profile := filepath.Join(dir, "profile.out")
		command := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "tool", "covdata", "textfmt", "-i="+dir, "-o="+profile)
		output, e := command.CombinedOutput()
		require.NoError(t, e, "coverage snapshot: %s", output)
		f, e := os.Open(profile)
		require.NoError(t, e)
		defer f.Close()
		scan := bufio.NewScanner(f)
		require.True(t, scan.Scan())
		require.Equal(t, "mode: atomic", scan.Text())
		counts := g1703MethodCounts{}
		for scan.Scan() {
			fields := strings.Fields(scan.Text())
			require.Len(t, fields, 3)
			sourcePos, coords, ok := strings.Cut(fields[0], ":")
			if !ok || !strings.HasSuffix(sourcePos, "/process/transactionEvaluator/simulationAccountsDB.go") {
				continue
			}
			lineText, _, ok := strings.Cut(coords, ".")
			require.True(t, ok)
			line, e := strconv.Atoi(lineText)
			require.NoError(t, e)
			method, ok := targetLines[line]
			if !ok {
				continue
			}
			_, duplicate := counts[method]
			require.False(t, duplicate, "ambiguous entry block: %s", method)
			n, e := strconv.ParseUint(fields[2], 10, 64)
			require.NoError(t, e)
			counts[method] = n
		}
		require.NoError(t, scan.Err())
		require.Len(t, counts, len(g1703Methods), "all methods must be instrumented, including zero counters")
		return counts
	}
}

func g1703CountDelta(t *testing.T, before, after g1703MethodCounts) g1703MethodCounts {
	t.Helper()
	delta := g1703MethodCounts{}
	for _, name := range g1703Methods {
		a, ok := after[name]
		require.True(t, ok)
		b, ok := before[name]
		require.True(t, ok)
		require.GreaterOrEqual(t, a, b, "coverage counters must not reset")
		delta[name] = a - b
	}
	return delta
}

// Read-only inspection of the actual native factory-created objects. No
// unsafe conversion, method injection, field mutation or substitute object.
// The pin's private layout is intentionally asserted, not silently adapted.
func g1703NativePointer(t *testing.T, value reflect.Value, typeName string) reflect.Value {
	t.Helper()
	if value.Kind() == reflect.Interface {
		require.False(t, value.IsNil())
		value = value.Elem()
	}
	require.Equal(t, reflect.Ptr, value.Kind())
	require.False(t, value.IsNil())
	require.Equal(t, typeName, value.Type().String())
	return value
}

func g1703WrapperIdentity(t *testing.T, evaluator, apiStore, peerStore any, meta bool) []uintptr {
	t.Helper()
	ep := g1703NativePointer(t, reflect.ValueOf(evaluator), "*transactionEvaluator.apiTransactionEvaluator")
	wrapper := func(name string, original any) uintptr {
		t.Helper()
		v := g1703NativePointer(t, ep.Elem().FieldByName(name), "*transactionEvaluator.simulationAccountsDB")
		parent := v.Elem().FieldByName("originalAccounts")
		require.Equal(t, reflect.Interface, parent.Kind())
		require.False(t, parent.IsNil())
		base := parent.Elem()
		require.Equal(t, reflect.Ptr, base.Kind())
		expected := reflect.ValueOf(original)
		require.Equal(t, expected.Type(), base.Type())
		require.Equal(t, expected.Pointer(), base.Pointer(), "factory wrapper %s must use actual native store", name)
		return v.Pointer()
	}
	ids := []uintptr{wrapper("accounts", apiStore)}
	peer := ep.Elem().FieldByName("peerAccounts")
	require.Equal(t, reflect.Interface, peer.Kind())
	if meta {
		ids = append(ids, wrapper("peerAccounts", peerStore))
	} else {
		require.True(t, peer.IsNil())
	}
	return ids
}

// Querying one native service is specified by the model. Observe the actual
// immutable budget field used to construct ContractCallInput.GasProvided,
// from the assembled facade's existing resolver and dispatcher.
func g1703ResolverBudget(t *testing.T, facade any, expectedCount int) uint64 {
	t.Helper()
	f := g1703NativePointer(t, reflect.ValueOf(facade), "*facade.nodeFacade")
	resolver := g1703NativePointer(t, f.Elem().FieldByName("apiResolver"), "*external.nodeApiResolver")
	dispatcher := g1703NativePointer(t, resolver.Elem().FieldByName("scQueryService"), "*smartContract.scQueryServiceDispatcher")
	list := dispatcher.Elem().FieldByName("list")
	require.Equal(t, reflect.Slice, list.Kind())
	require.Equal(t, expectedCount, list.Len())
	require.Equal(t, 1, list.Len(), "model requires exactly one active query service")
	service := g1703NativePointer(t, list.Index(0), "*smartContract.SCQueryService")
	budget := service.Elem().FieldByName("gasForQuery")
	require.Equal(t, reflect.Uint64, budget.Kind())
	return budget.Uint()
}

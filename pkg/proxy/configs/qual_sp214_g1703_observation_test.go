//go:build drwa_qualification

package configs

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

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

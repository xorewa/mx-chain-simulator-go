//go:build drwa_qualification

package configs

import (
	"reflect"
	"testing"

	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/process/transactionEvaluator"
	"github.com/multiversx/mx-chain-go/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

// Inert controls of the item-5 observation seam on synthetic stores. They do
// not touch native node wiring and are not qualification observations.

type g1703ControlAccount struct {
	Address []byte
	Nonce   uint64
}

func (a *g1703ControlAccount) AddressBytes() []byte   { return a.Address }
func (a *g1703ControlAccount) IncreaseNonce(n uint64) { a.Nonce += n }
func (a *g1703ControlAccount) GetNonce() uint64       { return a.Nonce }
func (a *g1703ControlAccount) IsInterfaceNil() bool   { return a == nil }

// Only the methods used by the controls are implemented.
type g1703ControlStore struct {
	state.AccountsAdapterWithClean
	root     []byte
	journal  int
	accounts map[string]vmcommon.AccountHandler
	onSave   func(vmcommon.AccountHandler)
}

func (s *g1703ControlStore) RootHash() ([]byte, error) { return s.root, nil }
func (s *g1703ControlStore) JournalLen() int           { return s.journal }
func (s *g1703ControlStore) IsInterfaceNil() bool      { return s == nil }
func (s *g1703ControlStore) CleanCache()               {}
func (s *g1703ControlStore) GetExistingAccount(address []byte) (vmcommon.AccountHandler, error) {
	if a, ok := s.accounts[string(address)]; ok {
		return a, nil
	}
	return nil, state.ErrAccNotFound
}
func (s *g1703ControlStore) SaveAccount(account vmcommon.AccountHandler) error {
	if s.onSave != nil {
		s.onSave(account)
	}
	return nil
}

func g1703ControlWrapper(t *testing.T) state.AccountsAdapterWithClean {
	t.Helper()
	wrapper, err := transactionEvaluator.NewSimulationAccountsDB(&g1703ControlStore{root: []byte("synthetic api root")})
	require.NoError(t, err)
	return wrapper
}

func TestG1703ReceiverObservationRewiresReachableReferences(t *testing.T) {
	wrapper := g1703ControlWrapper(t)
	live := &g1703ControlStore{root: []byte("synthetic live root")}
	observer := newG1703ReceiverObserver("synthetic", wrapper, live, "synthetic live", &marshal.JsonMarshalizer{})
	type nested struct{ store state.AccountsAdapter }
	graph := &struct {
		direct   state.AccountsAdapter
		vmView   vmcommon.AccountsAdapter
		list     []state.AccountsAdapterWithClean
		byName   map[string]state.AccountsAdapter
		anyValue any
		pointer  *nested
		cycle    any
	}{direct: wrapper, vmView: wrapper, list: []state.AccountsAdapterWithClean{wrapper}, byName: map[string]state.AccountsAdapter{"a": wrapper}, anyValue: wrapper, pointer: &nested{store: wrapper}}
	graph.cycle = graph
	g1703RequireForwardingMethodSet(t, reflect.TypeOf(wrapper))
	r := newG1703Rewirer(reflect.TypeOf(wrapper), observer)
	r.walk(reflect.ValueOf(graph))
	require.Empty(t, r.unreplaceable)
	require.Equal(t, 6, observer.references)
	for _, v := range []any{graph.direct, graph.vmView, graph.list[0], graph.byName["a"], graph.anyValue, graph.pointer.store} {
		require.Same(t, observer, v)
	}

	// A copy that cannot be updated in place is reported, never skipped.
	copied := &struct{ value any }{value: nested{store: wrapper}}
	r = newG1703Rewirer(reflect.TypeOf(wrapper), observer)
	r.walk(reflect.ValueOf(copied))
	require.Len(t, r.unreplaceable, 1)
	require.Contains(t, r.unreplaceable[0], "unreplaceable")
}

func TestG1703ReceiverObservationRecordsOutcomeCacheAndLiveStore(t *testing.T) {
	account := &g1703ControlAccount{Address: []byte("synthetic-address"), Nonce: 3}
	live := &g1703ControlStore{root: []byte("synthetic live root"), accounts: map[string]vmcommon.AccountHandler{string(account.Address): &g1703ControlAccount{Address: account.Address, Nonce: 3}}}
	observer := newG1703ReceiverObserver("synthetic", g1703ControlWrapper(t), live, "synthetic live", &marshal.JsonMarshalizer{})
	require.NoError(t, observer.SaveAccount(account))
	root, err := observer.Commit()
	require.NoError(t, err)
	require.Nil(t, root)
	require.NoError(t, observer.RemoveAccount(account.Address))
	require.NoError(t, observer.RevertToSnapshot(0))
	require.Len(t, observer.calls, 4)
	for _, c := range observer.calls {
		require.NoError(t, c.LiveErr)
		require.Nil(t, c.Err)
		require.NoError(t, g1703CompareView(c.LiveBefore, c.LiveAfter))
		require.NoError(t, g1703CompareRecord(c.RecordBefore, c.RecordAfter))
	}
	require.True(t, observer.calls[0].Cached, "native wrapper caches the saved account")
	require.True(t, observer.calls[0].RecordBefore.Present)
	observer.CleanCache()
	require.False(t, observer.cachedSame(account), "cleanup discards the transient update")
	require.Equal(t, map[string]int{"SaveAccount": 1, "Commit": 1, "RemoveAccount": 1, "RevertToSnapshot": 1, "CleanCache": 1}, observer.entries)

	// A forwarding store (not the native wrapper) is detected per call.
	forwarding := &g1703ControlStore{}
	forwarding.onSave = func(a vmcommon.AccountHandler) {
		live.journal++
		live.root = []byte("synthetic changed root")
		live.accounts[string(a.AddressBytes())] = &g1703ControlAccount{Address: a.AddressBytes(), Nonce: a.GetNonce() + 1}
	}
	faulty := newG1703ReceiverObserver("synthetic-forwarding", forwarding, live, "synthetic live", &marshal.JsonMarshalizer{})
	require.NoError(t, faulty.SaveAccount(account))
	c := faulty.calls[0]
	require.EqualError(t, g1703CompareView(c.LiveBefore, c.LiveAfter), "live root differs")
	require.EqualError(t, g1703CompareRecord(c.RecordBefore, c.RecordAfter), "live account bytes differ")
	require.False(t, c.Cached)
}

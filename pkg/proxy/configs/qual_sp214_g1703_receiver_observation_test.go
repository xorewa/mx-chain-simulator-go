//go:build drwa_qualification

package configs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

// G17.03 item 5: test-only, per-receiver observation of the five actual native
// factory-created simulation wrappers (the user wrapper of each handler and the
// metachain peer wrapper). No production source changes and no substitute
// wrapper: each observer forwards every call, arguments and results unchanged,
// to the actual native instance it decorates, and is installed in place of that
// instance in every reachable consumer reference of the assembled simulator.
// Per mutator call it records the returned outcome and the shadowed live store
// before and after the call. The read-only identity checks in
// qual_sp214_g1703_observation_test.go run on the unmodified wiring first.

var g1703ObservedMutators = []string{"SaveAccount", "RemoveAccount", "Commit", "RevertToSnapshot"}

type g1703MutatorCall struct {
	Method                    string
	Err                       error
	Root                      []byte
	LiveBefore, LiveAfter     g1703View
	RecordBefore, RecordAfter g1703RecordView
	Addressed                 bool
	LiveErr                   error
	Cached                    bool
}

type g1703ReceiverObserver struct {
	name      string
	inner     state.AccountsAdapterWithClean
	native    unsafe.Pointer
	live      state.AccountsAdapter
	liveName  string
	marshaler marshal.Marshalizer

	mu         sync.Mutex
	entries    map[string]int
	calls      []g1703MutatorCall
	references int
}

var _ state.AccountsAdapterWithClean = (*g1703ReceiverObserver)(nil)

func newG1703ReceiverObserver(name string, inner state.AccountsAdapterWithClean, live state.AccountsAdapter, liveName string, marshaler marshal.Marshalizer) *g1703ReceiverObserver {
	return &g1703ReceiverObserver{name: name, inner: inner, native: reflect.ValueOf(inner).UnsafePointer(), live: live, liveName: liveName, marshaler: marshaler, entries: map[string]int{}}
}

func (o *g1703ReceiverObserver) enter(method string) {
	o.mu.Lock()
	o.entries[method]++
	o.mu.Unlock()
}

func (o *g1703ReceiverObserver) liveView() (g1703View, error) {
	root, err := o.live.RootHash()
	return g1703View{Root: bytes.Clone(root), Journal: o.live.JournalLen()}, err
}

func (o *g1703ReceiverObserver) liveRecord(address []byte) (g1703RecordView, error) {
	account, err := o.live.GetExistingAccount(address)
	if err == state.ErrAccNotFound {
		return g1703RecordView{}, nil
	}
	if err != nil {
		return g1703RecordView{}, err
	}
	body, err := o.marshaler.Marshal(account)
	return g1703RecordView{Present: true, AccountBytes: bytes.Clone(body)}, err
}

// Read-only inspection of the native wrapper's transient cache after the call.
func (o *g1703ReceiverObserver) cachedSame(account vmcommon.AccountHandler) bool {
	cache := reflect.NewAt(reflect.TypeOf(o.inner).Elem(), o.native).Elem().FieldByName("cachedAccounts")
	if !cache.IsValid() || cache.Kind() != reflect.Map {
		return false
	}
	entry := cache.MapIndex(reflect.ValueOf(string(account.AddressBytes())))
	if !entry.IsValid() || entry.IsNil() {
		return false
	}
	return entry.Elem().Kind() == reflect.Ptr && reflect.ValueOf(account).Kind() == reflect.Ptr && entry.Elem().Pointer() == reflect.ValueOf(account).Pointer()
}

func (o *g1703ReceiverObserver) mutate(method string, address []byte, call func() ([]byte, error)) ([]byte, error) {
	o.enter(method)
	record := g1703MutatorCall{Method: method, Addressed: address != nil}
	var liveErr error
	keep := func(err error) {
		if err != nil && liveErr == nil {
			liveErr = err
		}
	}
	var err error
	record.LiveBefore, err = o.liveView()
	keep(err)
	if address != nil {
		record.RecordBefore, err = o.liveRecord(address)
		keep(err)
	}
	record.Root, record.Err = call()
	record.LiveAfter, err = o.liveView()
	keep(err)
	if address != nil {
		record.RecordAfter, err = o.liveRecord(address)
		keep(err)
	}
	record.LiveErr = liveErr
	o.mu.Lock()
	o.calls = append(o.calls, record)
	o.mu.Unlock()
	return record.Root, record.Err
}

// SaveAccount is observed, forwarded, and its cache effect inspected.
func (o *g1703ReceiverObserver) SaveAccount(account vmcommon.AccountHandler) error {
	var address []byte
	nilAccount := account == nil || account.IsInterfaceNil()
	if !nilAccount {
		address = bytes.Clone(account.AddressBytes())
	}
	_, err := o.mutate("SaveAccount", address, func() ([]byte, error) { return nil, o.inner.SaveAccount(account) })
	if !nilAccount {
		cached := o.cachedSame(account)
		o.mu.Lock()
		o.calls[len(o.calls)-1].Cached = cached
		o.mu.Unlock()
	}
	return err
}

// RemoveAccount is observed and forwarded.
func (o *g1703ReceiverObserver) RemoveAccount(address []byte) error {
	_, err := o.mutate("RemoveAccount", bytes.Clone(address), func() ([]byte, error) { return nil, o.inner.RemoveAccount(address) })
	return err
}

// Commit is observed and forwarded.
func (o *g1703ReceiverObserver) Commit() ([]byte, error) {
	return o.mutate("Commit", nil, o.inner.Commit)
}

// RevertToSnapshot is observed and forwarded.
func (o *g1703ReceiverObserver) RevertToSnapshot(snapshot int) error {
	_, err := o.mutate("RevertToSnapshot", nil, func() ([]byte, error) { return nil, o.inner.RevertToSnapshot(snapshot) })
	return err
}

// Every other method is counted and forwarded unchanged.
func (o *g1703ReceiverObserver) GetExistingAccount(address []byte) (vmcommon.AccountHandler, error) {
	o.enter("GetExistingAccount")
	return o.inner.GetExistingAccount(address)
}
func (o *g1703ReceiverObserver) GetAccountFromBytes(address []byte, accountBytes []byte) (vmcommon.AccountHandler, error) {
	o.enter("GetAccountFromBytes")
	return o.inner.GetAccountFromBytes(address, accountBytes)
}
func (o *g1703ReceiverObserver) LoadAccount(address []byte) (vmcommon.AccountHandler, error) {
	o.enter("LoadAccount")
	return o.inner.LoadAccount(address)
}
func (o *g1703ReceiverObserver) CommitInEpoch(currentEpoch uint32, epochToCommit uint32) ([]byte, error) {
	o.enter("CommitInEpoch")
	return o.inner.CommitInEpoch(currentEpoch, epochToCommit)
}
func (o *g1703ReceiverObserver) JournalLen() int {
	o.enter("JournalLen")
	return o.inner.JournalLen()
}
func (o *g1703ReceiverObserver) GetCode(codeHash []byte) []byte {
	o.enter("GetCode")
	return o.inner.GetCode(codeHash)
}
func (o *g1703ReceiverObserver) RootHash() ([]byte, error) {
	o.enter("RootHash")
	return o.inner.RootHash()
}
func (o *g1703ReceiverObserver) RecreateTrie(options common.RootHashHolder) error {
	o.enter("RecreateTrie")
	return o.inner.RecreateTrie(options)
}
func (o *g1703ReceiverObserver) RecreateTrieIfNeeded(options common.RootHashHolder) error {
	o.enter("RecreateTrieIfNeeded")
	return o.inner.RecreateTrieIfNeeded(options)
}
func (o *g1703ReceiverObserver) PruneTrie(rootHash []byte, identifier state.TriePruningIdentifier, handler state.PruningHandler) {
	o.enter("PruneTrie")
	o.inner.PruneTrie(rootHash, identifier, handler)
}
func (o *g1703ReceiverObserver) CancelPrune(rootHash []byte, identifier state.TriePruningIdentifier) {
	o.enter("CancelPrune")
	o.inner.CancelPrune(rootHash, identifier)
}
func (o *g1703ReceiverObserver) ResetPruning() {
	o.enter("ResetPruning")
	o.inner.ResetPruning()
}
func (o *g1703ReceiverObserver) GetEvictionWaitingListSize() int {
	o.enter("GetEvictionWaitingListSize")
	return o.inner.GetEvictionWaitingListSize()
}
func (o *g1703ReceiverObserver) SnapshotState(rootHash []byte, epoch uint32) {
	o.enter("SnapshotState")
	o.inner.SnapshotState(rootHash, epoch)
}
func (o *g1703ReceiverObserver) IsPruningEnabled() bool {
	o.enter("IsPruningEnabled")
	return o.inner.IsPruningEnabled()
}
func (o *g1703ReceiverObserver) GetAllLeaves(leavesChannels *common.TrieIteratorChannels, ctx context.Context, rootHash []byte, trieLeafParser common.TrieLeafParser) error {
	o.enter("GetAllLeaves")
	return o.inner.GetAllLeaves(leavesChannels, ctx, rootHash, trieLeafParser)
}
func (o *g1703ReceiverObserver) RecreateAllTries(rootHash []byte) (map[string]common.Trie, error) {
	o.enter("RecreateAllTries")
	return o.inner.RecreateAllTries(rootHash)
}
func (o *g1703ReceiverObserver) GetTrie(rootHash []byte) (common.Trie, error) {
	o.enter("GetTrie")
	return o.inner.GetTrie(rootHash)
}
func (o *g1703ReceiverObserver) GetStackDebugFirstEntry() []byte {
	o.enter("GetStackDebugFirstEntry")
	return o.inner.GetStackDebugFirstEntry()
}
func (o *g1703ReceiverObserver) SetSyncer(syncer state.AccountsDBSyncer) error {
	o.enter("SetSyncer")
	return o.inner.SetSyncer(syncer)
}
func (o *g1703ReceiverObserver) StartSnapshotIfNeeded() error {
	o.enter("StartSnapshotIfNeeded")
	return o.inner.StartSnapshotIfNeeded()
}
func (o *g1703ReceiverObserver) SetTxHashForLatestStateAccesses(txHash []byte) {
	o.enter("SetTxHashForLatestStateAccesses")
	o.inner.SetTxHashForLatestStateAccesses(txHash)
}
func (o *g1703ReceiverObserver) Close() error {
	o.enter("Close")
	return o.inner.Close()
}
func (o *g1703ReceiverObserver) CleanCache() {
	o.enter("CleanCache")
	o.inner.CleanCache()
}
func (o *g1703ReceiverObserver) IsInterfaceNil() bool {
	if o == nil {
		return true
	}
	o.enter("IsInterfaceNil")
	return o.inner.IsInterfaceNil()
}

// g1703Rewirer replaces every reachable interface reference to a target wrapper
// with its observer. A reference it cannot replace (a concrete wrapper pointer,
// a non-addressable copy, an interface type the observer does not implement) is
// reported and fails the case. Unexported channel, function and unsafe pointer
// contents cannot be inspected; completeness of the exercised calls is
// therefore cross-checked against native statement coverage by the runner.
type g1703Rewirer struct {
	targets       map[uintptr]*g1703ReceiverObserver
	wrapperType   reflect.Type
	observerType  reflect.Type
	visited       map[g1703VisitKey]bool
	refs          map[reflect.Type]bool
	path          []string
	unreplaceable []string
}

type g1703VisitKey struct {
	pointer uintptr
	kind    reflect.Type
	length  int
}

func newG1703Rewirer(wrapperType reflect.Type, observers ...*g1703ReceiverObserver) *g1703Rewirer {
	r := &g1703Rewirer{targets: map[uintptr]*g1703ReceiverObserver{}, wrapperType: wrapperType, observerType: reflect.TypeOf(observers[0]), visited: map[g1703VisitKey]bool{}, refs: map[reflect.Type]bool{}}
	for _, o := range observers {
		r.targets[uintptr(o.native)] = o
	}
	return r
}

// mayRefer is false for types whose values cannot hold or lead to a target.
func (r *g1703Rewirer) mayRefer(t reflect.Type) bool {
	if known, ok := r.refs[t]; ok {
		return known
	}
	r.refs[t] = true // provisional for recursive types
	result := false
	switch t.Kind() {
	case reflect.Interface:
		result = true
	case reflect.Ptr:
		result = t == r.wrapperType || r.mayRefer(t.Elem())
	case reflect.Slice, reflect.Array:
		result = r.mayRefer(t.Elem())
	case reflect.Map:
		result = r.mayRefer(t.Key()) || r.mayRefer(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if r.mayRefer(t.Field(i).Type) {
				result = true
				break
			}
		}
	}
	r.refs[t] = result
	return result
}

func (r *g1703Rewirer) location() string {
	return strings.Join(r.path, "")
}

func (r *g1703Rewirer) target(v reflect.Value) *g1703ReceiverObserver {
	if v.Kind() != reflect.Ptr || v.Type() != r.wrapperType || v.IsNil() {
		return nil
	}
	return r.targets[v.Pointer()]
}

func (r *g1703Rewirer) walk(v reflect.Value) {
	switch v.Kind() {
	case reflect.Ptr:
		if v.IsNil() || v.Type() == r.observerType {
			return
		}
		if o := r.target(v); o != nil {
			r.unreplaceable = append(r.unreplaceable, fmt.Sprintf("%s: concrete %s reference at %s", o.name, v.Type(), r.location()))
			return
		}
		key := g1703VisitKey{pointer: v.Pointer(), kind: v.Type()}
		if r.visited[key] || !r.mayRefer(v.Type().Elem()) {
			return
		}
		r.visited[key] = true
		r.path = append(r.path, "*")
		r.walk(v.Elem())
		r.path = r.path[:len(r.path)-1]
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		e := v.Elem()
		if o := r.target(e); o != nil {
			if v.CanSet() && r.observerType.Implements(v.Type()) {
				v.Set(reflect.ValueOf(o))
				o.references++
				return
			}
			r.unreplaceable = append(r.unreplaceable, fmt.Sprintf("%s: unreplaceable %s reference at %s", o.name, v.Type(), r.location()))
			return
		}
		if r.mayRefer(e.Type()) {
			r.path = append(r.path, "("+e.Type().String()+")")
			r.walk(e)
			r.path = r.path[:len(r.path)-1]
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			if !r.mayRefer(f.Type()) {
				continue
			}
			if f.CanAddr() {
				f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			}
			r.path = append(r.path, "."+v.Type().Field(i).Name)
			r.walk(f)
			r.path = r.path[:len(r.path)-1]
		}
	case reflect.Slice:
		if v.IsNil() || v.Len() == 0 {
			return
		}
		key := g1703VisitKey{pointer: v.Pointer(), kind: v.Type(), length: v.Len()}
		if r.visited[key] {
			return
		}
		r.visited[key] = true
		fallthrough
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			r.path = append(r.path, "["+strconv.Itoa(i)+"]")
			r.walk(v.Index(i))
			r.path = r.path[:len(r.path)-1]
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		key := g1703VisitKey{pointer: v.Pointer(), kind: v.Type()}
		if r.visited[key] {
			return
		}
		r.visited[key] = true
		keys := v.MapKeys()
		for _, k := range keys {
			value := v.MapIndex(k)
			r.path = append(r.path, "[key]")
			if value.Kind() == reflect.Interface && !value.IsNil() {
				if o := r.target(value.Elem()); o != nil {
					if v.CanInterface() && r.observerType.Implements(v.Type().Elem()) {
						v.SetMapIndex(k, reflect.ValueOf(o))
						o.references++
					} else {
						r.unreplaceable = append(r.unreplaceable, fmt.Sprintf("%s: unreplaceable map %s reference at %s", o.name, v.Type(), r.location()))
					}
					r.path = r.path[:len(r.path)-1]
					continue
				}
			}
			if r.mayRefer(k.Type()) {
				r.walk(k)
			}
			r.walk(value)
			r.path = r.path[:len(r.path)-1]
		}
	}
}

// g1703NativeWrapper reads the actual factory-created wrapper interface from the
// evaluator without modifying it.
func g1703NativeWrapper(t *testing.T, evaluator any, field string) state.AccountsAdapterWithClean {
	t.Helper()
	ep := g1703NativePointer(t, reflect.ValueOf(evaluator), "*transactionEvaluator.apiTransactionEvaluator")
	f := ep.Elem().FieldByName(field)
	require.Equal(t, reflect.Interface, f.Kind())
	value := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface()
	wrapper, ok := value.(state.AccountsAdapterWithClean)
	require.True(t, ok)
	g1703NativePointer(t, reflect.ValueOf(wrapper), "*transactionEvaluator.simulationAccountsDB")
	return wrapper
}

func g1703ReceiverName(shard uint32) string {
	if shard == core.MetachainShardId {
		return "meta"
	}
	return "shard" + strconv.FormatUint(uint64(shard), 10)
}

type g1703ReceiverSpec struct {
	name      string
	evaluator any
	field     string
	live      state.AccountsAdapter
	liveName  string
	marshaler marshal.Marshalizer
}

// g1703InstallReceiverObservers decorates the actual wrappers and replaces their
// references reachable from root (the assembled native simulator).
func g1703InstallReceiverObservers(t *testing.T, root any, specs []g1703ReceiverSpec) []*g1703ReceiverObserver {
	t.Helper()
	observers := make([]*g1703ReceiverObserver, 0, len(specs))
	var wrapperType reflect.Type
	for _, spec := range specs {
		wrapper := g1703NativeWrapper(t, spec.evaluator, spec.field)
		wrapperType = reflect.TypeOf(wrapper)
		observers = append(observers, newG1703ReceiverObserver(spec.name, wrapper, spec.live, spec.liveName, spec.marshaler))
	}
	g1703RequireForwardingMethodSet(t, wrapperType)
	r := newG1703Rewirer(wrapperType, observers...)
	require.Len(t, r.targets, len(specs), "distinct native wrappers")
	r.walk(reflect.ValueOf(root))
	require.Empty(t, r.unreplaceable, "every reachable reference must be observed")
	for i, o := range observers {
		require.Positive(t, o.references, "%s has no observed consumer reference", o.name)
		// The evaluator itself must now call the observer.
		ep := g1703NativePointer(t, reflect.ValueOf(specs[i].evaluator), "*transactionEvaluator.apiTransactionEvaluator")
		require.Equal(t, reflect.ValueOf(o).Pointer(), ep.Elem().FieldByName(specs[i].field).Elem().Pointer(), "%s evaluator reference", o.name)
	}
	t.Cleanup(func() { t.Log(g1703ReceiverTable(observers)) })
	return observers
}

// The observer must forward the complete native method set, and nothing else.
func g1703RequireForwardingMethodSet(t *testing.T, wrapperType reflect.Type) {
	t.Helper()
	names := func(tp reflect.Type) []string {
		out := []string{}
		for i := 0; i < tp.NumMethod(); i++ {
			out = append(out, tp.Method(i).Name)
		}
		sort.Strings(out)
		return out
	}
	require.Equal(t, names(wrapperType), names(reflect.TypeOf((*g1703ReceiverObserver)(nil))))
}

type g1703ReceiverRow struct {
	Receiver   string                    `json:"receiver"`
	LiveStore  string                    `json:"live_store"`
	References int                       `json:"replaced_references"`
	Entries    map[string]int            `json:"method_entries"`
	Outcomes   map[string]map[string]int `json:"mutator_outcomes"`
}

func g1703Outcome(call g1703MutatorCall) string {
	text := "nil"
	if call.Err != nil {
		text = "error:" + call.Err.Error()
	}
	if call.Method == "Commit" {
		if call.Root == nil {
			text = "root=nil," + text
		} else {
			text = fmt.Sprintf("root=%x,%s", call.Root, text)
		}
	}
	return text
}

func g1703ReceiverTable(observers []*g1703ReceiverObserver) string {
	rows := []g1703ReceiverRow{}
	for _, o := range observers {
		o.mu.Lock()
		row := g1703ReceiverRow{Receiver: o.name, LiveStore: o.liveName, References: o.references, Entries: map[string]int{}, Outcomes: map[string]map[string]int{}}
		for k, v := range o.entries {
			row.Entries[k] = v
		}
		for _, m := range g1703ObservedMutators {
			row.Entries[m] += 0
			row.Outcomes[m] = map[string]int{}
		}
		for _, c := range o.calls {
			row.Outcomes[c.Method][g1703Outcome(c)]++
		}
		o.mu.Unlock()
		rows = append(rows, row)
	}
	body, _ := json.Marshal(rows)
	return "G1703_RECEIVER_TABLE " + string(body)
}

// g1703AssertReceiverObservations compares every observed mutator call with the
// model's conditional expectations: an invoked mutator returns the modeled
// outcome and leaves the shadowed live store unchanged; SaveAccount's effect is
// held only by the wrapper's transient cache; an unexercised mutator gets no
// credit. The model's shard transfer saves through the shard wrapper.
func g1703AssertReceiverObservations(t *testing.T, model g1703Oracle, observers []*g1703ReceiverObserver, savingReceivers []string, final bool) {
	t.Helper()
	require.False(t, g1703Expected[bool](t, model, "isolation.unexercised_mutator_credit"))
	require.True(t, g1703Expected[bool](t, model, "isolation.requires_actual_consumer_observation"))
	for _, method := range g1703ObservedMutators {
		require.False(t, g1703Expected[bool](t, model, "isolation.wrapper_mutators."+method+".underlying_database_write"))
	}
	byName := map[string]*g1703ReceiverObserver{}
	for _, o := range observers {
		byName[o.name] = o
		o.mu.Lock()
		calls := append([]g1703MutatorCall(nil), o.calls...)
		entries := map[string]int{}
		for k, v := range o.entries {
			entries[k] = v
		}
		o.mu.Unlock()
		for i, c := range calls {
			where := fmt.Sprintf("%s %s call %d", o.name, c.Method, i)
			require.NoError(t, c.LiveErr, "%s live observation", where)
			// go_error null for every mutator; Commit also returned_root null.
			require.Nil(t, c.Err, "%s returned outcome", where)
			if c.Method == "Commit" {
				require.Nil(t, c.Root, "%s returned root", where)
			}
			require.NoError(t, g1703CompareView(c.LiveBefore, c.LiveAfter), "%s: %s non-forwarding", where, o.liveName)
			if c.Addressed {
				require.NoError(t, g1703CompareRecord(c.RecordBefore, c.RecordAfter), "%s: %s account non-forwarding", where, o.liveName)
			}
			if c.Method == "SaveAccount" && c.Addressed {
				require.True(t, c.Cached, "%s: update must be held by the wrapper's transient cache", where)
			}
		}
		for _, method := range g1703ObservedMutators {
			if final && entries[method] == 0 {
				t.Logf("%s %s: not exercised by the modeled actions; no credit", o.name, method)
			}
		}
	}
	for _, name := range savingReceivers {
		o, ok := byName[name]
		require.True(t, ok, name)
		o.mu.Lock()
		saves := o.entries["SaveAccount"]
		o.mu.Unlock()
		require.Positive(t, saves, "%s: the modeled ordinary transfer saves through the wrapper", name)
	}
}

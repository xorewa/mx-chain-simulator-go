package facade

import (
	"testing"

	dtoc "github.com/multiversx/mx-chain-simulator-go/pkg/dtos"
	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

// Each observation must represent the freshly supplied data independently of
// previous observations. All inputs are local synthetic labels: no server runs.
func TestQualSP214OrdinaryObserverSnapshots(t *testing.T) {
	t.Parallel()

	responses := []map[uint32]string{
		{2: "toy-first:8101", 5: "toy-second:8102"},
		{5: "toy-second:8202", 7: "toy-third:8203"},
		{},
	}
	calls := 0
	mock := &testscommon.SimulatorHandlerMock{
		GetRestAPIInterfacesCalled: func() map[uint32]string {
			require.Less(t, calls, len(responses))
			response := responses[calls]
			calls++
			return response
		},
	}
	facade, err := NewSimulatorFacade(mock, &testscommon.TransactionHandlerMock{})
	require.NoError(t, err)

	first, err := facade.GetObserversInfo()
	require.NoError(t, err)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{2: {APIPort: 8101}, 5: {APIPort: 8102}}, first)

	second, err := facade.GetObserversInfo()
	require.NoError(t, err)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{5: {APIPort: 8202}, 7: {APIPort: 8203}}, second)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{2: {APIPort: 8101}, 5: {APIPort: 8102}}, first)

	first[5].APIPort = 8300
	delete(first, 2)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{5: {APIPort: 8202}, 7: {APIPort: 8203}}, second)

	third, err := facade.GetObserversInfo()
	require.NoError(t, err)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{}, third)
	require.Equal(t, map[uint32]*dtoc.ObserverInfo{5: {APIPort: 8202}, 7: {APIPort: 8203}}, second)
	require.Equal(t, 3, calls)
}

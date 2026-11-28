package facade

import (
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

// Ordinary observer DTO formatting uses only synthetic in-memory display labels.
func TestQualSP214OrdinaryObserverFormatErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		label string
		want  string
	}{
		{"missing display port", "ordinary-label", "cannot extract port for shard ID=2"},
		{"nonnumeric display port", "ordinary-label:word", "cannot cast port string to int for shard ID=2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mock := &testscommon.SimulatorHandlerMock{
				GetRestAPIInterfacesCalled: func() map[uint32]string {
					return map[uint32]string{2: tc.label}
				},
			}
			f, err := NewSimulatorFacade(mock, &testscommon.TransactionHandlerMock{})
			require.NoError(t, err)
			response, err := f.GetObserversInfo()
			require.EqualError(t, err, tc.want)
			require.Nil(t, response)
		})
	}
}

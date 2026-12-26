package sandbox_test

import (
	"testing"

	"github.com/mind-vm/thinkit/agentlooptest"
	"github.com/mind-vm/thinkit/sandbox"
)

func TestMemoryGrants_Contract(t *testing.T) {
	agentlooptest.GrantStoreContract(t, agentlooptest.GrantStoreHarness{
		NewStore: func() sandbox.GrantStore { return sandbox.NewMemoryGrants() },
	})
}

package memorymem_test

import (
	"testing"

	"github.com/mind-vm/thinkit/memory"
	"github.com/mind-vm/thinkit/memory/memorymem"
	"github.com/mind-vm/thinkit/memory/memorytest"
)

func TestContract(t *testing.T) {
	memorytest.StoreContract(t, func(*testing.T) memory.Store { return memorymem.New() })
}

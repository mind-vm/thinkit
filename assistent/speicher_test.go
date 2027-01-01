package assistent

import (
	"context"
	"testing"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/agentlooptest"
)

// VertragPruefen hält den Speicher an das, worauf sich thinkit verlässt.
func VertragPruefen(t *testing.T, d *Dienst) {
	agentlooptest.StepStoreContract(t, agentlooptest.StepStoreHarness{
		NewStore: func() agentloop.StepStore {
			if _, err := d.Pool.Exec(context.Background(), "DELETE FROM assistent.gespraech"); err != nil {
				t.Fatal(err)
			}
			return verlauf{d.Pool}
		},
		EnsureSession: func(id string) {
			if _, err := d.Pool.Exec(context.Background(), "INSERT INTO assistent.gespraech (id, person, titel) VALUES ($1, 'x', 'x')", id); err != nil {
				t.Fatal(err)
			}
		},
	})
}

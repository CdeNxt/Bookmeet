package orgs

import (
	"context"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
)

// createBudget is the most heap creating an organisation may hold at once. Deriving a key
// takes 64 MB (Argon2id) and a new organisation derives two, one after the other. The
// staging machine has about 130 MB to spare while the server runs, so the two must never
// be held together: 64 MB for the one in use, plus room for the rest.
//
// It is measured as the rise over what the test process already held, so that state left by
// the other tests in this package does not count for or against it. Measured: 84 to 88 MB;
// holding both derivations would be 128 MB or more.
const createBudget = 92 << 20

// TestCreate_staysWithinMemory measures the heap while an organisation is created, the way
// `calnode org create` does it next to a running server. It ran a 256 MB machine out of
// memory when both key derivations were held at once.
func TestCreate_staysWithinMemory(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := startFirst(t, dir)
	central, err := OpenCentral(context.Background(), Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	defer central.Close()

	debug.FreeOSMemory()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	t.Logf("heap before: %d MB", before.HeapInuse>>20)
	var peak atomic.Uint64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var ms runtime.MemStats
		for {
			select {
			case <-stop:
				return
			default:
			}
			runtime.ReadMemStats(&ms)
			if ms.HeapInuse > peak.Load() {
				peak.Store(ms.HeapInuse)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	_, err = Create(context.Background(), central, &cfg,
		Secrets{Platform: "a-platform-secret-for-the-test", Recovery: "a-recovery-secret-for-the-test"},
		"Measured", Owner{Name: "Mea Sured", Email: "mea@example.test", Password: "correct horse battery", Timezone: "UTC"},
		quiet)
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	rise := uint64(0)
	if peak.Load() > before.HeapInuse {
		rise = peak.Load() - before.HeapInuse
	}
	t.Logf("heap rose by %d MB while creating an organisation (budget %d MB)", rise>>20, createBudget>>20)
	if rise > createBudget {
		t.Fatalf("creating an organisation held %d MB more heap at once, over the %d MB budget", rise>>20, createBudget>>20)
	}
}

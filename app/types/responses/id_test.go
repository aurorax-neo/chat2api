package responses

import (
	"sync"
	"testing"
)

func TestGeneratedIDsAreUniqueUnderConcurrency(t *testing.T) {
	const workers = 8
	const perWorker = 500

	check := func(name string, gen func() string) {
		t.Helper()
		var mu sync.Mutex
		seen := make(map[string]struct{}, workers*perWorker)
		var wg sync.WaitGroup
		collisions := 0
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				local := make([]string, 0, perWorker)
				for i := 0; i < perWorker; i++ {
					local = append(local, gen())
				}
				mu.Lock()
				for _, id := range local {
					if _, dup := seen[id]; dup {
						collisions++
					}
					seen[id] = struct{}{}
				}
				mu.Unlock()
			}()
		}
		wg.Wait()
		if collisions > 0 {
			t.Fatalf("%s had %d ID collisions across %d concurrent generations", name, collisions, workers*perWorker)
		}
	}

	check("ResponseID", ResponseID)
	check("MessageID", MessageID)
	check("EventID", EventID)
}

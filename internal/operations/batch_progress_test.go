package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// progressBatch runs a batch of panels or pages with the given generator.
type progressBatch func(t *testing.T, probe *concurrencyProbe, state *comic.MangaState, opts ports.BatchOptions) (*comic.MangaState, error)

// progressBatches are the two batches, each with a state of the given number of targets
// and a count of the targets recorded on a state.
var progressBatches = []struct {
	name     string
	state    func(t *testing.T, count int) *comic.MangaState
	run      progressBatch
	recorded func(state *comic.MangaState) int
}{
	{
		name:  "panels",
		state: batchState,
		run: func(t *testing.T, probe *concurrencyProbe, state *comic.MangaState, opts ports.BatchOptions) (*comic.MangaState, error) {
			runner, _, _ := newPanelRunner(t, &fakePanelPrompt{})
			runner.generator, runner.writer, runner.maxConcurrency = probe, &concurrentWriter{}, 3
			return runner.GenerateAllPanels(context.Background(), state, opts)
		},
		recorded: func(state *comic.MangaState) int {
			count := 0
			for i := range state.Panels {
				if state.Panels[i].Generation != nil {
					count++
				}
			}
			return count
		},
	},
	{
		name:  "pages",
		state: batchPageState,
		run: func(t *testing.T, probe *concurrencyProbe, state *comic.MangaState, opts ports.BatchOptions) (*comic.MangaState, error) {
			runner, _, _ := newPageRunner(t, &fakePagePrompt{})
			runner.generator, runner.writer, runner.maxConcurrency = probe, &concurrentWriter{}, 3
			return runner.ComposeAllPages(context.Background(), state, opts)
		},
		recorded: func(state *comic.MangaState) int { return len(state.Pages) },
	},
}

// A batch that dies part-way never returns its state, so what the caller saved from
// OnRecorded is all there is. A rerun from it draws only the rest.
func TestBatchResumesFromSavedProgress(t *testing.T) {
	t.Parallel()

	for _, tt := range progressBatches {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			const total, savedBeforeDeath = 8, 3
			var saved []byte
			saves := 0
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("the batch returned normally, want it to die part-way")
					}
				}()
				_, _ = tt.run(t, &concurrencyProbe{}, tt.state(t, total), ports.BatchOptions{
					Model: "batch-model",
					OnRecorded: func(_ context.Context, state *comic.MangaState) {
						data, err := json.Marshal(state)
						if err != nil {
							t.Errorf("Marshal() error = %v", err)
						}
						saved = data
						if saves++; saves == savedBeforeDeath {
							panic("process died")
						}
					},
				})
			}()

			var loaded comic.MangaState
			if err := json.Unmarshal(saved, &loaded); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			if got := tt.recorded(&loaded); got != savedBeforeDeath {
				t.Fatalf("saved records = %d, want %d", got, savedBeforeDeath)
			}

			probe := &concurrencyProbe{}
			state, err := tt.run(t, probe, &loaded, ports.BatchOptions{Model: "batch-model", SkipGenerated: true})
			if err != nil {
				t.Fatalf("rerun error = %v", err)
			}
			if got := probe.calls.Load(); got != total-savedBeforeDeath {
				t.Errorf("rerun generations = %d, want %d (the saved ones are skipped)", got, total-savedBeforeDeath)
			}
			if got := tt.recorded(state); got != total {
				t.Errorf("records after the rerun = %d, want %d", got, total)
			}
		})
	}
}

// Each success is reported once, with every earlier one still on the state. Reading the
// whole state while others render is what -race checks here.
func TestBatchReportsEachRecordedSuccess(t *testing.T) {
	t.Parallel()

	for _, tt := range progressBatches {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fail := map[string]string{"panels": "scene-02", "pages": "page-02"}[tt.name]
			var counts []int
			state, err := tt.run(t, &concurrencyProbe{failOn: fail}, tt.state(t, 8), ports.BatchOptions{
				Model: "batch-model",
				OnRecorded: func(_ context.Context, state *comic.MangaState) {
					if _, err := json.Marshal(state); err != nil {
						t.Errorf("Marshal() error = %v", err)
					}
					counts = append(counts, tt.recorded(state))
				},
			})
			if !errors.Is(err, ports.ErrGeneration) {
				t.Errorf("err = %v, want ports.ErrGeneration", err)
			}
			if got, want := fmt.Sprint(counts), "[1 2 3 4 5 6 7]"; got != want {
				t.Errorf("records at each call = %s, want %s", got, want)
			}
			for i := 1; i < len(state.Pages); i++ {
				if state.Pages[i-1].PageNumber > state.Pages[i].PageNumber {
					t.Errorf("Pages are out of order: %d before %d", state.Pages[i-1].PageNumber, state.Pages[i].PageNumber)
				}
			}
		})
	}
}

// A save much slower than a generation must not keep the next generations waiting.
func TestBatchSlowSaveDoesNotDelayGeneration(t *testing.T) {
	t.Parallel()

	for _, tt := range progressBatches {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const hold, save = 10 * time.Millisecond, time.Second
				probe := &concurrencyProbe{hold: hold}
				first := true
				_, err := tt.run(t, probe, tt.state(t, 9), ports.BatchOptions{
					Model: "batch-model",
					OnRecorded: func(context.Context, *comic.MangaState) {
						time.Sleep(save)
						if first {
							first = false
							if got := probe.calls.Load(); got != 9 {
								t.Errorf("generations started during the first save = %d, want all 9", got)
							}
						}
					},
				})
				if err != nil {
					t.Fatalf("batch error = %v", err)
				}
			})
		})
	}
}

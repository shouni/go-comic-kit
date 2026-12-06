package operations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// runBatch runs render for each element of targets with at most maxConcurrency in
// parallel, and returns the results and errors in the same order as targets (a failed
// element's result is the zero value).
//
// It does not abort the rest on the first failure, so that the successes can be recorded
// and only the missing ones re-run (see ports.PanelImageGenerator.GenerateAllPanels).
// An element whose turn comes after ctx is done does not call render; ctx's error is
// recorded instead.
func runBatch[T any](
	ctx context.Context,
	maxConcurrency int,
	targets []int,
	render func(ctx context.Context, index int) (T, error),
) ([]T, []error) {
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}

	results := make([]T, len(targets))
	errs := make([]error, len(targets))

	var eg errgroup.Group
	eg.SetLimit(maxConcurrency)
	for i, target := range targets {
		eg.Go(func() error {
			// After the caller cancels, no new generation starts (finished results are kept).
			// The AI call behind render runs detached from ctx, so without stopping here,
			// every remaining item would still be fired one by one, and billed, after the
			// job was cut off.
			if err := ctx.Err(); err != nil {
				errs[i] = err
				return nil
			}
			result, err := render(ctx, target)
			if err != nil {
				errs[i] = err
				return nil
			}
			results[i] = result
			return nil
		})
	}
	// The closures passed to eg.Go always return nil, so Wait returns no error either
	// (individual failures are gathered in errs).
	_ = eg.Wait()

	return results, errs
}

// batchJob is one batch of panels or pages: what to call the items in the log, which
// items to run, how to render one, and how to record a success on the state.
type batchJob[T any] struct {
	what           string // "panel" or "page", for the log lines
	chapterID      string
	maxConcurrency int
	targets        []int
	render         func(ctx context.Context, target int) (T, error)
	// apply records one success on the state; it runs after every render has finished,
	// so it needs no lock.
	apply func(target int, result T)
}

// runBatchJob is the scaffolding shared by GenerateAllPanels and ComposeAllPages: log the
// start, render every target with runBatch, record the successes, touch UpdatedAt when
// anything was recorded, log the outcome, and return the joined errors. A zero result
// (a nil pointer) counts as a failure.
func runBatchJob[T comparable](ctx context.Context, state *comic.MangaState, job batchJob[T]) (*comic.MangaState, error) {
	slog.InfoContext(ctx, "Starting batch "+job.what+" run",
		job.what+"s", len(job.targets), "chapter", job.chapterID, "concurrency", job.maxConcurrency)

	results, errs := runBatch(ctx, job.maxConcurrency, job.targets, job.render)

	var zero T
	applied := 0
	for i, target := range job.targets {
		if results[i] == zero {
			continue
		}
		job.apply(target, results[i])
		applied++
	}
	if applied > 0 {
		state.UpdatedAt = time.Now().UTC()
	}

	slog.InfoContext(ctx, "Batch "+job.what+" run completed",
		"succeeded", applied, "failed", len(job.targets)-applied)
	return state, errors.Join(errs...)
}

// validateBatchChapter checks that BatchOptions.ChapterID exists in the state.
// For why an unknown ID is not passed as a zero-item success, see ports.BatchOptions.ChapterID.
func validateBatchChapter(state *comic.MangaState, chapterID string) error {
	if chapterID == "" {
		return nil
	}
	if state.ChapterByID(chapterID) == nil {
		return fmt.Errorf("%w: chapter %q", ports.ErrNotFound, chapterID)
	}
	return nil
}

// itemOptions returns the per-item options a batch hands to each panel or page. Only the
// fields that mean something for every target are carried: EditPrompt and PromptOverride
// target one item and have no batch counterpart (see ports.BatchOptions).
func itemOptions(opts ports.BatchOptions) ports.GenerateOptions {
	return ports.GenerateOptions{
		Seed:        opts.Seed,
		Model:       opts.Model,
		StyleMode:   opts.StyleMode,
		AspectRatio: opts.AspectRatio,
		ImageSize:   opts.ImageSize,
		OutputDir:   opts.OutputDir,
	}
}

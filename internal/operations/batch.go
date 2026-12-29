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

// batchResult is the outcome of one element of a batch, on its way to the goroutine that
// records it.
type batchResult[T any] struct {
	index int // position in targets
	value T
	err   error
}

// runBatch runs render for each element of targets with at most maxConcurrency in
// parallel. Each success is handed to record as it finishes, one at a time and on the
// calling goroutine; the errors are returned in the same order as targets.
//
// It does not abort the rest on the first failure, so that the successes can be recorded
// and only the missing ones re-run (see ports.PanelImageGenerator.GenerateAllPanels).
// An element whose turn comes after ctx is done does not call render; ctx's error is
// recorded instead.
func runBatch[T any](
	ctx context.Context,
	maxConcurrency int,
	targets []int,
	render func(ctx context.Context, target int) (T, error),
	record func(target int, result T),
) []error {
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}

	// Room for every result, so a slow record (the caller saving its progress) never keeps
	// a finished render from giving its slot to the next one.
	results := make(chan batchResult[T], len(targets))

	// eg.Go blocks while every slot is taken, so the launching runs on its own goroutine
	// and this one is free to record from the first result on.
	go func() {
		defer close(results)
		var eg errgroup.Group
		eg.SetLimit(maxConcurrency)
		for i, target := range targets {
			eg.Go(func() error {
				// After the caller cancels, no new generation starts (finished results are kept).
				// The AI call behind render runs detached from ctx, so without stopping here,
				// every remaining item would still be fired one by one, and billed, after the
				// job was cut off.
				if err := ctx.Err(); err != nil {
					results <- batchResult[T]{index: i, err: err}
					return nil
				}
				value, err := render(ctx, target)
				results <- batchResult[T]{index: i, value: value, err: err}
				return nil
			})
		}
		// The closures passed to eg.Go always return nil, so Wait returns no error either
		// (individual failures travel in results).
		_ = eg.Wait()
	}()

	errs := make([]error, len(targets))
	for result := range results {
		if result.err != nil {
			errs[result.index] = result.err
			continue
		}
		record(targets[result.index], result.value)
	}
	return errs
}

// batchJob is one batch of panels or pages: what to call the items in the log, which
// items to run, how to render one, and how to record a success on the state.
type batchJob[T any] struct {
	what           string // "panel" or "page", for the log lines
	chapterID      string
	maxConcurrency int
	targets        []int
	render         func(ctx context.Context, target int) (T, error)
	// apply records one success on the state. Calls never overlap each other, but other
	// targets are still rendering, so it may write only what no render reads.
	apply func(target int, result T)
	// onRecorded is ports.BatchOptions.OnRecorded (nil when unset).
	onRecorded func(ctx context.Context, state *comic.MangaState)
}

// runBatchJob is the scaffolding shared by GenerateAllPanels and ComposeAllPages: log the
// start, render every target with runBatch, record each success as it finishes (touching
// UpdatedAt and telling onRecorded), log the outcome, and return the joined errors.
func runBatchJob[T any](ctx context.Context, state *comic.MangaState, job batchJob[T]) (*comic.MangaState, error) {
	slog.InfoContext(ctx, "Starting batch "+job.what+" run",
		job.what+"s", len(job.targets), "chapter", job.chapterID, "concurrency", job.maxConcurrency)

	applied := 0
	errs := runBatch(ctx, job.maxConcurrency, job.targets, job.render, func(target int, result T) {
		job.apply(target, result)
		applied++
		state.UpdatedAt = time.Now().UTC()
		if job.onRecorded != nil {
			job.onRecorded(ctx, state)
		}
	})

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

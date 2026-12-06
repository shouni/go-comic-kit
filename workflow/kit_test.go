package workflow

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/shouni/genai-kit/gemini"
	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// blockingAIClient is a text generator that counts its calls and answers only once released.
type blockingAIClient struct {
	calls   atomic.Int32
	release chan struct{}
}

func (c *blockingAIClient) Generate(ctx context.Context, _ string, _ string, _ []gemini.Attachment, _ gemini.GenerateOptions) (*gemini.Response, error) {
	c.calls.Add(1)
	select {
	case <-c.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &gemini.Response{Text: "{}"}, nil
}

// sameRoster builds a fresh roster with the same contents each call, the way a reload of
// unchanged-in-substance bytes would hand over a new pointer.
func sameRoster(t *testing.T) *comic.Characters {
	t.Helper()
	chars, err := characterkit.NewCharacters([]comic.Character{
		{ID: "zundamon", Name: "ずんだもん", VisualCues: []string{"green hair"}, IsDefault: true},
	})
	if err != nil {
		t.Fatalf("NewCharacters: %v", err)
	}
	return chars
}

// outlineConcurrently runs the same outline request on both sets of operations at once and
// returns how many calls reached the AI client.
func outlineConcurrently(t *testing.T, client *blockingAIClient, a, b *ports.Operations) int32 {
	t.Helper()
	req := ports.OutlineRequest{SourceText: "manuscript", Model: "m"}
	var wg sync.WaitGroup
	for _, ops := range []*ports.Operations{a, b} {
		wg.Go(func() {
			// The fake answers "{}", which has no chapters; only the call count matters here.
			_, _ = ops.Outline.GenerateOutline(context.Background(), req)
		})
	}
	// Wait until both callers are durably blocked (joined or inside the call), then release.
	synctest.Wait()
	close(client.release)
	wg.Wait()
	return client.calls.Load()
}

// TestKitOperationsShareOneGuard pins the reason Kit exists: operations rebuilt for a new
// roster stay on the Kit's guard and singleflight, so an identical call from a job on the
// old set and one on the new set is still collapsed into one AI call.
func TestKitOperationsShareOneGuard(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		client := &blockingAIClient{release: make(chan struct{})}
		args := validArgs(t)
		args.AIClient = client

		kit, err := NewKit(args)
		if err != nil {
			t.Fatalf("NewKit: %v", err)
		}
		before, err := kit.Operations(sameRoster(t))
		if err != nil {
			t.Fatalf("Operations: %v", err)
		}
		after, err := kit.Operations(sameRoster(t))
		if err != nil {
			t.Fatalf("Operations: %v", err)
		}

		if got := outlineConcurrently(t, client, before, after); got != 1 {
			t.Errorf("AI calls = %d, want 1 (operations from one Kit share the singleflight)", got)
		}
	})
}

// TestSeparateNewCallsDoNotShareAGuard is the control for the test above: two calls to New
// build two guards, so the same request is sent twice. Without it, the Kit test would also
// pass if the fake collapsed calls by itself.
func TestSeparateNewCallsDoNotShareAGuard(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		client := &blockingAIClient{release: make(chan struct{})}
		args := validArgs(t)
		args.AIClient = client

		first, err := New(args)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		second, err := New(args)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if got := outlineConcurrently(t, client, first, second); got != 2 {
			t.Errorf("AI calls = %d, want 2 (each New has its own singleflight)", got)
		}
	})
}

func TestNewKitDoesNotNeedARoster(t *testing.T) {
	t.Parallel()

	args := validArgs(t)
	args.Characters = nil
	kit, err := NewKit(args)
	if err != nil {
		t.Fatalf("NewKit without Characters: %v", err)
	}
	if _, err := kit.Operations(nil); err == nil {
		t.Error("Operations(nil) succeeded, want an error")
	}
	ops, err := kit.Operations(sameRoster(t))
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if ops.Outline == nil || ops.ChapterScript == nil || ops.DesignSheet == nil || ops.Panel == nil || ops.Page == nil || ops.ShotList == nil {
		t.Errorf("Operations = %+v, want all operations wired", ops)
	}
}

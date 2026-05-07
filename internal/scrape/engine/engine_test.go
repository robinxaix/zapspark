package engine_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

type mockEngine struct {
	name      string
	priority  int
	canHandle bool
	result    *engine.ScrapeResult
	scrapeErr error
}

func (e *mockEngine) Name() string                                      { return e.name }
func (e *mockEngine) Priority() int                                   { return e.priority }
func (e *mockEngine) CanHandle(ctx context.Context, url string) bool   { return e.canHandle }
func (e *mockEngine) Scrape(ctx context.Context, req *engine.ScrapeRequest) (*engine.ScrapeResult, error) {
	return e.result, e.scrapeErr
}

func TestEngineRegistry_SortByPriority(t *testing.T) {
	reg := engine.NewRegistry()

	reg.Register(&mockEngine{name: "low", priority: 10})
	reg.Register(&mockEngine{name: "high", priority: 100})
	reg.Register(&mockEngine{name: "medium", priority: 50})

	engines := reg.GetEngines()

	assert.Len(t, engines, 3)
	assert.Equal(t, "high", engines[0].Name())
	assert.Equal(t, "medium", engines[1].Name())
	assert.Equal(t, "low", engines[2].Name())
}

func TestEngineRegistry_Scrape_SuccessOnFirst(t *testing.T) {
	reg := engine.NewRegistry()

	reg.Register(&mockEngine{
		name:      "success",
		priority:  100,
		canHandle: true,
		result: &engine.ScrapeResult{
			URL:      "https://example.com",
			Markdown: "success content",
			Engine:   "success",
		},
	})

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{URL: "https://example.com"})

	assert.NoError(t, err)
	assert.Equal(t, "success", result.Engine)
	assert.Equal(t, "success content", result.Markdown)
}

func TestEngineRegistry_Scrape_FallbackToSecond(t *testing.T) {
	reg := engine.NewRegistry()

	reg.Register(&mockEngine{
		name:      "fail",
		priority:  100,
		canHandle: true,
		result:    nil,
		scrapeErr: assert.AnError,
	})

	reg.Register(&mockEngine{
		name:      "fallback",
		priority:  50,
		canHandle: true,
		result: &engine.ScrapeResult{
			URL:      "https://example.com",
			Markdown: "fallback content",
			Engine:   "fallback",
		},
	})

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{URL: "https://example.com"})

	assert.NoError(t, err)
	assert.Equal(t, "fallback", result.Engine)
}

func TestEngineRegistry_Scrape_SkipNotApplicable(t *testing.T) {
	reg := engine.NewRegistry()

	reg.Register(&mockEngine{
		name:      "skip",
		priority:  100,
		canHandle: false,
		result: &engine.ScrapeResult{
			Markdown: "should not reach",
		},
	})

	reg.Register(&mockEngine{
		name:      "use",
		priority:  50,
		canHandle: true,
		result: &engine.ScrapeResult{
			Markdown: "used engine",
			Engine:   "use",
		},
	})

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{URL: "https://example.com"})

	assert.NoError(t, err)
	assert.Equal(t, "use", result.Engine)
}

func TestEngineRegistry_Scrape_NoEngineAvailable(t *testing.T) {
	reg := engine.NewRegistry()

	_, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{URL: "https://example.com"})

	assert.Error(t, err)
	assert.Equal(t, engine.ErrNoEngineAvailable, err)
}

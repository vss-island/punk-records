package embedder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

// remote is a provider reached over HTTP, for the tests that hold for all of them.
type remote struct {
	name string
	// make builds the embedder with a key, or its defaults for every blank argument.
	make func(baseURL, model string, dims int, client *http.Client) (Embedder, error)
	// ok is a response with the vector [0.6, 0.8], and errorBody one that reports "no quota left".
	ok, errorBody string
	// empty are responses that parse but hold no vector.
	empty []string
}

var remotes = []remote{
	{
		name: "openai",
		make: func(baseURL, model string, dims int, client *http.Client) (Embedder, error) {
			return NewOpenAI("key", baseURL, model, dims, client)
		},
		ok:        `{"data":[{"embedding":[0.6,0.8]}]}`,
		errorBody: `{"error":{"message":"no quota left"}}`,
		empty:     []string{`{}`, `{"data":[]}`, `{"data":[{"embedding":[]}]}`},
	},
	{
		name: "gemini",
		make: func(baseURL, model string, dims int, client *http.Client) (Embedder, error) {
			return NewGemini("key", baseURL, model, dims, client)
		},
		ok:        `{"embedding":{"values":[0.6,0.8]}}`,
		errorBody: `{"error":{"message":"no quota left"}}`,
		empty:     []string{`{}`, `{"embedding":null}`, `{"embedding":{"values":[]}}`},
	},
	{
		name: "ollama",
		make: func(baseURL, model string, dims int, client *http.Client) (Embedder, error) {
			return NewOllama(baseURL, model, dims, true, client)
		},
		ok:        `{"embeddings":[[0.6,0.8]]}`,
		errorBody: `{"error":"no quota left"}`,
		empty:     []string{`{}`, `{"embeddings":[]}`, `{"embeddings":[[]]}`},
	},
}

// answering is a client whose every request gets the given response. The last
// request, with its body decoded, is kept in the returned value.
func answering(status int, body string) (*http.Client, *sentRequest) {
	sent := &sentRequest{}
	return newHandlerClient(func(w http.ResponseWriter, r *http.Request) {
		sent.url, sent.header, sent.body = r.URL.String(), r.Header, nil
		sent.method = r.Method
		_ = json.NewDecoder(r.Body).Decode(&sent.body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}), sent
}

type sentRequest struct {
	method, url string
	header      http.Header
	body        map[string]any
}

// With nothing but a key, a provider asks its public endpoint for its default
// model, and stores the vectors under that model's name and size.
func TestProviderDefaults(t *testing.T) {
	want := map[string]struct {
		url, model string
		dims       int
		body       map[string]any
	}{
		"openai": {
			"https://api.openai.com/v1/embeddings", "text-embedding-3-small", 1536,
			map[string]any{"input": "pool size", "model": "text-embedding-3-small"}, // no dimensions: older models refuse them
		},
		"gemini": {
			"https://generativelanguage.googleapis.com/v1beta/models/gemini-embedding-001:embedContent", "gemini-embedding-001", 768,
			map[string]any{
				"model": "models/gemini-embedding-001", "taskType": "RETRIEVAL_DOCUMENT", "outputDimensionality": 768.0,
				"content": map[string]any{"parts": []any{map[string]any{"text": "pool size"}}},
			},
		},
		"ollama": {
			"http://localhost:11434/api/embed", "embeddinggemma+prompts-v1", 768,
			map[string]any{"input": "title: none | text: pool size", "model": "embeddinggemma"},
		},
	}
	for _, r := range remotes {
		t.Run(r.name, func(t *testing.T) {
			client, sent := answering(http.StatusOK, r.ok)
			e, err := r.make(" ", " ", 0, client)
			if err != nil {
				t.Fatal(err)
			}
			w := want[r.name]
			if e.Name() != r.name || e.Model() != w.model || e.Dimensions() != w.dims {
				t.Errorf("got %s, model %q, %d dimensions; want model %q, %d", e.Name(), e.Model(), e.Dimensions(), w.model, w.dims)
			}
			// The answer has two dimensions, which is not what the default model makes.
			if _, err := e.Embed(context.Background(), "pool size", TaskDocument); !errors.Is(err, domain.ErrEmbeddingFailed) {
				t.Errorf("a vector of the wrong size: got %v, want ErrEmbeddingFailed", err)
			}
			if sent.method != http.MethodPost || sent.url != w.url || sent.header.Get("Content-Type") != "application/json" {
				t.Errorf("sent %s %s as %q; want a JSON POST to %s", sent.method, sent.url, sent.header.Get("Content-Type"), w.url)
			}
			if !reflect.DeepEqual(sent.body, w.body) {
				t.Errorf("sent %v\nwant %v", sent.body, w.body)
			}
		})
	}
}

// A base URL and model of the user's own replace the defaults, however they are written.
func TestProviderOverrides(t *testing.T) {
	want := map[string]string{
		"openai": "https://proxy.test/ai/v1/embeddings",
		"gemini": "https://proxy.test/ai/v1beta/models/custom:embedContent",
		"ollama": "https://proxy.test/ai/api/embed",
	}
	for _, r := range remotes {
		client, sent := answering(http.StatusOK, r.ok)
		model := "custom"
		if r.name == "gemini" {
			model = "models/custom" // as Google's API writes it
		}
		e, err := r.make("https://proxy.test/ai//", model, 2, client)
		if err != nil {
			t.Fatal(err)
		}
		emb, err := e.Embed(context.Background(), "pool size", TaskQuery)
		if err != nil {
			t.Errorf("%s: %v", r.name, err)
			continue
		}
		if sent.url != want[r.name] {
			t.Errorf("%s: sent to %s, want %s", r.name, sent.url, want[r.name])
		}
		if v := emb.Vector(); emb.Model() != "custom" || len(v) != 2 || v[0] != 0.6 || v[1] != 0.8 {
			t.Errorf("%s: got %v from model %q, want the provider's vector from custom", r.name, v, emb.Model())
		}
	}
}

// punkd's log is where an operator learns why embedding fails, so the error
// carries the status and the provider's reason, whatever form that takes.
func TestProviderErrorsSayWhy(t *testing.T) {
	for _, r := range remotes {
		for name, tc := range map[string]struct {
			status int
			body   string
			want   []string
		}{
			"the provider's own message": {http.StatusForbidden, r.errorBody, []string{"(403)", ": no quota left"}},
			"the lowest error status":    {http.StatusBadRequest, r.errorBody, []string{"(400)", "no quota left"}},
			"JSON of another shape":      {http.StatusBadRequest, `{"detail":"bad model"}`, []string{"(400)", "bad model"}},
			"a proxy's HTML page":        {http.StatusBadGateway, "<h1>Bad gateway</h1>\n", []string{"(502)", "<h1>Bad gateway</h1>"}},
			"success that isn't JSON":    {http.StatusOK, "<h1>Sign in</h1>", []string{"decode " + r.name + " response"}},
		} {
			client, _ := answering(tc.status, tc.body)
			e, err := r.make("", "", 2, client)
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.Embed(context.Background(), "pool size", TaskQuery)
			if !errors.Is(err, domain.ErrEmbeddingFailed) {
				t.Errorf("%s, %s: got %v, want ErrEmbeddingFailed", r.name, name, err)
				continue
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s, %s: error %q doesn't say %q", r.name, name, err, want)
				}
			}
		}
	}
}

func TestProviderAnswersWithoutAVector(t *testing.T) {
	for _, r := range remotes {
		for _, body := range r.empty {
			client, _ := answering(http.StatusOK, body)
			e, err := r.make("", "", 2, client)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.Embed(context.Background(), "pool size", TaskQuery); !errors.Is(err, domain.ErrEmbeddingFailed) || !strings.Contains(err.Error(), "empty") {
				t.Errorf("%s answering %s: got %v, want ErrEmbeddingFailed that says it is empty", r.name, body, err)
			}
		}
	}
}

// A response cut off half way is a failure, not a short vector.
func TestProviderResponseCutOff(t *testing.T) {
	for _, r := range remotes {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			body := io.MultiReader(strings.NewReader(r.ok), brokenReader{})
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(body)}, nil
		})}
		e, err := r.make("", "", 2, client)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Embed(context.Background(), "pool size", TaskQuery); !errors.Is(err, domain.ErrEmbeddingFailed) || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: got %v, want ErrEmbeddingFailed because of the cut-off response", r.name, err)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestHostedProvidersNeedAKey(t *testing.T) {
	if _, err := NewOpenAI(" ", "", "", 0, nil); err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Errorf("openai without a key: got %v, want an error that names OPENAI_API_KEY", err)
	}
	if _, err := NewGemini(" ", "", "", 0, nil); err == nil || !strings.Contains(err.Error(), "GEMINI_API_KEY") {
		t.Errorf("gemini without a key: got %v, want an error that names GEMINI_API_KEY", err)
	}
}

// A batch waiting out a rate limit stops when its caller gives up, and that
// says nothing about the provider.
func TestRateLimitWaitEndsWithTheCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e, err := NewOllama("", "", 2, true, newHandlerClient(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "10")
		w.WriteHeader(http.StatusTooManyRequests)
		cancel()
	}))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = e.Embed(RetryRateLimits(ctx), "pool size", TaskDocument)
	if !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrEmbeddingFailed) {
		t.Errorf("got %v, want the caller's cancellation and no ErrEmbeddingFailed", err)
	}
	if waited := time.Since(start); waited > 5*time.Second {
		t.Errorf("waited %v after the caller gave up", waited)
	}
}

// Vectors made by one release are compared with those of the next, so the
// values localhash makes may never change under the same model name.
func TestLocalHashVectorsAreStable(t *testing.T) {
	e := NewLocalHash(8)
	for text, want := range map[string][]float32{
		// Worked out separately from the definition: FNV-1a, words 2, trigrams 0.6.
		"Pool-size is 20!": {0.0, 0.0, -0.6358508, 0.0, 0.489116, -0.489116, 0.3423812, 0.0},
		"!?":               {1, 0, 0, 0, 0, 0, 0, 0}, // nothing to hash
	} {
		emb, err := e.Embed(context.Background(), text, TaskDocument)
		if err != nil {
			t.Fatal(err)
		}
		for i, v := range emb.Vector() {
			if diff := v - want[i]; diff > 1e-6 || diff < -1e-6 {
				t.Errorf("%q: got %v, want %v", text, emb.Vector(), want)
				break
			}
		}
	}
	if d := NewLocalHash(0).Dimensions(); d != 256 {
		t.Errorf("default dimensions = %d, want 256", d)
	}
}

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

// batchTimeout bounds one batch request from Client. Embedding a batch of long
// facts with a large model on a CPU takes more than its usual 30 seconds.
const batchTimeout = 5 * time.Minute

type storeFactsReq struct {
	Facts []domain.StoreFactInput `json:"facts"`
}

// storeFactsResp has the results of the facts stored, in order, and the
// failure that ended the batch, if any.
type storeFactsResp struct {
	Results []domain.StoredFact `json:"results"`
	Failed  *batchFailure       `json:"failed,omitempty"`
}

type batchFailure struct {
	Index  int    `json:"index"`
	Status int    `json:"status"` // as POST /api/v1/facts would answer
	Error  string `json:"error"`
}

func (s *Server) handleStoreFacts(w http.ResponseWriter, r *http.Request) error {
	var req storeFactsReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	defaults := ContextFromHeaders(r)
	for i := range req.Facts {
		req.Facts[i].Context = defaults.Merge(req.Facts[i].Context)
	}
	results, err := s.as(r).StoreFacts(r.Context(), req.Facts)
	resp := storeFactsResp{Results: results}
	if err != nil {
		var failed *domain.BatchError
		if !errors.As(err, &failed) {
			return err
		}
		s.logServerError(r, err)
		status, msg := PublicError(failed.Err)
		resp.Failed = &batchFailure{Index: failed.Index, Status: status, Error: msg}
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) handleReembed(w http.ResponseWriter, r *http.Request) error {
	var req domain.ReembedInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	req.Context = ContextFromHeaders(r).Merge(req.Context)
	res, err := s.as(r).ReembedFacts(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// StoreFacts stores up to domain.MaxBatchFacts facts in order. If one fails, it
// returns the results of those before it and a *domain.BatchError.
func (c *Client) StoreFacts(ctx context.Context, inputs []domain.StoreFactInput) ([]domain.StoredFact, error) {
	var resp storeFactsResp
	if err := c.forBatches().doJSON(ctx, http.MethodPost, "/api/v1/facts/batch", storeFactsReq{Facts: inputs}, nil, &resp); err != nil {
		return nil, err
	}
	if f := resp.Failed; f != nil {
		return resp.Results, &domain.BatchError{Index: f.Index, Err: statusError(f.Status, f.Error)}
	}
	if len(resp.Results) != len(inputs) {
		return resp.Results, fmt.Errorf("punkd answered for %d of %d facts", len(resp.Results), len(inputs))
	}
	return resp.Results, nil
}

// ReembedFacts embeds one batch of a company's facts with the model punkd uses now.
func (c *Client) ReembedFacts(ctx context.Context, input domain.ReembedInput) (*domain.ReembedResult, error) {
	return call[domain.ReembedResult](ctx, c.forBatches(), http.MethodPost, "/api/v1/reembed", input, nil)
}

// forBatches returns a copy of c that waits long enough for a batch.
func (c *Client) forBatches() *Client {
	httpClient := *c.httpClient
	if httpClient.Timeout > 0 {
		httpClient.Timeout = max(httpClient.Timeout, batchTimeout)
	}
	out := *c
	out.httpClient = &httpClient
	return &out
}

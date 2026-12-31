package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vss-island/punk-records/internal/domain"
)

func TestSetSummary(t *testing.T) {
	ctx := context.Background()
	svc := setupTestService(t)
	caller := domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout"}
	res, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: caller, Content: "the pool has 20 connections"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", " \n", "ghp" + "_" + strings.Repeat("a1B2c3", 6)} {
		if _, err := svc.SetSummary(ctx, res.Fact.ID, domain.SetSummaryInput{Context: caller, Summary: bad}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%q: want ErrInvalidInput, got %v", bad, err)
		}
	}
	f, err := svc.As(domain.Principal{Role: domain.RoleAdmin, KeyName: "titler"}).SetSummary(ctx, res.Fact.ID, domain.SetSummaryInput{Context: caller, Summary: " Pool limit "})
	if err != nil || f.Summary != "Pool limit" || f.ID != res.Fact.ID || f.SummaryAddedByKey != "titler" || f.SummaryAddedAt == nil {
		t.Errorf("got %+v, %v", f, err)
	}
}

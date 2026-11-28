package v1

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
)

func TestPaymentErrorStatus(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{payments.ErrPlatformRequired, http.StatusBadRequest},
		{payments.ErrStoreMethod, http.StatusBadRequest},
		{payments.ErrProductUnavailable, http.StatusNotFound},
		{fmt.Errorf("x: %w", payments.ErrOrderNotFound), http.StatusNotFound},
		{payments.ErrMethodUnavailable, http.StatusUnprocessableEntity},
		{payments.ErrChargeFailed, http.StatusBadGateway},
		{errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		if got := paymentErrorStatus(tc.err); got != tc.want {
			t.Errorf("paymentErrorStatus(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

func TestCatalogGroupsProductsByPlan(t *testing.T) {
	days, item, amount := 30, "crush", 5
	premium := &entities.SubscriptionPlan{Name: "Premium", Rank: 2, Features: []entities.SubscriptionPlanFeature{{FeatureKey: "see_likes"}}}
	plus := &entities.SubscriptionPlan{Name: "Plus", Rank: 1}
	premium.ID, plus.ID = uuid.New(), uuid.New()
	out := toCatalog([]entities.Product{
		{Code: "premium_1m", Kind: entities.ProductSubscription, PlanID: &premium.ID, Plan: premium, Days: &days},
		{Code: "crush_5", Kind: entities.ProductConsumable, ItemType: &item, Amount: &amount},
		{Code: "plus_1m", Kind: entities.ProductSubscription, PlanID: &plus.ID, Plan: plus, Days: &days},
		{Code: "premium_1y", Kind: entities.ProductSubscription, PlanID: &premium.ID, Plan: premium, Days: &days},
	})
	if len(out.Plans) != 2 || out.Plans[0].Name != "Plus" || out.Plans[1].Name != "Premium" {
		t.Fatalf("plans %+v", out.Plans)
	}
	if p := out.Plans[1]; len(p.Products) != 2 || p.Products[1].Code != "premium_1y" || len(p.Features) != 1 {
		t.Fatalf("premium %+v", p)
	}
	if len(out.Consumables) != 1 || out.Consumables[0].Code != "crush_5" {
		t.Fatalf("consumables %+v", out.Consumables)
	}
}

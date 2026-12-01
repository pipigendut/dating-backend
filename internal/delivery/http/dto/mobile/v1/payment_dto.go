package dtov1

import (
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// PaymentMethodItem is a way to pay. A store method (group "store") is paid
// with the store SDK, buying StoreProductID; every other one by creating an
// order.
type PaymentMethodItem struct {
	Code           string  `json:"code" example:"qris"`
	Name           string  `json:"name" example:"QRIS"`
	Group          string  `json:"group" enums:"qris,ewallet,va,card,store"`
	IconURL        *string `json:"icon_url"`
	StoreProductID *string `json:"store_product_id,omitempty"`
}

// CreateOrderRequest buys a product. Method is required unless the quote
// says there is nothing to pay (an upgrade the running pass covers).
type CreateOrderRequest struct {
	Product string `json:"product" binding:"required" example:"premium_1m"`
	Method  string `json:"method" example:"qris"`
}

// QuoteResponse is what buying a product costs now, shown before paying.
type QuoteResponse struct {
	Product string `json:"product" example:"ultimate_1m"`
	// Kind: new (nothing runs), extend (the same plan: days added after it
	// ends) or upgrade (a higher plan: starts now, the running pass's worth
	// off the price).
	Kind     string  `json:"kind" enums:"new,extend,upgrade"`
	Price    float64 `json:"price" example:"30000"`
	Credit   float64 `json:"credit" example:"13333"`
	Pay      float64 `json:"pay" example:"16667"`
	Currency string  `json:"currency" example:"IDR"`
	// Days: how long the plan bought runs; Until: when the user's plan ends
	// after buying.
	Days  int        `json:"days,omitempty" example:"30"`
	Until *time.Time `json:"until,omitempty"`
	// Converted: the running pass was worth the whole price, so nothing is
	// paid and it becomes Days of the new plan.
	Converted   bool       `json:"converted"`
	CurrentPlan string     `json:"current_plan,omitempty" example:"Premium"`
	CurrentEnds *time.Time `json:"current_ends,omitempty"`
	// CarriedDays, in the apps: the days of the new plan what is left of the
	// running one (a web pass, a promo) is kept as, after each store period.
	CarriedDays int `json:"carried_days,omitempty" example:"10"`
}

// OrderResponse is an order. A pending one carries what the client needs to
// pay it (checkout) and until when; poll it until it is no longer pending.
type OrderResponse struct {
	ID       uuid.UUID                `json:"id"`
	Number   string                   `json:"number" example:"SWP-20261128-K7Q2MX"`
	Status   string                   `json:"status" enums:"pending,paid,failed,expired,canceled,refunded"`
	Product  entities.ProductSnapshot `json:"product"`
	Amount   float64                  `json:"amount" example:"20000"`
	Currency string                   `json:"currency" example:"IDR"`
	// Credit: the upgraded pass's worth taken off the price (amount is what
	// was left to pay); Days: an upgrade's length when it differs.
	Credit        float64            `json:"credit,omitempty" example:"13333"`
	Days          *int               `json:"days,omitempty"`
	Method        string             `json:"method" example:"qris"`
	Checkout      *entities.Checkout `json:"checkout,omitempty"`
	ExpiresAt     *time.Time         `json:"expires_at,omitempty"`
	PaidAt        *time.Time         `json:"paid_at,omitempty"`
	FailureReason *string            `json:"failure_reason,omitempty"`
	CreatedAt     time.Time          `json:"created_at"`
}

type OrderListResponse struct {
	Items    []OrderResponse `json:"items"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int64           `json:"total"`
}

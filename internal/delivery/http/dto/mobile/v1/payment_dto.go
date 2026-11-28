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

type CreateOrderRequest struct {
	Product string `json:"product" binding:"required" example:"premium_1m"`
	Method  string `json:"method" binding:"required" example:"qris"`
}

// OrderResponse is an order. A pending one carries what the client needs to
// pay it (checkout) and until when; poll it until it is no longer pending.
type OrderResponse struct {
	ID            uuid.UUID                `json:"id"`
	Number        string                   `json:"number" example:"SWP-20261128-K7Q2MX"`
	Status        string                   `json:"status" enums:"pending,paid,failed,expired,canceled,refunded"`
	Product       entities.ProductSnapshot `json:"product"`
	Amount        float64                  `json:"amount" example:"20000"`
	Currency      string                   `json:"currency" example:"IDR"`
	Method        string                   `json:"method" example:"qris"`
	Checkout      *entities.Checkout       `json:"checkout,omitempty"`
	ExpiresAt     *time.Time               `json:"expires_at,omitempty"`
	PaidAt        *time.Time               `json:"paid_at,omitempty"`
	FailureReason *string                  `json:"failure_reason,omitempty"`
	CreatedAt     time.Time                `json:"created_at"`
}

type OrderListResponse struct {
	Items    []OrderResponse `json:"items"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int64           `json:"total"`
}

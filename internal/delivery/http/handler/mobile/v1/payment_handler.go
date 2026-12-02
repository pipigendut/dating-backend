package v1

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/repository"
)

var paymentsLogger = logging.Component("payments")

type PaymentHandler struct {
	payments *payments.Service
	media    storageUsecase
}

func NewPaymentHandler(p *payments.Service, media storageUsecase) *PaymentHandler {
	return &PaymentHandler{payments: p, media: media}
}

func paymentErrorStatus(err error) int {
	switch {
	case errors.Is(err, payments.ErrPlatformRequired), errors.Is(err, payments.ErrStoreMethod):
		return http.StatusBadRequest
	case errors.Is(err, payments.ErrProductUnavailable), errors.Is(err, payments.ErrOrderNotFound):
		return http.StatusNotFound
	case errors.Is(err, payments.ErrMethodUnavailable):
		return http.StatusUnprocessableEntity
	case errors.Is(err, payments.ErrChargeFailed):
		return http.StatusBadGateway
	case purchaseRuleCode(err) != "":
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

// purchaseRuleCode is errors.code of a purchase the running subscription
// rules out.
func purchaseRuleCode(err error) string {
	switch {
	case errors.Is(err, payments.ErrStoreRenews):
		return "store_renews"
	case errors.Is(err, payments.ErrStoreUpgrade):
		return "store_upgrade"
	case errors.Is(err, payments.ErrLowerPlan):
		return "lower_plan"
	case errors.Is(err, payments.ErrUpgradeLength):
		return "upgrade_length"
	case errors.Is(err, payments.ErrUpgradePending):
		return "upgrade_pending"
	}
	return ""
}

func paymentError(c *gin.Context, err error) {
	status := paymentErrorStatus(err)
	if status == http.StatusInternalServerError {
		_ = c.Error(err)
		base.Error(c, status, "Something went wrong", nil)
		return
	}
	if code := purchaseRuleCode(err); code != "" {
		base.Error(c, status, err.Error(), gin.H{"code": code})
		return
	}
	base.Error(c, status, err.Error(), nil)
}

func toOrderResponse(o *entities.Order) dtov1.OrderResponse {
	out := dtov1.OrderResponse{
		ID: o.ID, Number: o.Number, Status: string(o.Status), Product: o.Product, Amount: o.Amount, Currency: o.Currency,
		Credit: o.Credit, Days: o.Days,
		ExpiresAt: o.ExpiresAt, PaidAt: o.PaidAt, FailureReason: o.FailureReason, CreatedAt: o.CreatedAt,
	}
	if o.Status == entities.OrderPending {
		out.Checkout = o.Checkout
	}
	if o.Method != nil {
		out.Method = o.Method.Code
	}
	return out
}

// ListMethods godoc
// @Summary      Ways to pay for a product on this platform
// @Description  The platform is the X-Client-Platform header. A method of group "store" is bought with the store SDK (store_product_id); every other one with POST /payments/orders.
// @Tags         payments
// @Security     BearerAuth
// @Produce      json
// @Param        product query string true "Product code" example(premium_1m)
// @Param        X-Client-Platform header string true "Platform" Enums(web,ios,android)
// @Success      200 {object} base.BaseResponse{data=[]dtov1.PaymentMethodItem}
// @Failure      404 {object} base.BaseResponse "No such product for sale"
// @Router       /payments/methods [get]
func (h *PaymentHandler) ListMethods(c *gin.Context) {
	methods, err := h.payments.Methods(c.Request.Context(), c.Query("product"), clientinfo.From(c).Platform)
	if err != nil {
		paymentError(c, err)
		return
	}
	out := make([]dtov1.PaymentMethodItem, 0, len(methods))
	for _, m := range methods {
		item := dtov1.PaymentMethodItem{Code: m.Method.Code, Name: m.Method.Name, Group: string(m.Method.MethodGroup), StoreProductID: m.StoreProductID}
		if m.Method.Icon != nil {
			if url := h.media.MediaURL(m.Method.Icon); url != "" {
				item.IconURL = &url
			}
		}
		out = append(out, item)
	}
	base.OK(c, out)
}

// GetQuote godoc
// @Summary      What buying a product costs now, before paying
// @Description  On the web, against the running subscription: the same plan extends it; a higher plan upgrades it now, the running pass's remaining worth off the price (converted into days when it covers the whole price), to the same length; a lower plan, or anything on the web while a store subscription renews, is refused (409 with errors.code). In the apps (a store purchase): carried_days is what is left of a running plan not billed by a store, kept as days of the new plan after each store period.
// @Tags         payments
// @Security     BearerAuth
// @Produce      json
// @Param        X-Client-Platform header string true "Platform" Enums(web,ios,android)
// @Param        product query string true "Product code" example(ultimate_1m)
// @Success      200  {object}  base.BaseResponse{data=dtov1.QuoteResponse}
// @Failure      404  {object}  base.BaseResponse "Unknown product"
// @Failure      409  {object}  base.BaseResponse "errors.code store_renews, store_upgrade, lower_plan, upgrade_length or upgrade_pending"
// @Router       /payments/quote [get]
func (h *PaymentHandler) GetQuote(c *gin.Context) {
	q, err := h.payments.Quote(c.Request.Context(), c.MustGet("userID").(uuid.UUID), c.Query("product"), clientinfo.From(c).Platform)
	if err != nil {
		paymentError(c, err)
		return
	}
	out := dtov1.QuoteResponse{
		Product: q.Product.Code, Kind: string(q.Kind), Price: q.Price, Credit: q.Credit, Pay: q.Pay,
		Currency: q.Product.Currency, Days: q.Days, Converted: q.Converted, CarriedDays: q.CarriedDays,
	}
	if !q.Until.IsZero() {
		until := q.Until
		out.Until = &until
	}
	if q.Current != nil && q.Current.Plan != nil {
		out.CurrentPlan = q.Current.Plan.Name
		ends := q.Current.ExpiredAt
		out.CurrentEnds = &ends
	}
	base.OK(c, out)
}

// CreateOrder godoc
// @Summary      Order a product, to pay with a web payment method
// @Description  Creates a pending order and starts the payment with the method's provider. The response carries what the user needs to pay (redirect URL, QR string, virtual account number...) and the deadline. What was bought is given once the provider confirms the payment; poll GET /payments/orders/{id}.
// @Tags         payments
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        X-Client-Platform header string true "Platform" Enums(web,ios,android)
// @Param        request body dtov1.CreateOrderRequest true "Product and method codes"
// @Success      201 {object} base.BaseResponse{data=dtov1.OrderResponse}
// @Failure      400 {object} base.BaseResponse "No platform, or a store method (buy it in the store)"
// @Failure      404 {object} base.BaseResponse "No such product for sale"
// @Failure      422 {object} base.BaseResponse "The method isn't available on this platform"
// @Failure      502 {object} base.BaseResponse "The provider did not start the payment"
// @Router       /payments/orders [post]
func (h *PaymentHandler) CreateOrder(c *gin.Context) {
	var req dtov1.CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Choose a product and a payment method", nil)
		return
	}
	order, err := h.payments.CreateOrder(c.Request.Context(), c.MustGet("userID").(uuid.UUID), req.Product, req.Method, clientinfo.From(c).Platform)
	if err != nil {
		paymentError(c, err)
		return
	}
	base.Created(c, toOrderResponse(order))
}

// GetOrder godoc
// @Summary  One of your orders
// @Tags     payments
// @Security BearerAuth
// @Produce  json
// @Param    id path string true "Order ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.OrderResponse}
// @Failure  404 {object} base.BaseResponse
// @Router   /payments/orders/{id} [get]
func (h *PaymentHandler) GetOrder(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusNotFound, payments.ErrOrderNotFound.Error(), nil)
		return
	}
	order, err := h.payments.Order(c.Request.Context(), c.MustGet("userID").(uuid.UUID), id)
	if err != nil {
		paymentError(c, err)
		return
	}
	base.OK(c, toOrderResponse(order))
}

// ListOrders godoc
// @Summary  Your orders, newest first (web orders and store purchases)
// @Tags     payments
// @Security BearerAuth
// @Produce  json
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=dtov1.OrderListResponse}
// @Router   /payments/orders [get]
func (h *PaymentHandler) ListOrders(c *gin.Context) {
	n, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(repository.DefaultPageSize)))
	page := repository.Page{Number: n, Size: size}.Normalize()
	orders, total, err := h.payments.Orders(c.Request.Context(), c.MustGet("userID").(uuid.UUID), page)
	if err != nil {
		paymentError(c, err)
		return
	}
	out := dtov1.OrderListResponse{Items: make([]dtov1.OrderResponse, 0, len(orders)), Page: page.Number, PageSize: page.Size, Total: total}
	for i := range orders {
		out.Items = append(out.Items, toOrderResponse(&orders[i]))
	}
	base.OK(c, out)
}

// maxWebhookBody bounds a notification; providers send a few kilobytes.
const maxWebhookBody = 1 << 20

// Webhook godoc
// @Summary      Notifications from a payment provider
// @Description  Called by the providers, not the app. The notification is verified by the provider's adapter, recorded, and applied; a repeated one is acknowledged and ignored.
// @Tags         payments
// @Accept       json
// @Produce      json
// @Param        provider path string true "Provider code" example(midtrans)
// @Success      200 {object} base.BaseResponse
// @Failure      400 {object} base.BaseResponse "Not a valid notification"
// @Failure      404 {object} base.BaseResponse "Unknown provider"
// @Router       /payments/webhooks/{provider} [post]
func (h *PaymentHandler) Webhook(c *gin.Context) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBody))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid notification", nil)
		return
	}
	provider := c.Param("provider")
	err = h.payments.HandleWebhook(c.Request.Context(), provider, c.Request.Header, body)
	switch {
	case err == nil:
		base.OK(c, nil)
	case errors.Is(err, payments.ErrUnknownProvider):
		base.Error(c, http.StatusNotFound, "Not found", nil)
	case errors.Is(err, payments.ErrUnverified):
		paymentsLogger.WarnContext(c.Request.Context(), "notification rejected", "provider", provider, "error", err)
		base.Error(c, http.StatusBadRequest, "Invalid notification", nil)
	default:
		// The provider retries; nothing was recorded.
		_ = c.Error(err)
		base.Error(c, http.StatusInternalServerError, "Try again later", nil)
	}
}

package adminhandler

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func orderStatuses() []string {
	out := make([]string, 0, len(entities.OrderStatuses))
	for _, s := range entities.OrderStatuses {
		out = append(out, string(s))
	}
	return out
}

// ---- products ------------------------------------------------------------------

func toProduct(p *entities.Product) admindto.ProductResponse {
	out := admindto.ProductResponse{
		ID: p.ID, Code: p.Code, Name: p.Name, Kind: string(p.Kind), PlanID: p.PlanID, Days: p.Days,
		ItemType: p.ItemType, Amount: p.Amount, Price: p.Price, Currency: p.Currency,
		AppleProductID: p.AppleProductID, GoogleProductID: p.GoogleProductID,
		IsActive: p.IsActive, SortOrder: p.SortOrder, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if p.Plan != nil {
		out.PlanName = p.Plan.Name
	}
	return out
}

func productInput(r admindto.SaveProductRequest) adminsvc.SaveProductInput {
	return adminsvc.SaveProductInput{
		Code: r.Code, Name: r.Name, Kind: entities.ProductKind(r.Kind), PlanID: r.PlanID, Days: r.Days,
		ItemType: r.ItemType, Amount: r.Amount, Price: r.Price, Currency: r.Currency,
		AppleProductID: r.AppleProductID, GoogleProductID: r.GoogleProductID, IsActive: r.IsActive, SortOrder: r.SortOrder,
	}
}

// ListProducts godoc
// @Summary  Products: plans for a number of days, boosts and crushes (active and inactive)
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]admindto.ProductResponse}
// @Router   /products [get]
func (h *Handler) ListProducts(c *gin.Context) {
	products, err := h.svc.Catalog.ListProducts(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, mapEach(products, toProduct))
}

// GetProduct godoc
// @Summary  One product
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Product ID"
// @Success  200 {object} base.BaseResponse{data=admindto.ProductResponse}
// @Router   /products/{id} [get]
func (h *Handler) GetProduct(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p, err := h.svc.Catalog.GetProduct(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toProduct(p))
}

// CreateProduct godoc
// @Summary  Create a product
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    request body admindto.SaveProductRequest true "Product"
// @Success  201 {object} base.BaseResponse{data=admindto.ProductResponse}
// @Router   /products [post]
func (h *Handler) CreateProduct(c *gin.Context) {
	var req admindto.SaveProductRequest
	if !bind(c, &req) {
		return
	}
	p, err := h.svc.Catalog.CreateProduct(c.Request.Context(), actor(c), productInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, toProduct(p))
}

// UpdateProduct godoc
// @Summary  Edit a product (orders keep what they bought)
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Product ID"
// @Param    request body admindto.SaveProductRequest true "Product"
// @Success  200 {object} base.BaseResponse{data=admindto.ProductResponse}
// @Router   /products/{id} [put]
func (h *Handler) UpdateProduct(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SaveProductRequest
	if !bind(c, &req) {
		return
	}
	p, err := h.svc.Catalog.UpdateProduct(c.Request.Context(), actor(c), id, productInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toProduct(p))
}

// DeleteProduct godoc
// @Summary  Delete a product nobody bought (one with orders is switched off instead)
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Product ID"
// @Success  200 {object} base.BaseResponse
// @Failure  409 {object} base.BaseResponse "The product has orders"
// @Router   /products/{id} [delete]
func (h *Handler) DeleteProduct(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Catalog.DeleteProduct(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// ---- providers and methods -------------------------------------------------------

func toProvider(p *payments.ProviderInfo) admindto.PaymentProviderResponse {
	return admindto.PaymentProviderResponse{
		ID: p.ID, Code: p.Code, Name: p.Name, Kind: string(p.Kind), IsActive: p.IsActive,
		Configured: p.Configured, ActiveMethods: p.ActiveMethods,
	}
}

// ListPaymentProviders godoc
// @Summary  Payment providers, whether the server has their credentials, and how many active methods use each
// @Tags     admin-payments
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]admindto.PaymentProviderResponse}
// @Router   /payments/providers [get]
func (h *Handler) ListPaymentProviders(c *gin.Context) {
	providers, err := h.svc.Payments.Providers(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, mapEach(providers, toProvider))
}

// UpdatePaymentProvider godoc
// @Summary      Switch a payment provider on or off
// @Description  It goes on only when configured on the server, and off only when no active method uses it.
// @Tags         admin-payments
// @Security     AdminBearer
// @Param        id path string true "Provider ID"
// @Param        request body admindto.SetPaymentProviderRequest true "Provider"
// @Success      200 {object} base.BaseResponse{data=[]admindto.PaymentProviderResponse}
// @Failure      409 {object} base.BaseResponse "Not configured, or in use by active methods"
// @Router       /payments/providers/{id} [put]
func (h *Handler) UpdatePaymentProvider(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SetPaymentProviderRequest
	if !bind(c, &req) {
		return
	}
	if _, err := h.svc.Payments.SetProviderActive(c.Request.Context(), actor(c), id, *req.IsActive); err != nil {
		fail(c, err)
		return
	}
	h.ListPaymentProviders(c)
}

func toMethod(m *adminsvc.MethodView) admindto.PaymentMethodResponse {
	out := admindto.PaymentMethodResponse{
		ID: m.ID, Code: m.Code, Name: m.Name, Group: string(m.MethodGroup), IsActive: m.IsActive,
		SortOrder: m.SortOrder, ProviderID: m.ProviderID, UpdatedAt: m.UpdatedAt,
		Platforms: make([]string, 0, len(m.Platforms)), Supports: make([]admindto.MethodSupportResponse, 0, len(m.Supports)),
	}
	for _, p := range m.Platforms {
		out.Platforms = append(out.Platforms, string(p))
	}
	if m.Provider != nil {
		out.Provider = m.Provider.Code
	}
	if m.IconURL != "" {
		out.IconURL = &m.IconURL
	}
	for _, sp := range m.Supports {
		out.Supports = append(out.Supports, admindto.MethodSupportResponse{
			ProviderID: sp.ProviderID, ProviderCode: sp.Provider.Code, ProviderName: sp.Provider.Name,
			ProviderActive: sp.Provider.IsActive, Configured: sp.Configured,
			ProviderChannel: sp.ProviderChannel, FeeFlat: sp.FeeFlat, FeePercent: sp.FeePercent,
		})
	}
	return out
}

// ListPaymentMethods godoc
// @Summary  Payment methods with the providers supporting each (the options of its provider dropdown) and their fees
// @Tags     admin-payments
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]admindto.PaymentMethodResponse}
// @Router   /payments/methods [get]
func (h *Handler) ListPaymentMethods(c *gin.Context) {
	methods, err := h.svc.Payments.Methods(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, mapEach(methods, toMethod))
}

// UpdatePaymentMethod godoc
// @Summary      Choose the provider of a payment method and switch it on or off
// @Description  The provider must support the method; an active method needs a provider that is active and configured.
// @Tags         admin-payments
// @Security     AdminBearer
// @Param        id path string true "Method ID"
// @Param        request body admindto.SetPaymentMethodRequest true "Method"
// @Success      200 {object} base.BaseResponse{data=[]admindto.PaymentMethodResponse}
// @Failure      400 {object} base.BaseResponse "The provider does not support the method, or an active method has none"
// @Failure      409 {object} base.BaseResponse "The provider is switched off or not configured"
// @Router       /payments/methods/{id} [put]
func (h *Handler) UpdatePaymentMethod(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SetPaymentMethodRequest
	if !bind(c, &req) {
		return
	}
	if _, err := h.svc.Payments.SetMethod(c.Request.Context(), actor(c), id, req.ProviderID, *req.IsActive); err != nil {
		fail(c, err)
		return
	}
	h.ListPaymentMethods(c)
}

// UpdateProviderFee godoc
// @Summary      Set what a provider charges for a payment method
// @Description  A flat amount plus a percentage of the order. It is the fee recorded on orders whose provider does not report one.
// @Tags         admin-payments
// @Security     AdminBearer
// @Param        id path string true "Method ID"
// @Param        provider_id path string true "Provider ID"
// @Param        request body admindto.SetProviderFeeRequest true "Fee"
// @Success      200 {object} base.BaseResponse{data=[]admindto.PaymentMethodResponse}
// @Failure      400 {object} base.BaseResponse "A negative amount, or a percentage outside 0 to below 100"
// @Failure      404 {object} base.BaseResponse "The provider does not support the method"
// @Router       /payments/methods/{id}/providers/{provider_id}/fee [put]
func (h *Handler) UpdateProviderFee(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	providerID, ok := pathID(c, "provider_id")
	if !ok {
		return
	}
	var req admindto.SetProviderFeeRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Payments.SetProviderFee(c.Request.Context(), actor(c), id, providerID, *req.FeeFlat, *req.FeePercent); err != nil {
		fail(c, err)
		return
	}
	h.ListPaymentMethods(c)
}

// UpdatePaymentMethodIcon godoc
// @Summary      Set or remove a payment method's icon
// @Description  media_id is a completed admin upload with purpose payment_method_icon (PNG, JPEG or WebP, up to 1 MB); null removes the icon. The replaced icon is deleted.
// @Tags         admin-payments
// @Security     AdminBearer
// @Param        id path string true "Method ID"
// @Param        request body admindto.SetPaymentMethodIconRequest true "Icon"
// @Success      200 {object} base.BaseResponse{data=[]admindto.PaymentMethodResponse}
// @Failure      400 {object} base.BaseResponse "Not an upload for payment method icons, or not ready"
// @Router       /payments/methods/{id}/icon [put]
func (h *Handler) UpdatePaymentMethodIcon(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SetPaymentMethodIconRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Payments.SetMethodIcon(c.Request.Context(), actor(c), id, req.MediaID); err != nil {
		fail(c, err)
		return
	}
	h.ListPaymentMethods(c)
}

// ---- orders and the report ----------------------------------------------------------

func toOrder(o *entities.Order) admindto.OrderResponse {
	out := admindto.OrderResponse{
		ID: o.ID, Number: o.Number, UserID: o.UserID, ProductID: o.ProductID, Product: o.Product,
		Amount: o.Amount, Currency: o.Currency, Fee: o.Fee, Net: o.Net, Platform: string(o.Platform),
		Status: string(o.Status), ProviderRef: o.ProviderRef, StoreOriginalRef: o.StoreOriginalRef,
		IsRenewal: o.IsRenewal, Environment: string(o.Environment), ExpiresAt: o.ExpiresAt,
		PaidAt: o.PaidAt, RefundedAt: o.RefundedAt, FailureReason: o.FailureReason, CreatedAt: o.CreatedAt,
		Credit: o.Credit, CreditOrderID: o.CreditOrderID, Days: o.Days,
	}
	if o.Method != nil {
		out.Method = o.Method.Code
	}
	if o.Provider != nil {
		out.Provider = o.Provider.Code
	}
	if o.User != nil {
		out.UserName, out.UserEmail = o.User.FullName, o.User.Email
	}
	return out
}

// orderFilter reads the filters of the order list and export.
func orderFilter(c *gin.Context) (payments.OrderFilter, bool) {
	f := payments.OrderFilter{
		Status: entities.OrderStatus(c.Query("status")), Platform: entities.Platform(c.Query("platform")), Number: c.Query("number"),
	}
	ids := map[string]**uuid.UUID{"provider_id": &f.ProviderID, "method_id": &f.MethodID, "product_id": &f.ProductID, "user_id": &f.UserID}
	for name, dst := range ids {
		if raw := c.Query(name); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				base.Error(c, http.StatusBadRequest, "Invalid "+name, nil)
				return f, false
			}
			*dst = &id
		}
	}
	for name, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if raw := c.Query(name); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				base.Error(c, http.StatusBadRequest, "Invalid "+name+": use an RFC 3339 time such as 2026-11-01T00:00:00+07:00", nil)
				return f, false
			}
			*dst = &t
		}
	}
	return f, true
}

// ListOrders godoc
// @Summary  Orders from every channel, web and stores, newest first
// @Tags     admin-payments
// @Security AdminBearer
// @Param    status query string false "Status" Enums(pending,paid,failed,expired,canceled,refunded)
// @Param    provider_id query string false "Provider ID"
// @Param    method_id query string false "Method ID"
// @Param    product_id query string false "Product ID"
// @Param    user_id query string false "User ID"
// @Param    platform query string false "Platform" Enums(web,ios,android)
// @Param    number query string false "Order number"
// @Param    from query string false "Created at or after (RFC 3339)"
// @Param    to query string false "Created before (RFC 3339)"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.OrderResponse]}
// @Router   /payments/orders [get]
func (h *Handler) ListOrders(c *gin.Context) {
	f, ok := orderFilter(c)
	if !ok {
		return
	}
	p := page(c)
	orders, total, err := h.svc.Payments.Orders(c.Request.Context(), f, p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(orders, toOrder), p, total))
}

// GetOrder godoc
// @Summary  One order with every notification its provider sent about it
// @Tags     admin-payments
// @Security AdminBearer
// @Param    id path string true "Order ID"
// @Success  200 {object} base.BaseResponse{data=admindto.OrderDetailResponse}
// @Router   /payments/orders/{id} [get]
func (h *Handler) GetOrder(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	o, events, err := h.svc.Payments.Order(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := admindto.OrderDetailResponse{OrderResponse: toOrder(o), Checkout: o.Checkout, Events: make([]admindto.PaymentEventResponse, 0, len(events))}
	for _, e := range events {
		out.Events = append(out.Events, admindto.PaymentEventResponse{
			ID: e.ID, ReceivedAt: e.ReceivedAt, ExternalID: e.ExternalID, EventType: e.EventType,
			Payload: e.Payload, ProcessedAt: e.ProcessedAt, Error: e.Error,
		})
	}
	base.OK(c, out)
}

// ExportOrders godoc
// @Summary  The orders matching the filters as CSV
// @Tags     admin-payments
// @Security AdminBearer
// @Produce  text/csv
// @Param    status query string false "Status" Enums(pending,paid,failed,expired,canceled,refunded)
// @Param    provider_id query string false "Provider ID"
// @Param    method_id query string false "Method ID"
// @Param    product_id query string false "Product ID"
// @Param    user_id query string false "User ID"
// @Param    platform query string false "Platform" Enums(web,ios,android)
// @Param    from query string false "Created at or after (RFC 3339)"
// @Param    to query string false "Created before (RFC 3339)"
// @Success  200 {string} string "CSV"
// @Router   /payments/orders/export.csv [get]
func (h *Handler) ExportOrders(c *gin.Context) {
	f, ok := orderFilter(c)
	if !ok {
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="orders-%s.csv"`, time.Now().UTC().Format("20060102-150405")))
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{
		"number", "created_at", "status", "user_id", "user_name", "user_email", "product", "kind", "amount", "currency", "fee", "net",
		"method", "provider", "platform", "provider_ref", "store_original_ref", "is_renewal", "environment", "paid_at", "refunded_at", "failure_reason",
	})
	money := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', 2, 64)
	}
	at := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	str := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	err := h.svc.Payments.EachOrder(c.Request.Context(), f, func(o *entities.Order) error {
		r := toOrder(o)
		return w.Write([]string{
			o.Number, o.CreatedAt.UTC().Format(time.RFC3339), r.Status, o.UserID.String(), r.UserName, str(r.UserEmail), o.Product.Code, string(o.Product.Kind),
			money(&o.Amount), o.Currency, money(o.Fee), money(o.Net), r.Method, r.Provider, r.Platform,
			str(o.ProviderRef), str(o.StoreOriginalRef), strconv.FormatBool(o.IsRenewal), r.Environment,
			at(o.PaidAt), at(o.RefundedAt), str(o.FailureReason),
		})
	})
	w.Flush()
	if err != nil {
		// The header is sent; the cut-off file is the only sign left.
		_ = c.Error(err)
	}
}

// PaymentsReport godoc
// @Summary      Sales over a period: totals by day, provider, method, product and platform
// @Description  Counts web and store orders alike, per currency. Sales are orders paid in the period; refunds orders refunded in it. Days are counted in tz.
// @Tags         admin-payments
// @Security     AdminBearer
// @Param        from query string true "First day (YYYY-MM-DD)"
// @Param        to query string true "Last day, included (YYYY-MM-DD)"
// @Param        tz query string false "IANA time zone of the days" default(UTC)
// @Success      200 {object} base.BaseResponse{data=payments.Report}
// @Router       /payments/report [get]
func (h *Handler) PaymentsReport(c *gin.Context) {
	loc, err := time.LoadLocation(c.DefaultQuery("tz", "UTC"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid tz: use an IANA time zone such as Asia/Jakarta", nil)
		return
	}
	from, err1 := time.ParseInLocation(time.DateOnly, c.Query("from"), loc)
	last, err2 := time.ParseInLocation(time.DateOnly, c.Query("to"), loc)
	if err1 != nil || err2 != nil {
		base.Error(c, http.StatusBadRequest, "from and to are required days (YYYY-MM-DD)", nil)
		return
	}
	report, err := h.svc.Payments.Report(c.Request.Context(), from, last.AddDate(0, 0, 1), loc)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, report)
}

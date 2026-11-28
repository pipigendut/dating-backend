package payments

import (
	"fmt"
	"sync"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// Registry holds the provider adapters the server can use: those whose
// credentials are configured.
type Registry struct {
	mu       sync.RWMutex
	gateways map[string]gatewayEntry
	stores   map[string]Store
}

type gatewayEntry struct {
	gateway Gateway
	env     entities.PaymentEnvironment
}

func NewRegistry() *Registry {
	return &Registry{gateways: map[string]gatewayEntry{}, stores: map[string]Store{}}
}

// AddGateway registers a gateway; env is where its credentials charge
// (sandbox or production), recorded on the orders it takes.
func (r *Registry) AddGateway(g Gateway, env entities.PaymentEnvironment) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mustBeNew(g.Code())
	r.gateways[g.Code()] = gatewayEntry{gateway: g, env: env}
}

// AddStore registers a store.
func (r *Registry) AddStore(s Store) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mustBeNew(s.Code())
	r.stores[s.Code()] = s
}

func (r *Registry) mustBeNew(code string) {
	_, g := r.gateways[code]
	_, s := r.stores[code]
	if g || s {
		panic(fmt.Sprintf("payments: provider %q registered twice", code))
	}
}

// Gateway returns the gateway of a provider code and its environment.
func (r *Registry) Gateway(code string) (Gateway, entities.PaymentEnvironment, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.gateways[code]
	return e.gateway, e.env, ok
}

// Store returns the store of a provider code.
func (r *Registry) Store(code string) (Store, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.stores[code]
	return s, ok
}

// Configured reports whether a provider of the given kind has an adapter.
func (r *Registry) Configured(code string, kind entities.ProviderKind) bool {
	switch kind {
	case entities.ProviderGateway:
		_, _, ok := r.Gateway(code)
		return ok
	case entities.ProviderStore:
		_, ok := r.Store(code)
		return ok
	}
	return false
}

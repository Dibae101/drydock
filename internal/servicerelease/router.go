package servicerelease

import (
	"errors"
	"net/http"
	"sync"
)

// Router serves an operator-registered handler for an immutable release. It
// does not bind listeners or accept destinations from requests or model text.
type Router struct {
	mu      sync.RWMutex
	slots   map[string]routeSlot
	current Snapshot
	store   *routeStore
	closed  bool
}
type Snapshot struct {
	Digest     string
	Generation uint64
}
type routeSlot struct {
	attempt string
	handler http.Handler
}

const routeIdentityHeader = "X-Drydock-Release"

func NewRouter(initial, attempt string, handler http.Handler) (*Router, error) {
	if !digest.MatchString(initial) || !attemptID.MatchString(attempt) || handler == nil {
		return nil, ErrInvalid
	}
	return &Router{slots: map[string]routeSlot{initial: {attempt, handler}}, current: Snapshot{initial, 1}}, nil
}

// Close stops accepting new routing changes and releases the durable state
// writer lock. Any already-dispatched HTTP request may finish.
func (r *Router) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	if r.store != nil {
		return r.store.close()
	}
	return nil
}

func (r *Router) Register(id, attempt string, handler http.Handler) error {
	if !digest.MatchString(id) || !attemptID.MatchString(attempt) || handler == nil {
		return ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errRouteClosed
	}
	if _, exists := r.slots[id]; exists {
		return errors.New("a registered release cannot be overwritten")
	}
	if len(r.slots) >= 4 {
		return errors.New("private route has too many registered releases")
	}
	r.slots[id] = routeSlot{attempt, handler}
	return nil
}

func (r *Router) Current() Snapshot { r.mu.RLock(); defer r.mu.RUnlock(); return r.current }

// Switch is a generation-aware compare-and-swap. Even switching away and back
// to the same digest invalidates an older snapshot.
func (r *Router) Switch(expected Snapshot, to string) (Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return r.current, errRouteClosed
	}
	if r.current != expected {
		return r.current, ErrStale
	}
	if _, ok := r.slots[to]; !ok || expected.Digest == to {
		return r.current, ErrInvalid
	}
	if expected.Generation == ^uint64(0) {
		return r.current, ErrInvalid
	}
	next := Snapshot{Digest: to, Generation: expected.Generation + 1}
	if r.store != nil {
		committed, err := r.store.write(next)
		if committed {
			r.current = next
		}
		if err != nil {
			return r.current, err
		}
	}
	r.current = next
	return r.current, nil
}
func (r *Router) Discard(id, attempt string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errRouteClosed
	}
	slot, ok := r.slots[id]
	if !ok {
		return nil
	}
	if r.current.Digest == id || slot.attempt != attempt {
		return errors.New("refusing to discard active or foreign release")
	}
	delete(r.slots, id)
	return nil
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodConnect || req.Header.Get("Upgrade") != "" {
		http.Error(w, "Unsupported on the private release route.", http.StatusBadRequest)
		return
	}
	r.mu.RLock()
	current := r.current
	slot, ok := r.slots[current.Digest]
	closed := r.closed
	r.mu.RUnlock()
	if !ok || closed {
		http.Error(w, "No verified private release.", http.StatusServiceUnavailable)
		return
	}
	// Never forward a client-provided release identity to the handler.
	inbound := req.Clone(req.Context())
	inbound.Header.Del(routeIdentityHeader)
	response := &identifiedResponse{ResponseWriter: w, id: current.Digest}
	slot.handler.ServeHTTP(response, inbound)
	if !response.sent {
		response.WriteHeader(http.StatusOK)
	}
}

type identifiedResponse struct {
	http.ResponseWriter
	id   string
	sent bool
}

func (w *identifiedResponse) WriteHeader(status int) {
	if w.sent {
		return
	}
	w.Header().Set(routeIdentityHeader, w.id)
	w.ResponseWriter.WriteHeader(status)
	if status >= 200 {
		w.sent = true
	}
}
func (w *identifiedResponse) Write(body []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

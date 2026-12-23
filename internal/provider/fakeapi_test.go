package provider_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testKey = "ace_test"

type fakeSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

type fakeDestination struct {
	ID             string `json:"id"`
	URL            string `json:"url"`
	CreatedAt      int64  `json:"created_at"`
	RateLimit      int64  `json:"rate_limit"`
	MaxConcurrency int64  `json:"max_concurrency"`
	TimeoutMs      int64  `json:"timeout_ms"`
	Retries        int64  `json:"retries"`
}

type fakeFilter struct {
	Field  string   `json:"field"`
	Values []string `json:"values"`
}

type fakeAPI struct {
	mu           sync.Mutex
	next         int
	sources      map[string]*fakeSource
	destinations map[string]map[string]*fakeDestination
	filters      map[string]*fakeFilter
	checks       map[string]string
	secrets      map[string]string
	server       *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	api := &fakeAPI{
		sources:      map[string]*fakeSource{},
		destinations: map[string]map[string]*fakeDestination{},
		filters:      map[string]*fakeFilter{},
		checks:       map[string]string{},
		secrets:      map[string]string{},
	}
	api.server = httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(api.server.Close)
	return api
}

func (a *fakeAPI) url() string {
	return a.server.URL
}

func (a *fakeAPI) removeSource(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sources, id)
	delete(a.destinations, id)
}

func (a *fakeAPI) removeDestination(sourceID, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.destinations[sourceID], id)
}

func (a *fakeAPI) rotateSecret(sourceID, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secrets[sourceID+"/"+id] = "whsec_rotated"
}

func (a *fakeAPI) sourceNames() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	names := []string{}
	for _, source := range a.sources {
		names = append(names, source.Name)
	}
	return names
}

func (a *fakeAPI) filterOf(sourceID, id string) *fakeFilter {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.filters[sourceID+"/"+id]
}

func (a *fakeAPI) destinationOf(sourceID, id string) *fakeDestination {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.destinations[sourceID][id]
}

func (a *fakeAPI) checkOf(sourceID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.checks[sourceID]
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func failure(w http.ResponseWriter, status int, code, reason string) {
	reply(w, status, map[string]string{"error": code, "reason": reason})
}

func (a *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if r.Header.Get("Authorization") != "Bearer "+testKey {
		failure(w, http.StatusUnauthorized, "unauthorized", "invalid_api_key")
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/sources"), "/"), "/")
	if parts[0] == "" {
		a.sourcesRoute(w, r)
		return
	}
	source, ok := a.sources[parts[0]]
	if !ok {
		failure(w, http.StatusNotFound, "not_found", "source")
		return
	}
	switch {
	case len(parts) == 1:
		a.sourceRoute(w, r, source)
	case parts[1] == "signature-check":
		a.signatureCheckRoute(w, r, source)
	case parts[1] == "destinations" && len(parts) == 2:
		a.destinationsRoute(w, r, source)
	case parts[1] == "destinations":
		a.destinationRoute(w, r, source, parts[2], parts[3:])
	default:
		failure(w, http.StatusNotFound, "not_found", "route")
	}
}

func (a *fakeAPI) sourcesRoute(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var body struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if a.nameTaken(body.Name, "") {
			failure(w, http.StatusConflict, "conflict", "source_name_already_exists")
			return
		}
		a.next++
		source := &fakeSource{ID: fmt.Sprintf("src%d", a.next), Name: body.Name, CreatedAt: 1700000000 + int64(a.next)}
		a.sources[source.ID] = source
		reply(w, http.StatusCreated, source)
	default:
		failure(w, http.StatusMethodNotAllowed, "method_not_allowed", "")
	}
}

func (a *fakeAPI) nameTaken(name, except string) bool {
	for _, source := range a.sources {
		if source.ID != except && strings.EqualFold(source.Name, name) {
			return true
		}
	}
	return false
}

func (a *fakeAPI) sourceRoute(w http.ResponseWriter, r *http.Request, source *fakeSource) {
	switch r.Method {
	case http.MethodGet:
		reply(w, http.StatusOK, source)
	case http.MethodPut:
		var body struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if a.nameTaken(body.Name, source.ID) {
			failure(w, http.StatusConflict, "conflict", "source_name_already_exists")
			return
		}
		source.Name = body.Name
		reply(w, http.StatusOK, source)
	case http.MethodDelete:
		delete(a.sources, source.ID)
		delete(a.destinations, source.ID)
		reply(w, http.StatusNoContent, nil)
	}
}

func (a *fakeAPI) signatureCheckRoute(w http.ResponseWriter, r *http.Request, source *fakeSource) {
	switch r.Method {
	case http.MethodPut:
		var body struct{ Provider, Secret string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Provider != "stripe" && body.Provider != "github" && body.Provider != "shopify" {
			failure(w, http.StatusBadRequest, "validation", "invalid_provider")
			return
		}
		a.checks[source.ID] = body.Provider
	case http.MethodDelete:
		delete(a.checks, source.ID)
		reply(w, http.StatusNoContent, nil)
		return
	}
	var provider any
	if value, ok := a.checks[source.ID]; ok {
		provider = value
	}
	reply(w, http.StatusOK, map[string]any{"provider": provider, "rejected": 0})
}

func (a *fakeAPI) destinationsRoute(w http.ResponseWriter, r *http.Request, source *fakeSource) {
	if r.Method != http.MethodPost {
		failure(w, http.StatusMethodNotAllowed, "method_not_allowed", "")
		return
	}
	a.next++
	destination := &fakeDestination{ID: fmt.Sprintf("dst%d", a.next), CreatedAt: 1700000000, RateLimit: 10, MaxConcurrency: 5, TimeoutMs: 10000, Retries: 6}
	if !applyDestination(w, r, destination) {
		return
	}
	if a.destinations[source.ID] == nil {
		a.destinations[source.ID] = map[string]*fakeDestination{}
	}
	a.destinations[source.ID][destination.ID] = destination
	a.secrets[source.ID+"/"+destination.ID] = "whsec_" + destination.ID
	reply(w, http.StatusCreated, destination)
}

func applyDestination(w http.ResponseWriter, r *http.Request, destination *fakeDestination) bool {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	url, ok := body["url"].(string)
	if !ok || !strings.HasPrefix(url, "https://") {
		failure(w, http.StatusBadRequest, "validation", "invalid_url")
		return false
	}
	destination.URL = url
	for key, target := range map[string]*int64{
		"rate_limit":      &destination.RateLimit,
		"max_concurrency": &destination.MaxConcurrency,
		"timeout_ms":      &destination.TimeoutMs,
		"retries":         &destination.Retries,
	} {
		if value, present := body[key].(float64); present {
			*target = int64(value)
		}
	}
	return true
}

func (a *fakeAPI) destinationRoute(w http.ResponseWriter, r *http.Request, source *fakeSource, id string, rest []string) {
	destination, ok := a.destinations[source.ID][id]
	if !ok {
		failure(w, http.StatusNotFound, "not_found", "destination")
		return
	}
	key := source.ID + "/" + id
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		reply(w, http.StatusOK, destination)
	case len(rest) == 0 && r.Method == http.MethodPut:
		if applyDestination(w, r, destination) {
			reply(w, http.StatusOK, destination)
		}
	case len(rest) == 0 && r.Method == http.MethodDelete:
		delete(a.destinations[source.ID], id)
		delete(a.filters, key)
		reply(w, http.StatusNoContent, nil)
	case rest[0] == "signing-secret":
		reply(w, http.StatusOK, map[string]any{"signing_secret": a.secrets[key], "previous_expires_at": nil})
	case rest[0] == "filter":
		a.filterRoute(w, r, key)
	default:
		failure(w, http.StatusNotFound, "not_found", "route")
	}
}

func (a *fakeAPI) filterRoute(w http.ResponseWriter, r *http.Request, key string) {
	switch r.Method {
	case http.MethodPut:
		var filter fakeFilter
		_ = json.NewDecoder(r.Body).Decode(&filter)
		if !strings.HasPrefix(filter.Field, "body:") && !strings.HasPrefix(filter.Field, "header:") || len(filter.Values) == 0 {
			failure(w, http.StatusBadRequest, "validation", "invalid_filter")
			return
		}
		a.filters[key] = &filter
	case http.MethodDelete:
		delete(a.filters, key)
		reply(w, http.StatusNoContent, nil)
		return
	}
	reply(w, http.StatusOK, map[string]any{"filter": a.filters[key]})
}

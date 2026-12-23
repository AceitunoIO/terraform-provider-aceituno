package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

func newServer(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return client.New(server.URL, "ace_test", "test")
}

func TestRequestsCarryTheKeyAndAUserAgent(t *testing.T) {
	var got http.Header
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"s1","name":"Stripe","created_at":10}`))
	})

	if _, err := c.GetSource(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}

	if got.Get("Authorization") != "Bearer ace_test" {
		t.Fatalf("authorization = %q", got.Get("Authorization"))
	}
	if got.Get("User-Agent") != "terraform-provider-aceituno/test" {
		t.Fatalf("user agent = %q", got.Get("User-Agent"))
	}
}

func TestCreateSourceSendsTheNameAndReadsTheSource(t *testing.T) {
	var method, path string
	var body map[string]string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"s1","name":"Stripe","created_at":10}`))
	})

	source, err := c.CreateSource(context.Background(), "Stripe")
	if err != nil {
		t.Fatal(err)
	}

	if method != http.MethodPost || path != "/v1/sources" || body["name"] != "Stripe" {
		t.Fatalf("sent %s %s %v", method, path, body)
	}
	if source.ID != "s1" || source.Name != "Stripe" || source.CreatedAt != 10 {
		t.Fatalf("source = %+v", source)
	}
}

func TestAnErrorBodyBecomesAnAPIError(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"conflict","reason":"source_name_already_exists"}`))
	})

	_, err := c.CreateSource(context.Background(), "Stripe")

	var apiErr *client.APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("not an APIError: %v", err)
	}
	if apiErr.Status != 409 || apiErr.Code != "conflict" || apiErr.Reason != "source_name_already_exists" {
		t.Fatalf("error = %+v", apiErr)
	}
}

func TestIsNotFoundRecognisesA404(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, err := c.GetSource(context.Background(), "gone")

	if !client.IsNotFound(err) {
		t.Fatalf("expected not found, got %v", err)
	}
	if client.IsNotFound(nil) {
		t.Fatal("nil is not a not found")
	}
}

func TestAnUnauthorizedAnswerSaysWhatToCheck(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","reason":"invalid_api_key"}`))
	})

	_, err := c.GetSource(context.Background(), "s1")

	if err == nil || err.Error() != "aceituno: 401 unauthorized: invalid_api_key" {
		t.Fatalf("error = %v", err)
	}
}

func TestUpdateSourceRenamesWithAPut(t *testing.T) {
	var method, path string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_, _ = w.Write([]byte(`{"id":"s1","name":"Stripe live","created_at":10}`))
	})

	source, err := c.UpdateSource(context.Background(), "s1", "Stripe live")
	if err != nil {
		t.Fatal(err)
	}

	if method != http.MethodPut || path != "/v1/sources/s1" || source.Name != "Stripe live" {
		t.Fatalf("sent %s %s, got %+v", method, path, source)
	}
}

func TestDeleteSourceAcceptsANoContentAnswer(t *testing.T) {
	var method string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		w.WriteHeader(http.StatusNoContent)
	})

	if err := c.DeleteSource(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete {
		t.Fatalf("method = %s", method)
	}
}

func TestDestinationCallsGoThroughTheSourcePath(t *testing.T) {
	var seen []string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"d1","url":"https://example.com/hook","created_at":5,"rate_limit":10,"max_concurrency":5,"timeout_ms":10000,"retries":6}`))
		case r.URL.Path == "/v1/sources/s1/destinations/d1/signing-secret":
			_, _ = w.Write([]byte(`{"signing_secret":"whsec_x","previous_expires_at":null}`))
		case r.URL.Path == "/v1/sources/s1/destinations/d1/filter" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"filter":{"field":"type","values":["a","b"]}}`))
		case r.URL.Path == "/v1/sources/s1/destinations/d1/filter":
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"id":"d1","url":"https://example.com/hook","created_at":5,"rate_limit":20,"max_concurrency":5,"timeout_ms":10000,"retries":6}`))
		}
	})
	ctx := context.Background()

	created, err := c.CreateDestination(ctx, "s1", client.DestinationInput{URL: "https://example.com/hook"})
	if err != nil || created.ID != "d1" || created.Retries != 6 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	rate := int64(20)
	updated, err := c.UpdateDestination(ctx, "s1", "d1", client.DestinationInput{URL: "https://example.com/hook", RateLimit: &rate})
	if err != nil || updated.RateLimit != 20 {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	secret, err := c.GetSigningSecret(ctx, "s1", "d1")
	if err != nil || secret != "whsec_x" {
		t.Fatalf("secret = %q, %v", secret, err)
	}
	filter, err := c.GetFilter(ctx, "s1", "d1")
	if err != nil || filter == nil || filter.Field != "type" || len(filter.Values) != 2 {
		t.Fatalf("filter = %+v, %v", filter, err)
	}
	if err := c.DeleteFilter(ctx, "s1", "d1"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"POST /v1/sources/s1/destinations",
		"PUT /v1/sources/s1/destinations/d1",
		"GET /v1/sources/s1/destinations/d1/signing-secret",
		"GET /v1/sources/s1/destinations/d1/filter",
		"DELETE /v1/sources/s1/destinations/d1/filter",
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("call %d = %q, want %q", i, seen[i], want[i])
		}
	}
}

func TestAFilterOfNullMeansNoFilter(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"filter":null}`))
	})

	filter, err := c.GetFilter(context.Background(), "s1", "d1")

	if err != nil || filter != nil {
		t.Fatalf("filter = %+v, %v", filter, err)
	}
}

func TestSignatureCheckReadsNullAsNone(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"provider":null,"rejected":0}`))
	})

	provider, err := c.GetSignatureCheck(context.Background(), "s1")

	if err != nil || provider != "" {
		t.Fatalf("provider = %q, %v", provider, err)
	}
}

func TestSetSignatureCheckSendsTheProviderAndTheSecret(t *testing.T) {
	var body map[string]string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"provider":"stripe","rejected":0}`))
	})

	if err := c.SetSignatureCheck(context.Background(), "s1", "stripe", "whsec_1"); err != nil {
		t.Fatal(err)
	}

	if body["provider"] != "stripe" || body["secret"] != "whsec_1" {
		t.Fatalf("body = %v", body)
	}
}

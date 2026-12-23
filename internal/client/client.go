package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultEndpoint = "https://api.aceituno.io"

type Client struct {
	endpoint  string
	apiKey    string
	userAgent string
	http      *http.Client
}

func New(endpoint, apiKey, version string) *Client {
	return &Client{
		endpoint:  strings.TrimRight(endpoint, "/"),
		apiKey:    apiKey,
		userAgent: "terraform-provider-aceituno/" + version,
		http:      &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) Endpoint() string {
	return c.endpoint
}

type APIError struct {
	Status int
	Code   string
	Reason string
}

func (e *APIError) Error() string {
	message := fmt.Sprintf("aceituno: %d", e.Status)
	if e.Code != "" {
		message += " " + e.Code
	}
	if e.Reason != "" {
		message += ": " + e.Reason
	}
	return message
}

func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

type Destination struct {
	ID             string `json:"id"`
	URL            string `json:"url"`
	CreatedAt      int64  `json:"created_at"`
	RateLimit      int64  `json:"rate_limit"`
	MaxConcurrency int64  `json:"max_concurrency"`
	TimeoutMs      int64  `json:"timeout_ms"`
	Retries        int64  `json:"retries"`
}

type DestinationInput struct {
	URL            string
	RateLimit      *int64
	MaxConcurrency *int64
	TimeoutMs      *int64
	Retries        *int64
}

type Filter struct {
	Field  string   `json:"field"`
	Values []string `json:"values"`
}

func (c *Client) CreateSource(ctx context.Context, name string) (*Source, error) {
	var source Source
	err := c.do(ctx, http.MethodPost, "/v1/sources", map[string]any{"name": name}, &source)
	return &source, err
}

func (c *Client) GetSource(ctx context.Context, id string) (*Source, error) {
	var source Source
	err := c.do(ctx, http.MethodGet, sourcePath(id), nil, &source)
	return &source, err
}

func (c *Client) UpdateSource(ctx context.Context, id, name string) (*Source, error) {
	var source Source
	err := c.do(ctx, http.MethodPut, sourcePath(id), map[string]any{"name": name}, &source)
	return &source, err
}

func (c *Client) DeleteSource(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, sourcePath(id), nil, nil)
}

func (c *Client) CreateDestination(ctx context.Context, sourceID string, input DestinationInput) (*Destination, error) {
	var destination Destination
	err := c.do(ctx, http.MethodPost, sourcePath(sourceID)+"/destinations", input.body(), &destination)
	return &destination, err
}

func (c *Client) GetDestination(ctx context.Context, sourceID, id string) (*Destination, error) {
	var destination Destination
	err := c.do(ctx, http.MethodGet, destinationPath(sourceID, id), nil, &destination)
	return &destination, err
}

func (c *Client) UpdateDestination(ctx context.Context, sourceID, id string, input DestinationInput) (*Destination, error) {
	var destination Destination
	err := c.do(ctx, http.MethodPut, destinationPath(sourceID, id), input.body(), &destination)
	return &destination, err
}

func (c *Client) DeleteDestination(ctx context.Context, sourceID, id string) error {
	return c.do(ctx, http.MethodDelete, destinationPath(sourceID, id), nil, nil)
}

func (c *Client) GetSigningSecret(ctx context.Context, sourceID, id string) (string, error) {
	var answer struct {
		SigningSecret string `json:"signing_secret"`
	}
	err := c.do(ctx, http.MethodGet, destinationPath(sourceID, id)+"/signing-secret", nil, &answer)
	return answer.SigningSecret, err
}

func (c *Client) GetFilter(ctx context.Context, sourceID, id string) (*Filter, error) {
	var answer struct {
		Filter *Filter `json:"filter"`
	}
	err := c.do(ctx, http.MethodGet, destinationPath(sourceID, id)+"/filter", nil, &answer)
	return answer.Filter, err
}

func (c *Client) SetFilter(ctx context.Context, sourceID, id string, filter Filter) error {
	return c.do(ctx, http.MethodPut, destinationPath(sourceID, id)+"/filter", filter, nil)
}

func (c *Client) DeleteFilter(ctx context.Context, sourceID, id string) error {
	return c.do(ctx, http.MethodDelete, destinationPath(sourceID, id)+"/filter", nil, nil)
}

func (c *Client) GetSignatureCheck(ctx context.Context, sourceID string) (string, error) {
	var answer struct {
		Provider *string `json:"provider"`
	}
	if err := c.do(ctx, http.MethodGet, sourcePath(sourceID)+"/signature-check", nil, &answer); err != nil {
		return "", err
	}
	if answer.Provider == nil {
		return "", nil
	}
	return *answer.Provider, nil
}

func (c *Client) SetSignatureCheck(ctx context.Context, sourceID, provider, secret string) error {
	return c.do(ctx, http.MethodPut, sourcePath(sourceID)+"/signature-check", map[string]any{"provider": provider, "secret": secret}, nil)
}

func (c *Client) DeleteSignatureCheck(ctx context.Context, sourceID string) error {
	return c.do(ctx, http.MethodDelete, sourcePath(sourceID)+"/signature-check", nil, nil)
}

func (i DestinationInput) body() map[string]any {
	body := map[string]any{"url": i.URL}
	for key, value := range map[string]*int64{
		"rate_limit":      i.RateLimit,
		"max_concurrency": i.MaxConcurrency,
		"timeout_ms":      i.TimeoutMs,
		"retries":         i.Retries,
	} {
		if value != nil {
			body[key] = *value
		}
	}
	return body
}

func sourcePath(id string) string {
	return "/v1/sources/" + url.PathEscape(id)
}

func destinationPath(sourceID, id string) string {
	return sourcePath(sourceID) + "/destinations/" + url.PathEscape(id)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("User-Agent", c.userAgent)
	request.Header.Set("Accept", "application/json")
	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}

	if response.StatusCode >= 300 {
		apiErr := &APIError{Status: response.StatusCode}
		var decoded struct {
			Error  string `json:"error"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(payload, &decoded) == nil {
			apiErr.Code, apiErr.Reason = decoded.Error, decoded.Reason
		}
		return apiErr
	}
	if out == nil || len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, out)
}

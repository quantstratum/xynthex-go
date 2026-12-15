// SPDX-License-Identifier: MIT

// Package rest implements a typed, context-aware HTTP client for the Xynthex
// read-only REST API (/api/v1/*) and public /auth/config discovery endpoint.
package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/quantstratum/xynthex-go/types"
)

const defaultHTTPTimeout = 15 * time.Second

// Client is a concurrency-safe Xynthex REST API client.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	userAgent  string
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL overrides the default Xynthex origin (https://xynthex.quantstratum.com).
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithToken sets the Ed25519 Bearer token used for authenticated /api/v1/* endpoints.
func WithToken(token string) Option {
	return func(c *Client) {
		c.token = token
	}
}

// WithHTTPClient provides a custom *http.Client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithUserAgent sets a custom User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *Client) {
		c.userAgent = ua
	}
}

// NewClient constructs a REST client with the provided options.
func NewClient(opts ...Option) *Client {
	c := &Client{
		baseURL: types.DefaultRESTBaseURL,
		httpClient: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		userAgent: "xynthex-go",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

type apiErrorBody struct {
	Reason string `json:"reason"`
}

func (c *Client) getJSON(ctx context.Context, path string, query url.Values, auth bool, out any) error {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return fmt.Errorf("create request %s: %w", path, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http get %s: %w", path, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var eb apiErrorBody
		_ = json.Unmarshal(body, &eb)
		return &types.APIError{
			StatusCode: resp.StatusCode,
			Reason:     eb.Reason,
			Body:       string(body),
		}
	}

	if out == nil {
		return nil
	}
	if rawPtr, ok := out.(*json.RawMessage); ok {
		cp := make([]byte, len(body))
		copy(cp, body)
		*rawPtr = cp
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response %s: %w", path, err)
	}
	return nil
}

// AuthConfig fetches the public endpoint discovery document (GET /auth/config).
func (c *Client) AuthConfig(ctx context.Context) (*AuthConfig, error) {
	var out AuthConfig
	if err := c.getJSON(ctx, "/auth/config", nil, false, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Status fetches public venue status (GET /api/v1/status).
func (c *Client) Status(ctx context.Context) (*StatusAnswer, error) {
	var out StatusAnswer
	if err := c.getJSON(ctx, "/api/v1/status", nil, false, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenAPI fetches the OpenAPI 3.1.0 specification document (GET /api/v1/openapi.json).
func (c *Client) OpenAPI(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.getJSON(ctx, "/api/v1/openapi.json", nil, false, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Run fetches the authenticated run metadata and economics (GET /api/v1/run).
func (c *Client) Run(ctx context.Context) (*RunAnswer, error) {
	var out RunAnswer
	if err := c.getJSON(ctx, "/api/v1/run", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Instruments lists instruments (GET /api/v1/instruments).
// Pass status as "", "active", or "all".
func (c *Client) Instruments(ctx context.Context, status string) (*InstrumentsAnswer, error) {
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	var out InstrumentsAnswer
	if err := c.getJSON(ctx, "/api/v1/instruments", q, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Instrument fetches a single instrument definition (GET /api/v1/instruments/{id}).
func (c *Client) Instrument(ctx context.Context, id uint32) (*InstrumentAnswer, error) {
	path := "/api/v1/instruments/" + strconv.FormatUint(uint64(id), 10)
	var out InstrumentAnswer
	if err := c.getJSON(ctx, path, nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Reference fetches the reference snapshot and settlements (GET /api/v1/reference).
func (c *Client) Reference(ctx context.Context) (*ReferenceAnswer, error) {
	var out ReferenceAnswer
	if err := c.getJSON(ctx, "/api/v1/reference", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Marks fetches all instrument mark prices (GET /api/v1/marks).
func (c *Client) Marks(ctx context.Context) (*MarksAnswer, error) {
	var out MarksAnswer
	if err := c.getJSON(ctx, "/api/v1/marks", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Funding fetches funding rate and predicted funding for an instrument (GET /api/v1/funding/{id}).
func (c *Client) Funding(ctx context.Context, id uint32) (*FundingAnswer, error) {
	path := "/api/v1/funding/" + strconv.FormatUint(uint64(id), 10)
	var out FundingAnswer
	if err := c.getJSON(ctx, path, nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Book fetches the L2 order book snapshot for an instrument (GET /api/v1/book/{id}).
func (c *Client) Book(ctx context.Context, id uint32) (*BookAnswer, error) {
	path := "/api/v1/book/" + strconv.FormatUint(uint64(id), 10)
	var out BookAnswer
	if err := c.getJSON(ctx, path, nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Trades fetches recent trades for an instrument (GET /api/v1/trades/{id}).
func (c *Client) Trades(ctx context.Context, id uint32, limit *uint32) (*TradesAnswer, error) {
	q := url.Values{}
	if limit != nil {
		q.Set("limit", strconv.FormatUint(uint64(*limit), 10))
	}
	path := "/api/v1/trades/" + strconv.FormatUint(uint64(id), 10)
	var out TradesAnswer
	if err := c.getJSON(ctx, path, q, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func encodeCandleQuery(query *CandleQuery) url.Values {
	q := url.Values{}
	if query == nil {
		return q
	}
	if query.TF != "" {
		q.Set("tf", query.TF)
	}
	if query.From != nil {
		q.Set("from", strconv.FormatUint(*query.From, 10))
	}
	if query.To != nil {
		q.Set("to", strconv.FormatUint(*query.To, 10))
	}
	if query.Limit != nil {
		q.Set("limit", strconv.FormatUint(uint64(*query.Limit), 10))
	}
	if query.Segment != "" {
		q.Set("segment", query.Segment)
	}
	return q
}

// Candles fetches OHLCV candles for an instrument key or symbol (GET /api/v1/candles/{key}).
func (c *Client) Candles(ctx context.Context, key string, query *CandleQuery) (*CandlesAnswer, error) {
	path := "/api/v1/candles/" + url.PathEscape(key)
	var out CandlesAnswer
	if err := c.getJSON(ctx, path, encodeCandleQuery(query), true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Index fetches underlying index candles (GET /api/v1/index).
func (c *Client) Index(ctx context.Context, query *CandleQuery) (*IndexAnswer, error) {
	var out IndexAnswer
	if err := c.getJSON(ctx, "/api/v1/index", encodeCandleQuery(query), true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Triggers fetches active trigger orders for the authenticated account (GET /api/v1/triggers).
func (c *Client) Triggers(ctx context.Context) (*TriggersAnswer, error) {
	var out TriggersAnswer
	if err := c.getJSON(ctx, "/api/v1/triggers", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Equity fetches the equity curve for the authenticated account (GET /api/v1/equity).
func (c *Client) Equity(ctx context.Context) (*EquityAnswer, error) {
	var out EquityAnswer
	if err := c.getJSON(ctx, "/api/v1/equity", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

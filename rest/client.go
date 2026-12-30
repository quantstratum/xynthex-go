// SPDX-License-Identifier: MIT

// Package rest implements a typed, context-aware HTTP client for the Xynthex
// REST API (/api/v1/*) covering market data, order entry, triggers, fills,
// session management, and the public /auth/config discovery endpoint.
package rest

import (
	"bytes"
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

type apiErrorReport struct {
	Text    string `json:"text,omitempty"`
	SubCode *int   `json:"subCode,omitempty"`
}

type apiErrorBody struct {
	Reason  string           `json:"reason"`
	Param   string           `json:"param,omitempty"`
	Detail  string           `json:"detail,omitempty"`
	Reports []apiErrorReport `json:"reports,omitempty"`
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, auth bool, reqBody any, out any) error {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	var bodyReader io.Reader
	if reqBody != nil {
		payload, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("encode request %s %s: %w", method, path, err)
		}
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return fmt.Errorf("create request %s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http %s %s: %w", strings.ToLower(method), path, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response %s %s: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var eb apiErrorBody
		_ = json.Unmarshal(body, &eb)
		apiErr := &types.APIError{
			StatusCode: resp.StatusCode,
			Reason:     eb.Reason,
			Param:      eb.Param,
			Detail:     eb.Detail,
			Body:       string(body),
		}
		if len(eb.Reports) > 0 {
			apiErr.Text = eb.Reports[0].Text
			apiErr.SubCode = eb.Reports[0].SubCode
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			apiErr.RetryAfter = parseRetryAfterSeconds(resp.Header.Get("Retry-After"))
		}
		return apiErr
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
		return fmt.Errorf("decode response %s %s: %w", method, path, err)
	}
	return nil
}

func (c *Client) getJSON(ctx context.Context, path string, query url.Values, auth bool, out any) error {
	return c.doJSON(ctx, http.MethodGet, path, query, auth, nil, out)
}

func parseRetryAfterSeconds(raw string) *int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return nil
		}
	}
	secs, err := strconv.Atoi(trimmed)
	if err != nil {
		return nil
	}
	return &secs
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

// Runs lists exchange runs with optional cursor pagination (GET /api/v1/runs).
func (c *Client) Runs(ctx context.Context, params *RunsParams) (*RunsAnswer, error) {
	q := url.Values{}
	if params != nil {
		if params.Before != nil {
			q.Set("before", strconv.FormatUint(*params.Before, 10))
		}
		if params.Limit != nil {
			q.Set("limit", strconv.FormatUint(uint64(*params.Limit), 10))
		}
	}
	var out RunsAnswer
	if err := c.getJSON(ctx, "/api/v1/runs", q, true, &out); err != nil {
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
	return c.MarksWithOptions(ctx, nil)
}

// MarksWithGreeks fetches all instrument mark prices with option Greeks included
// (GET /api/v1/marks?includeGreeks=true).
func (c *Client) MarksWithGreeks(ctx context.Context) (*MarksAnswer, error) {
	return c.MarksWithOptions(ctx, &MarksOptions{IncludeGreeks: true})
}

// MarksWithOptions fetches all instrument mark prices with optional query parameters
// (GET /api/v1/marks).
func (c *Client) MarksWithOptions(ctx context.Context, opts *MarksOptions) (*MarksAnswer, error) {
	q := url.Values{}
	if opts != nil && opts.IncludeGreeks {
		q.Set("includeGreeks", "true")
	}
	var out MarksAnswer
	if err := c.getJSON(ctx, "/api/v1/marks", q, true, &out); err != nil {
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
	return c.BookWithOptions(ctx, id, nil)
}

// BookWithOrders fetches the order book snapshot with each level's FIFO order queue
// (GET /api/v1/book/{id}?orders=true).
func (c *Client) BookWithOrders(ctx context.Context, id uint32) (*BookAnswer, error) {
	return c.BookWithOptions(ctx, id, &BookOptions{Orders: true})
}

// BookWithOptions fetches the order book snapshot for an instrument with optional
// query parameters (GET /api/v1/book/{id}).
func (c *Client) BookWithOptions(ctx context.Context, id uint32, opts *BookOptions) (*BookAnswer, error) {
	q := url.Values{}
	if opts != nil && opts.Orders {
		q.Set("orders", "true")
	}
	path := "/api/v1/book/" + strconv.FormatUint(uint64(id), 10)
	var out BookAnswer
	if err := c.getJSON(ctx, path, q, true, &out); err != nil {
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

// Orders lists open orders for the authenticated account (GET /api/v1/orders).
func (c *Client) Orders(ctx context.Context) (*OrdersAnswer, error) {
	var out OrdersAnswer
	if err := c.getJSON(ctx, "/api/v1/orders", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PlaceOrder submits a new order (POST /api/v1/orders, accepting HTTP 200 or 202).
func (c *Client) PlaceOrder(ctx context.Context, body NewOrderBody) (*OrderAnswer, error) {
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/orders", nil, true, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MassCancelOrders cancels open orders (and optionally triggers) matching query filters (DELETE /api/v1/orders).
func (c *Client) MassCancelOrders(ctx context.Context, query *MassCancelQuery) (*MassCancelAnswer, error) {
	q := url.Values{}
	if query != nil {
		if query.Instrument != nil {
			q.Set("instrument", strconv.FormatUint(uint64(*query.Instrument), 10))
		}
		if query.Side != "" {
			q.Set("side", query.Side)
		}
		if query.Triggers != nil {
			q.Set("triggers", strconv.FormatBool(*query.Triggers))
		}
	}
	var out MassCancelAnswer
	if err := c.doJSON(ctx, http.MethodDelete, "/api/v1/orders", q, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrderByID fetches an order and its reports by exchange orderId (GET /api/v1/orders/{orderId}).
func (c *Client) OrderByID(ctx context.Context, orderID uint64) (*OrderView, error) {
	path := "/api/v1/orders/" + strconv.FormatUint(orderID, 10)
	var out OrderView
	if err := c.getJSON(ctx, path, nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReplaceOrderByID replaces an open order by exchange orderId (PUT /api/v1/orders/{orderId}).
func (c *Client) ReplaceOrderByID(ctx context.Context, orderID uint64, body ReplaceBody) (*OrderAnswer, error) {
	path := "/api/v1/orders/" + strconv.FormatUint(orderID, 10)
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodPut, path, nil, true, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelOrderByID cancels an open order by exchange orderId (DELETE /api/v1/orders/{orderId}).
func (c *Client) CancelOrderByID(ctx context.Context, orderID uint64) (*OrderAnswer, error) {
	path := "/api/v1/orders/" + strconv.FormatUint(orderID, 10)
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrderByClientID fetches an order and its reports by client clOrdId (GET /api/v1/client-orders/{clOrdId}).
func (c *Client) OrderByClientID(ctx context.Context, clOrdID uint64) (*OrderView, error) {
	path := "/api/v1/client-orders/" + strconv.FormatUint(clOrdID, 10)
	var out OrderView
	if err := c.getJSON(ctx, path, nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReplaceOrderByClientID replaces an open order by client clOrdId (PUT /api/v1/client-orders/{clOrdId}).
func (c *Client) ReplaceOrderByClientID(ctx context.Context, clOrdID uint64, body ReplaceBody) (*OrderAnswer, error) {
	path := "/api/v1/client-orders/" + strconv.FormatUint(clOrdID, 10)
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodPut, path, nil, true, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelOrderByClientID cancels an open order by client clOrdId (DELETE /api/v1/client-orders/{clOrdId}).
func (c *Client) CancelOrderByClientID(ctx context.Context, clOrdID uint64) (*OrderAnswer, error) {
	path := "/api/v1/client-orders/" + strconv.FormatUint(clOrdID, 10)
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PlaceTrigger submits a conditional trigger order (POST /api/v1/triggers).
func (c *Client) PlaceTrigger(ctx context.Context, body PlaceTriggerBody) (*OrderAnswer, error) {
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/triggers", nil, true, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelTrigger cancels an open trigger order by client clOrdId (DELETE /api/v1/triggers/{clOrdId}).
func (c *Client) CancelTrigger(ctx context.Context, clOrdID uint64) (*OrderAnswer, error) {
	path := "/api/v1/triggers/" + strconv.FormatUint(clOrdID, 10)
	var out OrderAnswer
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Fills fetches account fill history (GET /api/v1/fills).
func (c *Client) Fills(ctx context.Context, query *FillsQuery) (*FillsAnswer, error) {
	q := url.Values{}
	if query != nil {
		if query.From != nil {
			q.Set("from", strconv.FormatUint(*query.From, 10))
		}
		if query.Limit != nil {
			q.Set("limit", strconv.FormatUint(uint64(*query.Limit), 10))
		}
		if query.ADL != nil {
			q.Set("adl", strconv.FormatBool(*query.ADL))
		}
		if query.RunID != "" {
			q.Set("runId", query.RunID)
		}
	}
	var out FillsAnswer
	if err := c.getJSON(ctx, "/api/v1/fills", q, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Account fetches the authenticated account summary, collateral totals, liquidation status,
// and settled expiry rows (GET /api/v1/account).
func (c *Client) Account(ctx context.Context) (*AccountAnswer, error) {
	var out AccountAnswer
	if err := c.getJSON(ctx, "/api/v1/account", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPositionMode fetches the authenticated account's position mode
// (GET /api/v1/account/position-mode).
func (c *Client) GetPositionMode(ctx context.Context) (*PositionModeBody, error) {
	var out PositionModeBody
	if err := c.getJSON(ctx, "/api/v1/account/position-mode", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetPositionMode updates the authenticated account's position mode to oneWay or hedge
// (PUT /api/v1/account/position-mode).
func (c *Client) SetPositionMode(ctx context.Context, mode types.PositionMode) (*PositionModeBody, error) {
	var out PositionModeBody
	body := PositionModeBody{Mode: mode}
	if err := c.doJSON(ctx, http.MethodPut, "/api/v1/account/position-mode", nil, true, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Positions lists open positions for the authenticated account with optional filters,
// pagination, and Greeks (GET /api/v1/positions).
func (c *Client) Positions(ctx context.Context, params *PositionsParams) (*PositionsAnswer, error) {
	q := url.Values{}
	if params != nil {
		if params.Instrument != nil {
			q.Set("instrument", strconv.FormatUint(uint64(*params.Instrument), 10))
		}
		if params.Underlying != "" {
			q.Set("underlying", params.Underlying)
		}
		if params.Kind != "" {
			q.Set("kind", params.Kind)
		}
		for _, id := range params.PositionIDs {
			if id != "" {
				q.Add("positionId", id)
			}
		}
		if params.IDs != "" {
			q.Set("ids", params.IDs)
		}
		if params.Limit != nil {
			q.Set("limit", strconv.FormatUint(uint64(*params.Limit), 10))
		}
		if params.Cursor != "" {
			q.Set("cursor", params.Cursor)
		}
		if params.IncludeGreeks != nil {
			q.Set("includeGreeks", strconv.FormatBool(*params.IncludeGreeks))
		}
	}
	var out PositionsAnswer
	if err := c.getJSON(ctx, "/api/v1/positions", q, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Position fetches a single open position by positionId with optional Greeks
// (GET /api/v1/positions/{positionId}).
func (c *Client) Position(ctx context.Context, positionID string, includeGreeks *bool) (*PositionAnswer, error) {
	q := url.Values{}
	if includeGreeks != nil {
		q.Set("includeGreeks", strconv.FormatBool(*includeGreeks))
	}
	path := "/api/v1/positions/" + url.PathEscape(positionID)
	var out PositionAnswer
	if err := c.getJSON(ctx, path, q, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Session fetches the active REST order-entry session (GET /api/v1/session).
func (c *Client) Session(ctx context.Context) (*SessionAnswer, error) {
	var out SessionAnswer
	if err := c.getJSON(ctx, "/api/v1/session", nil, true, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CloseSession closes the active REST order-entry session (DELETE /api/v1/session).
func (c *Client) CloseSession(ctx context.Context) (*SessionAnswer, error) {
	var out SessionAnswer
	if err := c.doJSON(ctx, http.MethodDelete, "/api/v1/session", nil, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

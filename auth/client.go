// SPDX-License-Identifier: MIT

// Package auth implements a concurrency-safe, context-aware HTTP client for
// the Xynthex account and API key management endpoints (/auth/*), plus a
// BootstrapGuest helper to provision a ready-to-trade temporary guest session.
package auth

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
	"sync"
	"time"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
)

const (
	defaultHTTPTimeout    = 15 * time.Second
	maxErrorBodySnippet   = 256
	maxResponseBodyBytes  = 10 << 20
	defaultBootstrapLabel = "client-bootstrap"
)

type authMode uint8

const (
	authNone authMode = iota
	authSessionOptional
	authSessionOnly
	authSessionOrAPIKey
)

// Client is a concurrency-safe HTTP client for the Xynthex /auth/* API.
//
// It supports both session-cookie authentication (in-memory xynthex_session
// captured from CreateGuest and refreshed on GatewayToken) and Bearer API key
// authentication (account-scoped key via WithAPIKey).
type Client struct {
	baseURL    string
	httpClient *http.Client
	userAgent  string

	mu            sync.RWMutex
	apiKey        string
	sessionCookie string
}

// Option configures a Client.
type Option func(*Client)

// WithAPIKey configures a Bearer API key (requiring the account scope for
// account management routes).
func WithAPIKey(token string) Option {
	return func(c *Client) {
		c.apiKey = token
	}
}

// WithSessionCookie seeds the in-memory xynthex_session cookie value.
func WithSessionCookie(cookie string) Option {
	return func(c *Client) {
		c.sessionCookie = cookie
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

// NewClient constructs an auth Client targeting baseURL. If baseURL is empty,
// types.DefaultRESTBaseURL (https://xynthex.quantstratum.com) is used.
func NewClient(baseURL string, opts ...Option) *Client {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = types.DefaultRESTBaseURL
	}
	c := &Client{
		baseURL: trimmed,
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

// String formats Client with API key and session cookie redacted.
func (c *Client) String() string {
	if c == nil {
		return "<nil>"
	}
	c.mu.RLock()
	hasKey := c.apiKey != ""
	hasSession := c.sessionCookie != ""
	c.mu.RUnlock()

	keyStr := ""
	if hasKey {
		keyStr = redactedValue
	}
	sessStr := ""
	if hasSession {
		sessStr = redactedValue
	}
	return fmt.Sprintf("auth.Client{baseURL:%q, apiKey:%q, sessionCookie:%q}", c.baseURL, keyStr, sessStr)
}

// GoString formats Client for %#v with API key and session cookie redacted.
func (c *Client) GoString() string {
	return c.String()
}

// BaseURL returns the normalized base URL configured on the client.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// HasSession reports whether the client currently holds an in-memory session cookie.
func (c *Client) HasSession() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sessionCookie != ""
}

// Close releases idle HTTP connections held by the underlying HTTP client.
func (c *Client) Close() error {
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
	return nil
}

type authErrorBody struct {
	Error string `json:"error"`
}

func (c *Client) doJSON(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	mode authMode,
	reqBody any,
	out any,
) (*http.Response, error) {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if reqBody != nil {
		payload, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("encode request %s %s: %w", method, path, err)
		}
		bodyReader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request %s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	c.mu.RLock()
	apiKey := c.apiKey
	sessionCookie := c.sessionCookie
	c.mu.RUnlock()

	switch mode {
	case authSessionOptional, authSessionOnly:
		if sessionCookie != "" {
			req.Header.Set("Cookie", SessionCookieName+"="+sessionCookie)
		}
	case authSessionOrAPIKey:
		if sessionCookie != "" {
			req.Header.Set("Cookie", SessionCookieName+"="+sessionCookie)
		}
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http %s %s: %w", strings.ToLower(method), path, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read response %s %s: %w", method, path, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAuthError(resp.StatusCode, resp.Header, body)
	}

	if out == nil {
		return resp, nil
	}
	if rawPtr, ok := out.(*json.RawMessage); ok {
		cp := make([]byte, len(body))
		copy(cp, body)
		*rawPtr = cp
		return resp, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("decode response %s %s: %w", method, path, err)
	}
	return resp, nil
}

func (c *Client) captureSessionCookie(resp *http.Response) {
	if resp == nil {
		return
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == SessionCookieName && cookie.Value != "" {
			c.mu.Lock()
			c.sessionCookie = cookie.Value
			c.mu.Unlock()
			return
		}
	}
}

func parseAuthError(statusCode int, headers http.Header, body []byte) *AuthError {
	authErr := &AuthError{
		StatusCode: statusCode,
		RetryAfter: parseRetryAfter(headers.Get("Retry-After")),
	}

	var eb authErrorBody
	if err := json.Unmarshal(body, &eb); err == nil && strings.TrimSpace(eb.Error) != "" {
		authErr.Message = eb.Error
		return authErr
	}

	snippet := strings.TrimSpace(string(body))
	if snippet == "" {
		statusText := http.StatusText(statusCode)
		if statusText == "" {
			statusText = "unexpected error"
		}
		authErr.Message = strings.ToLower(statusText)
		return authErr
	}
	if len(snippet) > maxErrorBodySnippet {
		snippet = snippet[:maxErrorBodySnippet] + "..."
	}
	authErr.Message = snippet
	return authErr
}

func parseRetryAfter(raw string) *int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if secs, err := strconv.Atoi(trimmed); err == nil && secs >= 0 {
		return &secs
	}
	if t, err := http.ParseTime(trimmed); err == nil {
		secs := int(time.Until(t).Seconds())
		if secs < 0 {
			secs = 0
		}
		return &secs
	}
	return nil
}

// Health checks service liveness (GET /auth/health).
func (c *Client) Health(ctx context.Context) (*Health, error) {
	var out Health
	if _, err := c.doJSON(ctx, http.MethodGet, "/auth/health", nil, authNone, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Config fetches public auth capabilities and gateway endpoints (GET /auth/config).
func (c *Client) Config(ctx context.Context) (*PublicConfig, error) {
	var out PublicConfig
	if _, err := c.doJSON(ctx, http.MethodGet, "/auth/config", nil, authNone, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenAPI fetches the OpenAPI 3.1 specification for /auth/* (GET /auth/openapi.json).
func (c *Client) OpenAPI(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	if _, err := c.doJSON(ctx, http.MethodGet, "/auth/openapi.json", nil, authNone, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateGuest creates a temporary 24-hour guest account and captures its
// xynthex_session cookie in memory (POST /auth/guest).
func (c *Client) CreateGuest(ctx context.Context) (*UserView, error) {
	var out UserView
	resp, err := c.doJSON(ctx, http.MethodPost, "/auth/guest", nil, authNone, nil, &out)
	if err != nil {
		return nil, err
	}
	c.captureSessionCookie(resp)
	return &out, nil
}

// Logout ends the active session and clears the in-memory session cookie
// (POST /auth/logout).
//
// WARNING: Logging out a temporary guest account permanently deletes the guest
// account and immediately revokes all API keys minted for it.
func (c *Client) Logout(ctx context.Context) (*LoggedOut, error) {
	var out LoggedOut
	if _, err := c.doJSON(ctx, http.MethodPost, "/auth/logout", nil, authSessionOptional, nil, &out); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.sessionCookie = ""
	c.mu.Unlock()
	return &out, nil
}

// Me returns the signed-in user and trading account (GET /auth/me).
// Accepts a session cookie or an account-scoped API key.
func (c *Client) Me(ctx context.Context) (*UserView, error) {
	var out UserView
	if _, err := c.doJSON(ctx, http.MethodGet, "/auth/me", nil, authSessionOrAPIKey, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateAccount updates the account's trading role and/or cancel-on-disconnect
// preference (PATCH /auth/account). Unset fields are kept unchanged.
// Accepts a session cookie or an account-scoped API key.
func (c *Client) UpdateAccount(ctx context.Context, body UpdateAccountBody) (*UserView, error) {
	var out UserView
	if _, err := c.doJSON(ctx, http.MethodPatch, "/auth/account", nil, authSessionOrAPIKey, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Deposit adds test cash and/or base (XYZ) quanta to the trading account
// (POST /auth/deposit). Validates bounds [0, MaxDepositQuanta] and requires at
// least one strictly positive amount before sending the request.
// Accepts a session cookie or an account-scoped API key.
func (c *Client) Deposit(ctx context.Context, body DepositBody) (*DepositAccepted, error) {
	if err := body.Validate(); err != nil {
		return nil, err
	}
	var out DepositAccepted
	if _, err := c.doJSON(ctx, http.MethodPost, "/auth/deposit", nil, authSessionOrAPIKey, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAPIKeys lists the user's API keys without secret tokens (GET /auth/api-keys).
// Accepts a session cookie or an account-scoped API key.
func (c *Client) ListAPIKeys(ctx context.Context) (*ApiKeyList, error) {
	var out ApiKeyList
	if _, err := c.doJSON(ctx, http.MethodGet, "/auth/api-keys", nil, authSessionOrAPIKey, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateAPIKey mints a new Ed25519 API key (POST /auth/api-keys).
// The returned Token is shown only in this response.
// Accepts a session cookie or an account-scoped API key.
func (c *Client) CreateAPIKey(ctx context.Context, body CreateApiKeyBody) (*CreatedApiKey, error) {
	var out CreatedApiKey
	if _, err := c.doJSON(ctx, http.MethodPost, "/auth/api-keys", nil, authSessionOrAPIKey, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RevokeAPIKey revokes an API key by its identifier (DELETE /auth/api-keys/{id}).
// Set allowSelf to true when revoking the same API key used to authenticate
// this request; otherwise the server returns 409 Conflict.
// Accepts a session cookie or an account-scoped API key.
func (c *Client) RevokeAPIKey(ctx context.Context, id string, allowSelf bool) (*Revoked, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrEmptyKeyID
	}
	var query url.Values
	if allowSelf {
		query = url.Values{"allow_self": {"true"}}
	}
	path := "/auth/api-keys/" + url.PathEscape(id)
	var out Revoked
	if _, err := c.doJSON(ctx, http.MethodDelete, path, query, authSessionOrAPIKey, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GatewayToken mints a short-lived (15 minute) Ed25519 bearer token for the
// active session (POST /auth/gateway-token). Session-only; API keys are not
// accepted on this route. Refreshes the in-memory session cookie when the
// server returns a new Set-Cookie header.
func (c *Client) GatewayToken(ctx context.Context) (*GatewayToken, error) {
	var out GatewayToken
	resp, err := c.doJSON(ctx, http.MethodPost, "/auth/gateway-token", nil, authSessionOnly, nil, &out)
	if err != nil {
		return nil, err
	}
	c.captureSessionCookie(resp)
	return &out, nil
}

// BootstrapGuestOptions configures BootstrapGuest.
type BootstrapGuestOptions struct {
	Role               *AccountRole
	CancelOnDisconnect *bool
	Cash               *int64
	Base               *int64
	Label              string
	Scopes             []KeyScope
	TTLDays            *uint64
	HTTPClient         *http.Client
}

// GuestSession holds the provisioned guest account, API key, auth client, and
// a preconfigured REST client ready for immediate trading or market data calls.
type GuestSession struct {
	Auth   *Client
	User   UserView
	APIKey CreatedApiKey
	REST   *rest.Client
}

// String formats GuestSession with secret tokens and session cookies redacted.
func (s GuestSession) String() string {
	return fmt.Sprintf("GuestSession{User:{ID:%q, AccountID:%d, SenderCompID:%q}, APIKey:%s}",
		s.User.ID, s.User.AccountID, s.User.SenderCompID, s.APIKey.String())
}

// GoString formats GuestSession for %#v with secret tokens redacted.
func (s GuestSession) GoString() string {
	return fmt.Sprintf("auth.GuestSession{Auth:%#v, User:%#v, APIKey:%#v}", s.Auth, s.User, s.APIKey)
}

// WSURL derives the WebSocket URL (/ws) from the provisioned APIKey endpoints
// (falling back to the auth client's base URL when api_origin is empty).
func (s *GuestSession) WSURL() string {
	origin := strings.TrimRight(strings.TrimSpace(s.APIKey.Endpoints.APIOrigin), "/")
	if origin == "" && s.Auth != nil {
		origin = s.Auth.baseURL
	}
	if strings.HasPrefix(origin, "https://") {
		return "wss://" + strings.TrimPrefix(origin, "https://") + "/ws"
	}
	if strings.HasPrefix(origin, "http://") {
		return "ws://" + strings.TrimPrefix(origin, "http://") + "/ws"
	}
	if origin == "" {
		return types.DefaultWSURL
	}
	return origin + "/ws"
}

// BootstrapGuest chains guest account creation, optional account preference
// updates, optional test-fund deposit, and API key creation into a single call.
//
// The returned GuestSession.Auth holds the active guest session cookie; call
// session.Auth.Logout(ctx) when finished to delete the temporary guest account
// and revoke its API key.
func BootstrapGuest(ctx context.Context, baseURL string, opts *BootstrapGuestOptions) (*GuestSession, error) {
	if opts != nil && (opts.Cash != nil || opts.Base != nil) {
		if err := (DepositBody{Cash: opts.Cash, Base: opts.Base}).Validate(); err != nil {
			return nil, fmt.Errorf("bootstrap guest: %w", err)
		}
	}

	var clientOpts []Option
	if opts != nil && opts.HTTPClient != nil {
		clientOpts = append(clientOpts, WithHTTPClient(opts.HTTPClient))
	}
	authClient := NewClient(baseURL, clientOpts...)

	user, err := authClient.CreateGuest(ctx)
	if err != nil {
		return nil, fmt.Errorf("bootstrap guest create: %w", err)
	}

	if opts != nil && (opts.Role != nil || opts.CancelOnDisconnect != nil) {
		user, err = authClient.UpdateAccount(ctx, UpdateAccountBody{
			Role:               opts.Role,
			CancelOnDisconnect: opts.CancelOnDisconnect,
		})
		if err != nil {
			return nil, fmt.Errorf("bootstrap guest update account: %w", err)
		}
	}

	if opts != nil && (opts.Cash != nil || opts.Base != nil) {
		if _, err := authClient.Deposit(ctx, DepositBody{
			Cash: opts.Cash,
			Base: opts.Base,
		}); err != nil {
			return nil, fmt.Errorf("bootstrap guest deposit: %w", err)
		}
	}

	label := defaultBootstrapLabel
	scopes := []KeyScope{ScopeTrade, ScopeAccount}
	var ttlDays *uint64
	if opts != nil {
		if opts.Label != "" {
			label = opts.Label
		}
		if len(opts.Scopes) > 0 {
			scopes = opts.Scopes
		}
		ttlDays = opts.TTLDays
	}

	apiKey, err := authClient.CreateAPIKey(ctx, CreateApiKeyBody{
		Label:   label,
		TTLDays: ttlDays,
		Scopes:  scopes,
	})
	if err != nil {
		return nil, fmt.Errorf("bootstrap guest create api key: %w", err)
	}

	restOrigin := strings.TrimRight(strings.TrimSpace(apiKey.Endpoints.APIOrigin), "/")
	if restOrigin == "" {
		restOrigin = authClient.baseURL
	}
	restOpts := []rest.Option{
		rest.WithBaseURL(restOrigin),
		rest.WithToken(apiKey.Token),
	}
	if opts != nil && opts.HTTPClient != nil {
		restOpts = append(restOpts, rest.WithHTTPClient(opts.HTTPClient))
	}
	restClient := rest.NewClient(restOpts...)

	return &GuestSession{
		Auth:   authClient,
		User:   *user,
		APIKey: *apiKey,
		REST:   restClient,
	}, nil
}

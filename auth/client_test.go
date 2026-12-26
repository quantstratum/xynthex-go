// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func ptr[T any](v T) *T {
	return &v
}

func TestPublicEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/auth/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/auth/config":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"googleEnabled": true,
				"guestEnabled": true,
				"apiOrigin": "https://xynthex.quantstratum.com",
				"fixEndpoint": "xynthex.quantstratum.com:9878",
				"sbeOeEndpoint": "xynthex.quantstratum.com:9879",
				"sbeMdEndpoint": "xynthex.quantstratum.com:9880"
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/auth/openapi.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"openapi":"3.1.0","info":{"title":"Xynthex account API","version":"1.2.60"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	defer func() { _ = c.Close() }()
	ctx := context.Background()

	health, err := c.Health(ctx)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Status != "ok" {
		t.Fatalf("Health.Status = %q, want ok", health.Status)
	}

	cfg, err := c.Config(ctx)
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	if !cfg.GoogleEnabled || !cfg.GuestEnabled || cfg.FIXEndpoint != "xynthex.quantstratum.com:9878" {
		t.Fatalf("unexpected PublicConfig: %+v", cfg)
	}

	raw, err := c.OpenAPI(ctx)
	if err != nil {
		t.Fatalf("OpenAPI: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal openapi: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi version = %v, want 3.1.0", doc["openapi"])
	}
}

func TestGuestSessionCookieLifecycleAndGatewayToken(t *testing.T) {
	var seenCookies []string
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookieHeader := r.Header.Get("Cookie")
		mu.Lock()
		seenCookies = append(seenCookies, r.URL.Path+":"+cookieHeader)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/guest":
			http.SetCookie(w, &http.Cookie{
				Name:     SessionCookieName,
				Value:    "sess-initial-123",
				Path:     "/",
				HttpOnly: true,
			})
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{
				"id": "usr-guest-1",
				"accountId": 100042,
				"senderCompId": "ACC100042",
				"kind": "guest",
				"email": null,
				"displayName": "Guest 100042",
				"role": "retail",
				"cancelOnDisconnect": true,
				"isAdmin": false,
				"expiresAt": 1900000000
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/auth/me":
			if cookieHeader != "xynthex_session=sess-initial-123" && cookieHeader != "xynthex_session=sess-refreshed-456" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"not signed in"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": "usr-guest-1",
				"accountId": 100042,
				"senderCompId": "ACC100042",
				"kind": "guest",
				"email": null,
				"displayName": "Guest 100042",
				"role": "retail",
				"cancelOnDisconnect": true,
				"isAdmin": false,
				"expiresAt": 1900000000
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/auth/gateway-token":
			if r.Header.Get("Authorization") != "" {
				t.Errorf("gateway-token must be session-only, got Authorization header")
			}
			if cookieHeader != "xynthex_session=sess-initial-123" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"not signed in"}`))
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     SessionCookieName,
				Value:    "sess-refreshed-456",
				Path:     "/",
				HttpOnly: true,
			})
			_, _ = w.Write([]byte(`{
				"token": "gw-secret-token-xyz",
				"accountId": 100042,
				"senderCompId": "ACC100042",
				"expiresAt": 1900000900
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/auth/logout":
			if cookieHeader != "xynthex_session=sess-refreshed-456" {
				t.Errorf("logout expected refreshed cookie, got %q", cookieHeader)
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Seed an API key too to verify GatewayToken does NOT send Authorization.
	c := NewClient(srv.URL, WithAPIKey("should-not-be-sent-on-gateway-token"))
	ctx := context.Background()

	if c.HasSession() {
		t.Fatal("expected HasSession=false initially")
	}

	user, err := c.CreateGuest(ctx)
	if err != nil {
		t.Fatalf("CreateGuest: %v", err)
	}
	if user.AccountID != 100042 || user.SenderCompID != "ACC100042" || user.Kind != UserKindGuest || user.Email != nil || user.ExpiresAt == nil || *user.ExpiresAt != 1900000000 {
		t.Fatalf("unexpected guest UserView: %+v", user)
	}
	if !c.HasSession() {
		t.Fatal("expected HasSession=true after CreateGuest")
	}

	me, err := c.Me(ctx)
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if me.ID != "usr-guest-1" {
		t.Fatalf("Me.ID = %q, want usr-guest-1", me.ID)
	}

	gw, err := c.GatewayToken(ctx)
	if err != nil {
		t.Fatalf("GatewayToken: %v", err)
	}
	if gw.Token != "gw-secret-token-xyz" || gw.AccountID != 100042 || gw.ExpiresAt != 1900000900 {
		t.Fatalf("unexpected GatewayToken fields: account=%d exp=%d", gw.AccountID, gw.ExpiresAt)
	}

	// Next Me call should send the refreshed cookie.
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me after refresh: %v", err)
	}

	loggedOut, err := c.Logout(ctx)
	if err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if !loggedOut.OK {
		t.Fatal("expected LoggedOut.OK=true")
	}
	if c.HasSession() {
		t.Fatal("expected HasSession=false after Logout")
	}

	// Verify refreshed cookie was actually used on the second /auth/me call.
	mu.Lock()
	defer mu.Unlock()
	foundRefreshed := false
	for _, entry := range seenCookies {
		if entry == "/auth/me:xynthex_session=sess-refreshed-456" {
			foundRefreshed = true
		}
	}
	if !foundRefreshed {
		t.Fatalf("expected refreshed cookie on /auth/me, saw %v", seenCookies)
	}
}

func TestAccountMutationsAndAPIKeysWireFidelity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer acc-key-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"not signed in"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/auth/account":
			if ct := r.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("PATCH /auth/account Content-Type = %q", ct)
			}
			raw, _ := io.ReadAll(r.Body)
			var bodyMap map[string]any
			if err := json.Unmarshal(raw, &bodyMap); err != nil {
				t.Fatalf("unmarshal PATCH body: %v", err)
			}
			// Must only contain snake_case cancel_on_disconnect (role omitted).
			if _, hasRole := bodyMap["role"]; hasRole {
				t.Errorf("expected role to be omitted, got %s", raw)
			}
			if bodyMap["cancel_on_disconnect"] != false {
				t.Errorf("expected cancel_on_disconnect=false, got %s", raw)
			}
			_, _ = w.Write([]byte(`{
				"id": "usr-1",
				"accountId": 7,
				"senderCompId": "ACC7",
				"kind": "google",
				"email": "trader@example.com",
				"displayName": "Trader",
				"role": "market_maker",
				"cancelOnDisconnect": false,
				"isAdmin": false,
				"expiresAt": null
			}`))

		case r.Method == http.MethodPost && r.URL.Path == "/auth/deposit":
			raw, _ := io.ReadAll(r.Body)
			var bodyMap map[string]any
			if err := json.Unmarshal(raw, &bodyMap); err != nil {
				t.Fatalf("unmarshal deposit body: %v", err)
			}
			if _, hasBase := bodyMap["base"]; hasBase {
				t.Errorf("expected base to be omitted, got %s", raw)
			}
			_, _ = w.Write([]byte(`{
				"accepted": true,
				"accountId": 7,
				"cash": 5000000000,
				"base": 0
			}`))

		case r.Method == http.MethodGet && r.URL.Path == "/auth/api-keys":
			_, _ = w.Write([]byte(`{
				"keys": [
					{
						"id": "k-legacy",
						"user_id": "usr-1",
						"label": "legacy-bot",
						"prefix": "xyn_",
						"suffix": "abcd",
						"role": "retail",
						"expires_at": 1900000000,
						"revoked_at": null,
						"created_at": 1800000000
					},
					{
						"id": "k-modern",
						"user_id": "usr-1",
						"label": "mm-bot",
						"prefix": "xyn_",
						"suffix": "wxyz",
						"role": "market_maker",
						"scopes": ["trade", "account"],
						"expires_at": 1900000000,
						"revoked_at": 1850000000,
						"created_at": 1800000000
					}
				]
			}`))

		case r.Method == http.MethodPost && r.URL.Path == "/auth/api-keys":
			raw, _ := io.ReadAll(r.Body)
			var bodyMap map[string]json.RawMessage
			if err := json.Unmarshal(raw, &bodyMap); err != nil {
				t.Fatalf("unmarshal create key body: %v", err)
			}
			if string(bodyMap["label"]) != `"bot-1"` || string(bodyMap["ttl_days"]) != "400" {
				t.Errorf("unexpected create key body: %s", raw)
			}
			if _, hasRole := bodyMap["role"]; hasRole {
				t.Errorf("expected role omitted, got %s", raw)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{
				"key": {
					"id": "k-new",
					"user_id": "usr-1",
					"label": "bot-1",
					"prefix": "xyn_",
					"suffix": "9999",
					"role": "market_maker",
					"scopes": ["trade"],
					"expires_at": 1910000000,
					"revoked_at": null,
					"created_at": 1800000000
				},
				"token": "ed25519-super-secret-token",
				"senderCompId": "ACC7",
				"endpoints": {
					"api_origin": "https://xynthex.quantstratum.com",
					"fix_endpoint": "xynthex.quantstratum.com:9878",
					"sbe_oe_endpoint": "xynthex.quantstratum.com:9879",
					"sbe_md_endpoint": "xynthex.quantstratum.com:9880"
				},
				"capped": true
			}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/auth/api-keys/k-self":
			if r.URL.Query().Get("allow_self") != "true" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"this request is authenticated with that key; pass allow_self=true to revoke it"}`))
				return
			}
			_, _ = w.Write([]byte(`{"revoked":true}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, WithAPIKey("acc-key-token"))
	ctx := context.Background()

	updated, err := c.UpdateAccount(ctx, UpdateAccountBody{
		CancelOnDisconnect: ptr(false),
	})
	if err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}
	if updated.CancelOnDisconnect || updated.Role != RoleMarketMaker || updated.Email == nil || *updated.Email != "trader@example.com" {
		t.Fatalf("unexpected updated UserView: %+v", updated)
	}

	dep, err := c.Deposit(ctx, DepositBody{Cash: ptr(int64(5_000_000_000))})
	if err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	if !dep.Accepted || dep.AccountID != 7 || dep.Cash != 5_000_000_000 || dep.Base != 0 {
		t.Fatalf("unexpected DepositAccepted: %+v", dep)
	}

	list, err := c.ListAPIKeys(ctx)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(list.Keys) != 2 {
		t.Fatalf("len(Keys) = %d, want 2", len(list.Keys))
	}
	// Legacy key omitted scopes -> defaults to ["trade"].
	if len(list.Keys[0].Scopes) != 1 || list.Keys[0].Scopes[0] != ScopeTrade {
		t.Fatalf("legacy key scopes = %v, want [trade]", list.Keys[0].Scopes)
	}
	if list.Keys[1].RevokedAt == nil || *list.Keys[1].RevokedAt != 1850000000 {
		t.Fatalf("modern key revoked_at = %v, want 1850000000", list.Keys[1].RevokedAt)
	}

	created, err := c.CreateAPIKey(ctx, CreateApiKeyBody{
		Label:   "bot-1",
		TTLDays: ptr(uint64(400)),
		Scopes:  []KeyScope{ScopeTrade},
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if !created.Capped || created.Token != "ed25519-super-secret-token" || created.Endpoints.FIXEndpoint != "xynthex.quantstratum.com:9878" {
		t.Fatalf("unexpected CreatedApiKey: capped=%v endpoints=%+v", created.Capped, created.Endpoints)
	}

	// Self-revoke without allowSelf -> 409 Conflict.
	_, err = c.RevokeAPIKey(ctx, "k-self", false)
	var authErr *AuthError
	if !errors.As(err, &authErr) || authErr.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 AuthError, got %v", err)
	}

	// Self-revoke with allowSelf=true -> 200 OK.
	rev, err := c.RevokeAPIKey(ctx, "k-self", true)
	if err != nil {
		t.Fatalf("RevokeAPIKey(allowSelf=true): %v", err)
	}
	if !rev.Revoked {
		t.Fatal("expected Revoked=true")
	}

	// Empty key ID rejected client-side.
	if _, err := c.RevokeAPIKey(ctx, "  ", false); !errors.Is(err, ErrEmptyKeyID) {
		t.Fatalf("expected ErrEmptyKeyID, got %v", err)
	}
}

func TestDepositBoundsValidation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"accepted":true,"accountId":1,"cash":1000000000000000,"base":1000000000000000}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, WithSessionCookie("s"))
	ctx := context.Background()

	invalid := []DepositBody{
		{},
		{Cash: ptr(int64(0))},
		{Base: ptr(int64(0))},
		{Cash: ptr(int64(0)), Base: ptr(int64(0))},
		{Cash: ptr(int64(-1))},
		{Base: ptr(int64(-5)), Cash: ptr(int64(10))},
		{Cash: ptr(MaxDepositQuanta + 1)},
		{Base: ptr(MaxDepositQuanta + 1)},
	}
	for i, body := range invalid {
		_, err := c.Deposit(ctx, body)
		if !errors.Is(err, ErrInvalidDeposit) {
			t.Errorf("case %d: expected ErrInvalidDeposit, got %v", i, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls for invalid deposits, got %d", calls.Load())
	}

	// MaxDepositQuanta boundary should succeed.
	res, err := c.Deposit(ctx, DepositBody{
		Cash: ptr(MaxDepositQuanta),
		Base: ptr(MaxDepositQuanta),
	})
	if err != nil {
		t.Fatalf("Deposit at MaxDepositQuanta: %v", err)
	}
	if !res.Accepted || calls.Load() != 1 {
		t.Fatalf("expected accepted deposit with 1 HTTP call, got %+v calls=%d", res, calls.Load())
	}
}

func TestErrorHandling403_429_NonJSON5xx(t *testing.T) {
	longHTML := "<html><head><title>502 Bad Gateway</title></head><body>" + strings.Repeat("nginx-deploy-proxy ", 30) + "</body></html>"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/me":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"api key lacks the account scope"}`))
		case "/auth/api-keys":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "42")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
		case "/auth/health":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(longHTML))
		case "/auth/config":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/auth/logout":
			w.Header().Set("Retry-After", time.Now().UTC().Add(10*time.Second).Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, WithAPIKey("trade-only-key"))
	ctx := context.Background()

	// 403 Forbidden
	_, err := c.Me(ctx)
	var authErr *AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("403 expected *AuthError, got %T: %v", err, err)
	}
	if authErr.StatusCode != http.StatusForbidden || authErr.Message != "api key lacks the account scope" || authErr.RetryAfter != nil {
		t.Fatalf("unexpected 403 AuthError: %+v", authErr)
	}

	// 429 with numeric Retry-After
	_, err = c.ListAPIKeys(ctx)
	if !errors.As(err, &authErr) {
		t.Fatalf("429 expected *AuthError, got %v", err)
	}
	if authErr.StatusCode != http.StatusTooManyRequests || authErr.RetryAfter == nil || *authErr.RetryAfter != 42 {
		t.Fatalf("unexpected 429 AuthError: %+v", authErr)
	}
	if !strings.Contains(authErr.Error(), "retry after 42s") {
		t.Fatalf("expected retry after in error string, got %q", authErr.Error())
	}

	// 429 with HTTP-date Retry-After
	_, err = c.Logout(ctx)
	if !errors.As(err, &authErr) || authErr.RetryAfter == nil || *authErr.RetryAfter < 0 || *authErr.RetryAfter > 15 {
		t.Fatalf("unexpected HTTP-date 429 AuthError: %+v", authErr)
	}

	// Non-JSON 502 HTML bounded snippet
	_, err = c.Health(ctx)
	if !errors.As(err, &authErr) {
		t.Fatalf("502 expected *AuthError, got %v", err)
	}
	if authErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("502 StatusCode = %d", authErr.StatusCode)
	}
	if len(authErr.Message) > maxErrorBodySnippet+3 || !strings.HasSuffix(authErr.Message, "...") {
		t.Fatalf("expected bounded snippet ending with ..., got len=%d msg=%q", len(authErr.Message), authErr.Message)
	}

	// Empty 503 falls back to status text
	_, err = c.Config(ctx)
	if !errors.As(err, &authErr) {
		t.Fatalf("503 expected *AuthError, got %v", err)
	}
	if authErr.StatusCode != http.StatusServiceUnavailable || authErr.Message != "service unavailable" {
		t.Fatalf("unexpected 503 AuthError: %+v", authErr)
	}
}

func TestSecretRedaction(t *testing.T) {
	const (
		secretKey    = "ed25519-secret-api-key-DO-NOT-LEAK"
		secretGW     = "ed25519-secret-gw-token-DO-NOT-LEAK"
		secretCookie = "xynthex-session-cookie-DO-NOT-LEAK"
	)

	created := CreatedApiKey{
		Key: ApiKeyRecord{
			ID:     "k-1",
			Label:  "bot",
			Role:   RoleRetail,
			Scopes: []KeyScope{ScopeTrade},
		},
		Token:        secretKey,
		SenderCompID: "ACC1",
		Capped:       false,
	}
	gw := GatewayToken{
		Token:        secretGW,
		AccountID:    1,
		SenderCompID: "ACC1",
		ExpiresAt:    1900000000,
	}
	client := NewClient("https://xynthex.quantstratum.com", WithAPIKey(secretKey), WithSessionCookie(secretCookie))
	sess := GuestSession{
		Auth:   client,
		User:   UserView{ID: "u-1", AccountID: 1, SenderCompID: "ACC1"},
		APIKey: created,
	}

	formats := []string{"%s", "%v", "%+v", "%#v"}
	for _, f := range formats {
		for _, out := range []string{
			fmt.Sprintf(f, created),
			fmt.Sprintf(f, &created),
			fmt.Sprintf(f, gw),
			fmt.Sprintf(f, &gw),
			fmt.Sprintf(f, client),
			fmt.Sprintf(f, sess),
			fmt.Sprintf(f, &sess),
		} {
			if strings.Contains(out, secretKey) || strings.Contains(out, secretGW) || strings.Contains(out, secretCookie) {
				t.Fatalf("secret leaked under format %q: %s", f, out)
			}
		}
	}
}

func TestBootstrapGuestFullAndDefault(t *testing.T) {
	var steps []string
	var mu sync.Mutex
	record := func(step string) {
		mu.Lock()
		steps = append(steps, step)
		mu.Unlock()
	}

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/guest":
			record("guest")
			http.SetCookie(w, &http.Cookie{Name: SessionCookieName, Value: "boot-sess-1", Path: "/"})
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{
				"id":"u-boot","accountId":200,"senderCompId":"ACC200","kind":"guest",
				"email":null,"displayName":"Guest","role":"retail","cancelOnDisconnect":true,
				"isAdmin":false,"expiresAt":1900000000
			}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/auth/account":
			record("account")
			if r.Header.Get("Cookie") != "xynthex_session=boot-sess-1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{
				"id":"u-boot","accountId":200,"senderCompId":"ACC200","kind":"guest",
				"email":null,"displayName":"Guest","role":"market_maker","cancelOnDisconnect":false,
				"isAdmin":false,"expiresAt":1900000000
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/auth/deposit":
			record("deposit")
			_, _ = w.Write([]byte(`{"accepted":true,"accountId":200,"cash":1000000,"base":500}`))
		case r.Method == http.MethodPost && r.URL.Path == "/auth/api-keys":
			record("api-keys")
			var req CreateApiKeyBody
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode create api key: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{
				"key":{"id":"k-boot","user_id":"u-boot","label":%q,"prefix":"xyn_","suffix":"1234",
				"role":"market_maker","scopes":["trade","account"],"expires_at":1900000000,"revoked_at":null,"created_at":1800000000},
				"token":"boot-bearer-token",
				"senderCompId":"ACC200",
				"endpoints":{"api_origin":%q,"fix_endpoint":"h:9878","sbe_oe_endpoint":"h:9879","sbe_md_endpoint":"h:9880"},
				"capped":true
			}`, req.Label, srvURL)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/run":
			record("rest-run")
			if r.Header.Get("Authorization") != "Bearer boot-bearer-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"reason":"NotAuthorized"}`))
				return
			}
			_, _ = w.Write([]byte(`{"runId":"r1","cashDecimals":6,"xyzQuantum":"0.0001"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/auth/logout":
			record("logout")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	ctx := context.Background()

	// Invalid deposit fails fast before any HTTP call.
	if _, err := BootstrapGuest(ctx, srv.URL, &BootstrapGuestOptions{Cash: ptr(int64(-1))}); !errors.Is(err, ErrInvalidDeposit) {
		t.Fatalf("expected ErrInvalidDeposit, got %v", err)
	}
	if len(steps) != 0 {
		t.Fatalf("expected no HTTP calls on invalid bootstrap deposit, got %v", steps)
	}

	// Full bootstrap flow.
	sess, err := BootstrapGuest(ctx, srv.URL, &BootstrapGuestOptions{
		Role:               ptr(RoleMarketMaker),
		CancelOnDisconnect: ptr(false),
		Cash:               ptr(int64(1_000_000)),
		Base:               ptr(int64(500)),
		Label:              "my-bot",
	})
	if err != nil {
		t.Fatalf("BootstrapGuest: %v", err)
	}
	if sess.User.Role != RoleMarketMaker || sess.User.CancelOnDisconnect {
		t.Fatalf("unexpected bootstrapped User: %+v", sess.User)
	}
	if sess.APIKey.Key.Label != "my-bot" || !sess.APIKey.Capped {
		t.Fatalf("unexpected bootstrapped APIKey: %+v", sess.APIKey.Key)
	}
	if !strings.HasPrefix(sess.WSURL(), "ws://") || !strings.HasSuffix(sess.WSURL(), "/ws") {
		t.Fatalf("unexpected WSURL: %q", sess.WSURL())
	}

	// Verify the provisioned REST client works with the new API key.
	if _, err := sess.REST.Run(ctx); err != nil {
		t.Fatalf("sess.REST.Run: %v", err)
	}
	if _, err := sess.Auth.Logout(ctx); err != nil {
		t.Fatalf("sess.Auth.Logout: %v", err)
	}

	want := []string{"guest", "account", "deposit", "api-keys", "rest-run", "logout"}
	if strings.Join(steps, ",") != strings.Join(want, ",") {
		t.Fatalf("bootstrap steps = %v, want %v", steps, want)
	}

	// Minimal bootstrap (nil options): skips account and deposit.
	steps = nil
	sess2, err := BootstrapGuest(ctx, srv.URL, nil)
	if err != nil {
		t.Fatalf("BootstrapGuest(nil): %v", err)
	}
	if sess2.APIKey.Key.Label != defaultBootstrapLabel {
		t.Fatalf("default label = %q, want %q", sess2.APIKey.Key.Label, defaultBootstrapLabel)
	}
	if strings.Join(steps, ",") != "guest,api-keys" {
		t.Fatalf("minimal bootstrap steps = %v, want [guest api-keys]", steps)
	}
}

func TestClientConcurrentCookieAccess(t *testing.T) {
	var seq atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/gateway-token":
			n := seq.Add(1)
			http.SetCookie(w, &http.Cookie{Name: SessionCookieName, Value: fmt.Sprintf("sess-%d", n)})
			_, _ = w.Write([]byte(`{"token":"gw","accountId":1,"senderCompId":"ACC1","expiresAt":1900000000}`))
		case "/auth/me":
			_, _ = w.Write([]byte(`{"id":"u","accountId":1,"senderCompId":"ACC1","kind":"guest","email":null,"displayName":null,"role":"retail","cancelOnDisconnect":true,"isAdmin":false,"expiresAt":1900000000}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, WithSessionCookie("sess-0"))
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if (id+j)%2 == 0 {
					if _, err := c.GatewayToken(ctx); err != nil {
						t.Errorf("GatewayToken: %v", err)
					}
				} else {
					if _, err := c.Me(ctx); err != nil {
						t.Errorf("Me: %v", err)
					}
				}
				_ = c.HasSession()
				_ = c.String()
			}
		}(i)
	}
	wg.Wait()
}

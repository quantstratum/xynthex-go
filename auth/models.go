// SPDX-License-Identifier: MIT

package auth

import (
	"encoding/json"
	"errors"
	"fmt"
)

const (
	// MaxDepositQuanta is the maximum cash or base quanta allowed per deposit (10^15).
	MaxDepositQuanta int64 = 1_000_000_000_000_000

	// SessionCookieName is the HttpOnly session cookie issued by /auth/guest
	// and refreshed by /auth/gateway-token.
	SessionCookieName = "xynthex_session"

	redactedValue = "[REDACTED]"
)

var (
	// ErrInvalidDeposit is returned when a DepositBody fails client-side bounds validation.
	ErrInvalidDeposit = errors.New("invalid deposit")

	// ErrEmptyKeyID is returned when RevokeAPIKey is called with an empty key identifier.
	ErrEmptyKeyID = errors.New("api key id must not be empty")
)

// AccountRole represents the trading role of an account or API key.
type AccountRole string

const (
	RoleRetail      AccountRole = "retail"
	RoleMarketMaker AccountRole = "market_maker"
	RoleAdmin       AccountRole = "admin"
)

// KeyScope represents an authorization scope on an API key.
type KeyScope string

const (
	ScopeTrade   KeyScope = "trade"
	ScopeAccount KeyScope = "account"
)

// UserKind represents the kind of user account.
type UserKind string

const (
	UserKindGoogle UserKind = "google"
	UserKindGuest  UserKind = "guest"
)

// Health is returned by GET /auth/health.
type Health struct {
	Status string `json:"status"`
}

// PublicConfig is returned by GET /auth/config (camelCase wire format).
type PublicConfig struct {
	GoogleEnabled bool   `json:"googleEnabled"`
	GuestEnabled  bool   `json:"guestEnabled"`
	APIOrigin     string `json:"apiOrigin"`
	FIXEndpoint   string `json:"fixEndpoint"`
	SBEOEEndpoint string `json:"sbeOeEndpoint"`
	SBEMDEndpoint string `json:"sbeMdEndpoint"`
}

// PublicEndpoints describes the public trading gateway endpoints inside
// CreatedApiKey (snake_case wire format).
type PublicEndpoints struct {
	APIOrigin     string `json:"api_origin"`
	FIXEndpoint   string `json:"fix_endpoint"`
	SBEOEEndpoint string `json:"sbe_oe_endpoint"`
	SBEMDEndpoint string `json:"sbe_md_endpoint"`
}

// UserView is returned by POST /auth/guest, GET /auth/me, and PATCH /auth/account
// (camelCase wire format).
type UserView struct {
	ID                 string      `json:"id"`
	AccountID          uint32      `json:"accountId"`
	SenderCompID       string      `json:"senderCompId"`
	Kind               UserKind    `json:"kind"`
	Email              *string     `json:"email"`
	DisplayName        *string     `json:"displayName"`
	Role               AccountRole `json:"role"`
	CancelOnDisconnect bool        `json:"cancelOnDisconnect"`
	IsAdmin            bool        `json:"isAdmin"`
	ExpiresAt          *uint64     `json:"expiresAt"`
}

// ApiKeyRecord describes a stored API key without its secret token
// (snake_case wire format).
type ApiKeyRecord struct {
	ID        string      `json:"id"`
	UserID    string      `json:"user_id"`
	Label     string      `json:"label"`
	Prefix    string      `json:"prefix"`
	Suffix    string      `json:"suffix"`
	Role      AccountRole `json:"role"`
	Scopes    []KeyScope  `json:"scopes,omitempty"`
	ExpiresAt uint64      `json:"expires_at"`
	RevokedAt *uint64     `json:"revoked_at"`
	CreatedAt uint64      `json:"created_at"`
}

// UnmarshalJSON decodes ApiKeyRecord and defaults omitted scopes to ["trade"]
// for keys minted before scopes existed.
func (r *ApiKeyRecord) UnmarshalJSON(data []byte) error {
	type alias ApiKeyRecord
	var aux alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*r = ApiKeyRecord(aux)
	if r.Scopes == nil {
		r.Scopes = []KeyScope{ScopeTrade}
	}
	return nil
}

// ApiKeyList is returned by GET /auth/api-keys.
type ApiKeyList struct {
	Keys []ApiKeyRecord `json:"keys"`
}

// CreatedApiKey is returned by POST /auth/api-keys.
// Token is shown only once and is redacted by String and GoString.
type CreatedApiKey struct {
	Key          ApiKeyRecord    `json:"key"`
	Token        string          `json:"token"`
	SenderCompID string          `json:"senderCompId"`
	Endpoints    PublicEndpoints `json:"endpoints"`
	Capped       bool            `json:"capped"`
}

// String formats CreatedApiKey with Token redacted.
func (k CreatedApiKey) String() string {
	return fmt.Sprintf("CreatedApiKey{Key:{ID:%q, Label:%q, Role:%q, Scopes:%v}, Token:%s, SenderCompID:%q, Capped:%v}",
		k.Key.ID, k.Key.Label, k.Key.Role, k.Key.Scopes, redactedValue, k.SenderCompID, k.Capped)
}

// GoString formats CreatedApiKey for %#v with Token redacted.
func (k CreatedApiKey) GoString() string {
	return fmt.Sprintf("auth.CreatedApiKey{Key:%#v, Token:%q, SenderCompID:%q, Endpoints:%#v, Capped:%v}",
		k.Key, redactedValue, k.SenderCompID, k.Endpoints, k.Capped)
}

// GatewayToken is returned by POST /auth/gateway-token.
// Token is redacted by String and GoString.
type GatewayToken struct {
	Token        string `json:"token"`
	AccountID    uint32 `json:"accountId"`
	SenderCompID string `json:"senderCompId"`
	ExpiresAt    uint64 `json:"expiresAt"`
}

// String formats GatewayToken with Token redacted.
func (t GatewayToken) String() string {
	return fmt.Sprintf("GatewayToken{Token:%s, AccountID:%d, SenderCompID:%q, ExpiresAt:%d}",
		redactedValue, t.AccountID, t.SenderCompID, t.ExpiresAt)
}

// GoString formats GatewayToken for %#v with Token redacted.
func (t GatewayToken) GoString() string {
	return fmt.Sprintf("auth.GatewayToken{Token:%q, AccountID:%d, SenderCompID:%q, ExpiresAt:%d}",
		redactedValue, t.AccountID, t.SenderCompID, t.ExpiresAt)
}

// DepositAccepted is returned by POST /auth/deposit (camelCase wire format).
type DepositAccepted struct {
	Accepted  bool   `json:"accepted"`
	AccountID uint32 `json:"accountId"`
	Cash      int64  `json:"cash"`
	Base      int64  `json:"base"`
}

// LoggedOut is returned by POST /auth/logout.
type LoggedOut struct {
	OK bool `json:"ok"`
}

// Revoked is returned by DELETE /auth/api-keys/{id}.
type Revoked struct {
	Revoked bool `json:"revoked"`
}

// UpdateAccountBody is the request body for PATCH /auth/account (snake_case).
// Unset fields are omitted and left unchanged on the server.
type UpdateAccountBody struct {
	Role               *AccountRole `json:"role,omitempty"`
	CancelOnDisconnect *bool        `json:"cancel_on_disconnect,omitempty"`
}

// CreateApiKeyBody is the request body for POST /auth/api-keys (snake_case).
// Unset optional fields are omitted.
type CreateApiKeyBody struct {
	Label   string       `json:"label"`
	Role    *AccountRole `json:"role,omitempty"`
	TTLDays *uint64      `json:"ttl_days,omitempty"`
	Scopes  []KeyScope   `json:"scopes,omitempty"`
}

// DepositBody is the request body for POST /auth/deposit (snake_case).
// Amounts are exact int64 quanta in [0, MaxDepositQuanta], with at least one > 0.
type DepositBody struct {
	Cash *int64 `json:"cash,omitempty"`
	Base *int64 `json:"base,omitempty"`
}

// Validate checks that deposit amounts are within [0, MaxDepositQuanta]
// and that at least one amount is strictly positive.
func (d DepositBody) Validate() error {
	var cash, base int64
	if d.Cash != nil {
		cash = *d.Cash
		if cash < 0 {
			return fmt.Errorf("%w: cash must not be negative (got %d)", ErrInvalidDeposit, cash)
		}
		if cash > MaxDepositQuanta {
			return fmt.Errorf("%w: cash exceeds max %d (got %d)", ErrInvalidDeposit, MaxDepositQuanta, cash)
		}
	}
	if d.Base != nil {
		base = *d.Base
		if base < 0 {
			return fmt.Errorf("%w: base must not be negative (got %d)", ErrInvalidDeposit, base)
		}
		if base > MaxDepositQuanta {
			return fmt.Errorf("%w: base exceeds max %d (got %d)", ErrInvalidDeposit, MaxDepositQuanta, base)
		}
	}
	if cash == 0 && base == 0 {
		return fmt.Errorf("%w: at least one of cash or base must be positive", ErrInvalidDeposit)
	}
	return nil
}

// AuthError represents an HTTP error response from the Xynthex account API.
type AuthError struct {
	StatusCode int
	Message    string
	RetryAfter *int
}

// Error implements the error interface.
func (e *AuthError) Error() string {
	if e.RetryAfter != nil {
		return fmt.Sprintf("xynthex auth error (status %d, retry after %ds): %s", e.StatusCode, *e.RetryAfter, e.Message)
	}
	return fmt.Sprintf("xynthex auth error (status %d): %s", e.StatusCode, e.Message)
}

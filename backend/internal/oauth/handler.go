package oauth

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
)

// Error codes put in the "error" query parameter of the redirect. The SPA shows a message for each.
const (
	ErrCodeNotLinked       = "not_linked"           // /login: nobody owns this identity and no invite matches
	ErrCodeInvalidState    = "invalid_state"        // state cookie missing, bad, expired or not equal to the state parameter
	ErrCodeFailed          = "oauth_failed"         // provider error or internal error
	ErrCodeDenied          = "oauth_denied"         // user cancelled at the provider
	ErrCodeLoginRequired   = "login_required"       // link without a session
	ErrCodeIdentityInUse   = "identity_in_use"      // /settings: the identity belongs to another user
	ErrCodeAlreadyLinked   = "already_linked"       // /settings: the user has another identity for this provider
	ErrCodeUnavailable     = "provider_unavailable" // the identity provider cannot be reached (OIDC discovery failed)
	loginPath              = "/login"
	settingsPath           = "/settings"
	defaultReturnPath      = "/"
	callbackLimitPerMinute = 5
)

// Handler serves GET /auth/{provider} and GET /auth/{provider}/callback.
type Handler struct {
	Store      *db.Store
	Sessions   *auth.Manager
	Providers  *Registry
	Clock      clock.Clock
	Logger     *slog.Logger
	StateKey   []byte // OAUTH_STATE_SECRET
	Secure     bool   // COOKIE_SECURE
	TrustProxy bool   // TRUST_PROXY

	limiter *auth.Limiter
}

// NewHandler returns a Handler. Fill the exported fields first; the callback rate limiter
// (per client IP) is created here.
func NewHandler(h Handler) *Handler {
	h.limiter = auth.NewLimiter(h.Clock, callbackLimitPerMinute)
	if h.Logger == nil {
		h.Logger = slog.Default()
	}
	return &h
}

// Register adds the routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/{provider}", h.begin)
	mux.HandleFunc("GET /auth/{provider}/callback", h.callback)
}

func (h *Handler) clientIP(r *http.Request) string {
	return auth.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), h.TrustProxy).String()
}

// begin starts the flow: it signs the state into a cookie and redirects to the provider.
func (h *Handler) begin(w http.ResponseWriter, r *http.Request) {
	prov, ok := h.Providers.Get(r.PathValue("provider"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	intent := IntentLogin
	switch q.Get("intent") {
	case "", string(IntentLogin):
	case string(IntentLink):
		intent = IntentLink
	default:
		http.Error(w, "unknown intent", http.StatusBadRequest)
		return
	}

	st := State{Provider: prov.Name(), Intent: intent, Return: defaultReturnPath}
	if intent == IntentLink {
		st.Return = settingsPath
	}
	// An unsafe return path is ignored, not followed.
	if p, ok := ValidateReturnPath(q.Get("return")); ok {
		st.Return = p
	}
	if intent == IntentLink {
		p, err := h.Sessions.ValidateRequest(r.Context(), r)
		if err != nil {
			redirectError(w, r, loginPath, ErrCodeLoginRequired)
			return
		}
		st.UserID = p.User.ID.String()
	}

	nonce, err := NewNonce()
	if err != nil {
		h.fail(w, r, loginPath, "nonce", err)
		return
	}
	st.Nonce = nonce
	authURL, session, err := prov.Begin(nonce)
	if errors.Is(err, ErrUnavailable) {
		h.Logger.WarnContext(r.Context(), "oauth provider unavailable", "provider", prov.Name(), "error", err)
		redirectError(w, r, h.failPath(intent), ErrCodeUnavailable)
		return
	}
	if err != nil {
		h.fail(w, r, h.failPath(intent), "begin", err)
		return
	}
	st.Session = session
	now := h.Clock.Now()
	st.Expires = now.Add(StateTTL).Unix()
	sealed, err := SealState(h.StateKey, st)
	if err != nil {
		h.fail(w, r, loginPath, "seal state", err)
		return
	}
	http.SetCookie(w, stateCookie(sealed, h.Secure, now))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusSeeOther)
}

// callback finishes the flow.
func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	now := h.Clock.Now()
	// The state cookie is single use: always delete it.
	http.SetCookie(w, stateCookie("", h.Secure, now))

	if !h.limiter.Allow(h.clientIP(r)) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	prov, ok := h.Providers.Get(r.PathValue("provider"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	c, err := r.Cookie(StateCookieName)
	if err != nil {
		redirectError(w, r, loginPath, ErrCodeInvalidState)
		return
	}
	st, err := OpenState(h.StateKey, c.Value, now)
	if err != nil || st.Provider != prov.Name() {
		h.Logger.WarnContext(ctx, "oauth state rejected", "provider", prov.Name(), "reason", errString(err))
		redirectError(w, r, loginPath, ErrCodeInvalidState)
		return
	}
	query := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(st.Nonce)) != 1 {
		h.Logger.WarnContext(ctx, "oauth state mismatch", "provider", prov.Name())
		redirectError(w, r, h.failPath(st.Intent), ErrCodeInvalidState)
		return
	}
	failPath := h.failPath(st.Intent)
	if query.Get("error") != "" { // for example access_denied
		redirectError(w, r, failPath, ErrCodeDenied)
		return
	}
	ret, ok := ValidateReturnPath(st.Return)
	if !ok { // the cookie is signed, so this is a bug or an old format; be safe anyway
		ret = defaultReturnPath
	}

	prof, err := prov.Complete(ctx, st.Session, query)
	prof.Email = NormalizeEmail(prof.Email)
	if errors.Is(err, ErrUnavailable) {
		h.Logger.WarnContext(ctx, "oauth provider unavailable", "provider", prov.Name(), "error", err)
		redirectError(w, r, failPath, ErrCodeUnavailable)
		return
	}
	if err != nil || prof.ProviderUserID == "" {
		h.Logger.WarnContext(ctx, "oauth exchange failed", "provider", prov.Name(), "error", errString(err))
		redirectError(w, r, failPath, ErrCodeFailed)
		return
	}

	switch st.Intent {
	case IntentLink:
		h.link(w, r, prov.Name(), st, prof, ret)
	case IntentLogin:
		h.login(w, r, prov.Name(), prof, ret)
	default:
		redirectError(w, r, loginPath, ErrCodeInvalidState)
	}
}

type resultErr string

func (e resultErr) Error() string { return string(e) }

// Business results that map to an error code in the redirect.
const (
	errNotLinked     resultErr = ErrCodeNotLinked
	errIdentityInUse resultErr = ErrCodeIdentityInUse
	errAlreadyLinked resultErr = ErrCodeAlreadyLinked
)

func (h *Handler) login(w http.ResponseWriter, r *http.Request, provider string, prof Profile, ret string) {
	ctx := r.Context()
	now := h.Clock.Now()
	var user sqlc.User
	err := h.Store.InTx(ctx, func(q *sqlc.Queries) error {
		// 1. Known identity: match by the provider's user id only, never by email.
		ident, err := q.GetIdentityByProviderUser(ctx, sqlc.GetIdentityByProviderUserParams{
			Provider: provider, ProviderUserID: pgtype.Text{String: prof.ProviderUserID, Valid: true},
		})
		switch {
		case err == nil:
			if _, err := q.TouchIdentityLogin(ctx, sqlc.TouchIdentityLoginParams{ID: ident.ID, Now: now}); err != nil {
				return err
			}
			user, err = q.GetUserByID(ctx, ident.UserID)
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// 2. Invite: only for a verified email (otherwise anyone could claim an invite by
		// registering the invited address at the provider without proving they own it).
		if !prof.EmailVerified || prof.Email == "" {
			return errNotLinked
		}
		inv, err := q.GetInviteByEmail(ctx, sqlc.GetInviteByEmailParams{
			Provider: provider, Email: pgtype.Text{String: prof.Email, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotLinked
		}
		if err != nil {
			return err
		}
		claimed, err := q.ClaimInvite(ctx, sqlc.ClaimInviteParams{
			ID: inv.ID, Now: now, ProviderUserID: pgtype.Text{String: prof.ProviderUserID, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) { // someone else claimed it first
			return errNotLinked
		}
		if err != nil {
			return err
		}
		user, err = q.GetUserByID(ctx, claimed.UserID)
		return err
	})
	if err != nil {
		if errors.Is(err, errNotLinked) {
			h.Logger.InfoContext(ctx, "oauth login: identity not linked", "provider", provider)
			redirectError(w, r, loginPath, ErrCodeNotLinked)
			return
		}
		h.fail(w, r, loginPath, "login", err)
		return
	}

	token, sess, err := h.Sessions.Create(ctx, user.ID, r.UserAgent(), auth.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), h.TrustProxy))
	if err != nil {
		h.fail(w, r, loginPath, "create session", err)
		return
	}
	http.SetCookie(w, h.Sessions.Cookie(token, sess))
	h.Logger.InfoContext(ctx, "oauth login", "provider", provider, "user_id", user.ID)
	http.Redirect(w, r, ret, http.StatusSeeOther)
}

func (h *Handler) link(w http.ResponseWriter, r *http.Request, provider string, st State, prof Profile, ret string) {
	ctx := r.Context()
	now := h.Clock.Now()
	p, err := h.Sessions.ValidateRequest(ctx, r)
	if err != nil {
		redirectError(w, r, loginPath, ErrCodeLoginRequired)
		return
	}
	if p.User.ID.String() != st.UserID { // the flow was started by another user
		redirectError(w, r, settingsPath, ErrCodeInvalidState)
		return
	}
	uid := pgtype.Text{String: prof.ProviderUserID, Valid: true}
	err = h.Store.InTx(ctx, func(q *sqlc.Queries) error {
		existing, err := q.GetIdentityByProviderUser(ctx, sqlc.GetIdentityByProviderUserParams{Provider: provider, ProviderUserID: uid})
		switch {
		case err == nil:
			if existing.UserID != p.User.ID {
				return errIdentityInUse
			}
			_, err = q.TouchIdentityLogin(ctx, sqlc.TouchIdentityLoginParams{ID: existing.ID, Now: now})
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// The user may have an invite for this provider (one identity per provider per user).
		own, err := q.GetIdentityByUserProvider(ctx, sqlc.GetIdentityByUserProviderParams{UserID: p.User.ID, Provider: provider})
		switch {
		case err == nil:
			if own.ProviderUserID.Valid {
				return errAlreadyLinked // linked to a different account of this provider
			}
			_, err = q.ClaimInvite(ctx, sqlc.ClaimInviteParams{ID: own.ID, Now: now, ProviderUserID: uid})
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		email := pgtype.Text{String: prof.Email, Valid: prof.Email != ""}
		_, err = q.CreateIdentity(ctx, sqlc.CreateIdentityParams{
			ID: newID(), UserID: p.User.ID, Provider: provider, ProviderUserID: uid, Email: email,
			LastLoginAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
		return err
	})
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		h.Logger.InfoContext(ctx, "oauth identity linked", "provider", provider, "user_id", p.User.ID)
		http.Redirect(w, r, ret, http.StatusSeeOther)
	case errors.Is(err, errIdentityInUse), errors.As(err, &pgErr) && pgErr.Code == "23505":
		redirectError(w, r, settingsPath, ErrCodeIdentityInUse)
	case errors.Is(err, errAlreadyLinked):
		redirectError(w, r, settingsPath, ErrCodeAlreadyLinked)
	default:
		h.fail(w, r, settingsPath, "link", err)
	}
}

func (h *Handler) failPath(i Intent) string {
	if i == IntentLink {
		return settingsPath
	}
	return loginPath
}

// fail logs an internal error (never to the client) and redirects with a generic code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, path, what string, err error) {
	h.Logger.ErrorContext(r.Context(), "oauth error", "step", what, "error", err)
	redirectError(w, r, path, ErrCodeFailed)
}

func redirectError(w http.ResponseWriter, r *http.Request, path, code string) {
	http.Redirect(w, r, path+"?error="+url.QueryEscape(code), http.StatusSeeOther)
}

func errString(err error) string {
	if err == nil {
		return "-"
	}
	return fmt.Sprint(err)
}

func newID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		panic(err) // only fails when the system random source fails
	}
	return id
}

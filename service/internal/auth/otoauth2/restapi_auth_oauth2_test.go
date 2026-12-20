package otoauth2

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	authTypes "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestOAuth2Handler() *OAuth2Handler {
	cfg := config.DefaultConfig()
	cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{
		"test": {
			Name:         "test",
			ClientID:     "id",
			ClientSecret: "secret",
			AuthUrl:      "https://example.com/auth",
			TokenUrl:     "https://example.com/token",
		},
	}

	return NewOAuth2Handler(cfg)
}

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}

	return nil
}

func startTestLogin(t *testing.T, h *OAuth2Handler) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/oauth/login?provider=test", nil)
	rec := httptest.NewRecorder()
	h.HandleOAuthLogin(rec, req)

	return rec
}

// startTestLoginCookie starts a login and returns the state sent to the
// provider, and the state cookie set on the browser.
func startTestLoginCookie(t *testing.T, h *OAuth2Handler) (string, *http.Cookie) {
	t.Helper()

	rec := startTestLogin(t, h)
	require.Equal(t, http.StatusFound, rec.Code)

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)

	cookie := findCookie(rec, oauthStateCookieName)
	require.NotNil(t, cookie)

	return location.Query().Get("state"), cookie
}

func callbackRequest(t *testing.T, state string, cookie *http.Cookie) *http.Request {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/oauth/callback?code=abc&state="+url.QueryEscape(state), nil)
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}

	return req
}

func assertStateCookieCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()

	cookie := findCookie(rec, oauthStateCookieName)
	require.NotNil(t, cookie, "expected the state cookie to be cleared")
	assert.Negative(t, cookie.MaxAge)
}

func TestSweepExpiredSessionsLocked(t *testing.T) {
	h := &OAuth2Handler{
		sessions: make(map[string]*oauth2Session),
	}

	h.sessions["fresh-session"] = &oauth2Session{
		Username:  "alice",
		createdAt: time.Now(),
	}
	h.sessions["stale-session"] = &oauth2Session{
		Username:  "bob",
		createdAt: time.Now().Add(-2 * oauthSessionMaxAge * time.Second),
	}

	h.sweepExpiredSessionsLocked(time.Now())

	assert.Contains(t, h.sessions, "fresh-session")
	assert.NotContains(t, h.sessions, "stale-session")
}

func TestGetGroupFieldString(t *testing.T) {
	data := map[string]any{"olivetin_group": "admins"}

	assert.Equal(t, "admins", getGroupField(data, "olivetin_group", ""))
}

func TestGetGroupFieldMissing(t *testing.T) {
	data := map[string]any{}

	assert.Empty(t, getGroupField(data, "olivetin_group", ""))
}

func TestGetGroupFieldEmptyFieldName(t *testing.T) {
	data := map[string]any{"olivetin_group": "admins"}

	assert.Empty(t, getGroupField(data, "", ""))
}

func TestGetGroupFieldArrayDefaultSeparator(t *testing.T) {
	data := map[string]any{"groups": []any{"admins", "ops"}}

	assert.Equal(t, "admins ops", getGroupField(data, "groups", ""))
}

func TestGetGroupFieldArrayCustomSeparator(t *testing.T) {
	data := map[string]any{"groups": []any{"admins", "ops"}}

	assert.Equal(t, "admins,ops", getGroupField(data, "groups", ","))
}

func TestGetGroupFieldArraySkipsNonStringElements(t *testing.T) {
	data := map[string]any{"groups": []any{"admins", float64(5), "ops"}}

	assert.Equal(t, "admins ops", getGroupField(data, "groups", ""))
}

func TestGetGroupFieldArrayAllNonStringElements(t *testing.T) {
	data := map[string]any{"groups": []any{float64(1), true}}

	assert.Empty(t, getGroupField(data, "groups", ""))
}

func TestGetGroupFieldNotStringOrArray(t *testing.T) {
	data := map[string]any{"groups": map[string]any{"nested": "value"}}

	assert.Empty(t, getGroupField(data, "groups", ""))
}

func TestGetUserInfoWithArrayGroupsClaim(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"preferred_username":"john","groups":["admins","ops"]}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.AuthHttpHeaderUserGroupSep = ","

	provider := &config.OAuth2Provider{
		WhoamiUrl:      srv.URL,
		UsernameField:  "preferred_username",
		UserGroupField: "groups",
	}

	userinfo := getUserInfo(cfg, srv.Client(), provider)

	assert.Equal(t, "john", userinfo.Username)
	assert.Equal(t, "admins,ops", userinfo.Usergroup)
}

func TestComputeUsergroupUsesConfiguredSeparatorWithAddToUsergroup(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AuthHttpHeaderUserGroupSep = ","

	h := &OAuth2Handler{cfg: cfg}

	userinfo := &UserInfo{Usergroup: "admins,ops"}
	providerConfig := &config.OAuth2Provider{AddToUsergroup: "github"}

	assert.Equal(t, "admins,ops,github", h.computeUsergroup(userinfo, providerConfig))
}

func TestComputeUsergroupDefaultSeparatorWithAddToUsergroup(t *testing.T) {
	cfg := config.DefaultConfig()

	h := &OAuth2Handler{cfg: cfg}

	userinfo := &UserInfo{Usergroup: "admins"}
	providerConfig := &config.OAuth2Provider{AddToUsergroup: "github"}

	assert.Equal(t, "admins github", h.computeUsergroup(userinfo, providerConfig))
}

// Starting a login keeps nothing on the server, so any number of logins that
// are started and never finished cannot stop someone else from logging in.
func TestHandleOAuthLoginNotBlockedByManyLoginStarts(t *testing.T) {
	h := newTestOAuth2Handler()

	for range 10001 {
		startTestLogin(t, h)
	}

	rec := startTestLogin(t, h)

	assert.Equal(t, http.StatusFound, rec.Code)
	assert.NotNil(t, findCookie(rec, oauthStateCookieName))
	assert.Empty(t, h.sessions)
}

func TestHandleOAuthLoginUsesSeparateStateCookie(t *testing.T) {
	h := newTestOAuth2Handler()

	rec := startTestLogin(t, h)
	assert.Equal(t, http.StatusFound, rec.Code)

	stateCookie := findCookie(rec, oauthStateCookieName)
	require.NotNil(t, stateCookie)
	assert.True(t, stateCookie.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, stateCookie.SameSite)
	assert.Equal(t, oauthStateMaxAge, stateCookie.MaxAge)
	assert.Nil(t, findCookie(rec, oauthSessionCookieName), "login must not set the session cookie yet")

	pending, err := h.decodeStateCookie(stateCookie.Value)
	require.NoError(t, err)
	assert.Equal(t, "test", pending.ProviderName)

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, pending.State, location.Query().Get("state"))
	assert.NotEqual(t, stateCookie.Value, pending.State, "the cookie carries a signature as well as the state")
	assert.Empty(t, h.sessions)
}

func TestHandleOAuthLoginSecureCookieBehindTLSProxy(t *testing.T) {
	h := newTestOAuth2Handler()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/oauth/login?provider=test", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.HandleOAuthLogin(rec, req)

	cookie := findCookie(rec, oauthStateCookieName)
	require.NotNil(t, cookie)
	assert.True(t, cookie.Secure)
}

func TestHandleOAuthLoginRefusesProviderRemovedByReload(t *testing.T) {
	h := newTestOAuth2Handler()
	h.cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{}

	rec := startTestLogin(t, h)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Nil(t, findCookie(rec, oauthStateCookieName))
}

func TestDecodeStateCookieRejectsTampering(t *testing.T) {
	h := newTestOAuth2Handler()
	_, cookie := startTestLoginCookie(t, h)

	payload, signature, found := strings.Cut(cookie.Value, ".")
	require.True(t, found)

	forged, err := h.encodeStateCookie(&oauth2PendingState{State: "x", ProviderName: "other", ExpiresAt: time.Now().Add(time.Hour).Unix()})
	require.NoError(t, err)
	forgedPayload, _, _ := strings.Cut(forged, ".")

	for name, value := range map[string]string{
		"empty":                "",
		"no signature":         payload,
		"bad signature":        payload + ".AAAA",
		"payload swapped":      forgedPayload + "." + signature,
		"signed by other key":  mustEncodeWithOtherKey(t),
		"signature only":       "." + signature,
		"not base64 signature": payload + ".!!",
	} {
		_, err := h.decodeStateCookie(value)
		assert.ErrorIs(t, err, errInvalidStateCookie, name)
	}
}

func mustEncodeWithOtherKey(t *testing.T) string {
	t.Helper()

	other := newTestOAuth2Handler()
	value, err := other.encodeStateCookie(&oauth2PendingState{State: "s", ProviderName: "test", ExpiresAt: time.Now().Add(time.Hour).Unix()})
	require.NoError(t, err)

	return value
}

func TestConsumePendingOAuthStateAcceptsMatchAndClearsCookie(t *testing.T) {
	h := newTestOAuth2Handler()
	state, cookie := startTestLoginCookie(t, h)

	rec := httptest.NewRecorder()
	pending, ok := h.consumePendingOAuthState(rec, callbackRequest(t, state, cookie))

	require.True(t, ok)
	assert.Equal(t, "test", pending.ProviderName)
	assertStateCookieCleared(t, rec)
}

func TestConsumePendingOAuthStateRejectsMissingCookie(t *testing.T) {
	h := newTestOAuth2Handler()
	state, _ := startTestLoginCookie(t, h)

	rec := httptest.NewRecorder()
	_, ok := h.consumePendingOAuthState(rec, callbackRequest(t, state, nil))

	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// The state on its own is not enough: it must arrive with the cookie that
// was set on the same browser when the login started.
func TestConsumePendingOAuthStateRejectsCookieFromAnotherLogin(t *testing.T) {
	h := newTestOAuth2Handler()
	victimState, _ := startTestLoginCookie(t, h)
	_, attackerCookie := startTestLoginCookie(t, h)

	rec := httptest.NewRecorder()
	_, ok := h.consumePendingOAuthState(rec, callbackRequest(t, victimState, attackerCookie))

	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestConsumePendingOAuthStateMismatchKeepsCookie(t *testing.T) {
	h := newTestOAuth2Handler()
	_, cookie := startTestLoginCookie(t, h)

	rec := httptest.NewRecorder()
	_, ok := h.consumePendingOAuthState(rec, callbackRequest(t, "other-state", cookie))

	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Nil(t, findCookie(rec, oauthStateCookieName), "an unrelated callback must not clear an in-flight login")
}

func TestConsumePendingOAuthStateRejectsExpired(t *testing.T) {
	h := newTestOAuth2Handler()
	value, err := h.encodeStateCookie(&oauth2PendingState{
		State:        "expired-state",
		ProviderName: "test",
		ExpiresAt:    time.Now().Add(-time.Second).Unix(),
	})
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	_, ok := h.consumePendingOAuthState(rec, callbackRequest(t, "expired-state", &http.Cookie{Name: oauthStateCookieName, Value: value}))

	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "expired")
	assertStateCookieCleared(t, rec)
}

func TestHandleOAuthCallbackRejectsProviderRemovedByReload(t *testing.T) {
	h := newTestOAuth2Handler()
	state, cookie := startTestLoginCookie(t, h)

	h.cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{}

	rec := httptest.NewRecorder()
	assert.NotPanics(t, func() { h.HandleOAuthCallback(rec, callbackRequest(t, state, cookie)) })
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "no longer configured")
	assertStateCookieCleared(t, rec)
	assert.Empty(t, h.sessions)
}

func TestIssueOAuthSessionRotatesAwayFromCSRFState(t *testing.T) {
	h := newTestOAuth2Handler()
	state, _ := startTestLoginCookie(t, h)

	sessionID, err := h.issueOAuthSession("alice", "admins", "test")
	require.NoError(t, err)
	assert.NotEmpty(t, sessionID)
	assert.NotEqual(t, state, sessionID)
	assert.Contains(t, h.sessions, sessionID)

	user, found := h.lookupOAuth2UserBySession(sessionID)
	assert.True(t, found)
	assert.Equal(t, "alice", user.Username)
	assert.Equal(t, sessionID, user.SID)

	_, foundAsState := h.lookupOAuth2UserBySession(state)
	assert.False(t, foundAsState, "CSRF state must not authenticate as a session")
}

func TestCheckUserFromOAuth2CookieUsesSessionCookieOnly(t *testing.T) {
	h := newTestOAuth2Handler()
	h.sessions["session-id"] = &oauth2Session{
		Username:          "alice",
		providerUsergroup: "admins",
		providerName:      "test",
		createdAt:         time.Now(),
	}
	state, stateCookie := startTestLoginCookie(t, h)

	reqWithSession := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	reqWithSession.AddCookie(&http.Cookie{Name: oauthSessionCookieName, Value: "session-id"})
	user := h.CheckUserFromOAuth2Cookie(&authTypes.AuthCheckingContext{Request: reqWithSession})
	assert.NotNil(t, user)
	assert.Equal(t, "alice", user.Username)

	reqWithState := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	reqWithState.AddCookie(&http.Cookie{Name: oauthSessionCookieName, Value: state})
	assert.Nil(t, h.CheckUserFromOAuth2Cookie(&authTypes.AuthCheckingContext{Request: reqWithState}))

	reqStateCookie := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	reqStateCookie.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: stateCookie.Value})
	assert.Nil(t, h.CheckUserFromOAuth2Cookie(&authTypes.AuthCheckingContext{Request: reqStateCookie}))
}

func TestLookupOAuth2UserBySessionRejectsExpiredSession(t *testing.T) {
	h := newTestOAuth2Handler()

	h.sessions["stale"] = &oauth2Session{
		Username:     "alice",
		providerName: "test",
		createdAt:    time.Now().Add(-2 * oauthSessionMaxAge * time.Second),
	}

	user, found := h.lookupOAuth2UserBySession("stale")
	assert.False(t, found)
	assert.Nil(t, user)
	assert.NotContains(t, h.sessions, "stale")
}

func TestOAuth2SessionRejectedAfterProviderRemoved(t *testing.T) {
	h := newTestOAuth2Handler()
	h.sessions["sid1"] = &oauth2Session{
		Username:          "eve",
		providerUsergroup: "admins",
		providerName:      "test",
		createdAt:         time.Now(),
	}

	h.cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: oauthSessionCookieName, Value: "sid1"})

	assert.Nil(t, h.CheckUserFromOAuth2Cookie(&authTypes.AuthCheckingContext{Request: req, Config: h.cfg}))
	assert.NotContains(t, h.sessions, "sid1")
}

func TestIssueOAuthSessionCapsSessionsPerUser(t *testing.T) {
	h := newTestOAuth2Handler()
	h.sessions["bob-session"] = &oauth2Session{Username: "bob", providerName: "test", createdAt: time.Now().Add(-time.Minute)}

	var first string
	for i := range oauthSessionMaxPerUser + 1 {
		sessionID, err := h.issueOAuthSession("alice", "", "test")
		require.NoError(t, err)

		if i == 0 {
			first = sessionID
			// Make sure the first session is the oldest, whatever the clock resolution.
			h.sessions[first].createdAt = time.Now().Add(-time.Minute)
		}
	}

	assert.Len(t, h.sessions, oauthSessionMaxPerUser+1, "alice keeps her cap; bob is untouched")
	assert.NotContains(t, h.sessions, first, "the oldest of alice's sessions is ended")
	assert.Contains(t, h.sessions, "bob-session")
}

func TestIssueOAuthSessionEvictsOldestWhenFull(t *testing.T) {
	h := newTestOAuth2Handler()
	h.sessions = make(map[string]*oauth2Session, oauthSessionMaxEntries)

	now := time.Now()
	for i := range oauthSessionMaxEntries {
		h.sessions[strconv.Itoa(i)] = &oauth2Session{
			Username:     "user" + strconv.Itoa(i),
			providerName: "test",
			createdAt:    now.Add(time.Duration(i-oauthSessionMaxEntries) * time.Millisecond),
		}
	}

	sessionID, err := h.issueOAuthSession("alice", "admins", "test")
	require.NoError(t, err)
	assert.Contains(t, h.sessions, sessionID)
	assert.Len(t, h.sessions, oauthSessionMaxEntries)
	assert.NotContains(t, h.sessions, "0", "the oldest session makes room")
}

// newFakeBuiltInProvider adds a built-in provider whose token and userinfo
// endpoints are served by a local test server.
func newFakeBuiltInProvider(t *testing.T) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"bearer"}`))
			return
		}

		_, _ = w.Write([]byte(`{"login":"alice"}`))
	}))
	t.Cleanup(srv.Close)

	const name = "fakebuiltin"
	oauth2ProviderDatabase[name] = config.OAuth2Provider{
		Title:         "Fake",
		AuthUrl:       srv.URL + "/auth",
		TokenUrl:      srv.URL + "/token",
		WhoamiUrl:     srv.URL + "/user",
		UsernameField: "login",
	}
	t.Cleanup(func() { delete(oauth2ProviderDatabase, name) })

	return name
}

func freshBuiltInProviders(name string) map[string]*config.OAuth2Provider {
	return map[string]*config.OAuth2Provider{
		name: {ClientID: "id", ClientSecret: "secret"},
	}
}

func startLoginFor(t *testing.T, h *OAuth2Handler, provider string) (string, *http.Cookie) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/oauth/login?provider="+provider, nil)
	rec := httptest.NewRecorder()
	h.HandleOAuthLogin(rec, req)
	require.Equal(t, http.StatusFound, rec.Code)

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)

	cookie := findCookie(rec, oauthStateCookieName)
	require.NotNil(t, cookie)

	return location.Query().Get("state"), cookie
}

// A config reload replaces provider entries with ones read from the file,
// which only hold what the user wrote. The built-in defaults must still be
// used, or logins through a built-in provider fail until a restart.
func TestHandleOAuthCallbackKeepsBuiltInDefaultsAfterReload(t *testing.T) {
	name := newFakeBuiltInProvider(t)

	cfg := config.DefaultConfig()
	cfg.AuthOAuth2Providers = freshBuiltInProviders(name)
	h := NewOAuth2Handler(cfg)

	cfg.AuthOAuth2Providers = freshBuiltInProviders(name)

	state, cookie := startLoginFor(t, h, name)
	rec := httptest.NewRecorder()
	h.HandleOAuthCallback(rec, callbackRequest(t, state, cookie))

	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	require.Len(t, h.sessions, 1)
	for _, session := range h.sessions {
		assert.Equal(t, "alice", session.Username)
	}
}

// Sessions of a provider that a reload removes must end at the reload, so
// that adding the provider back later does not bring them back.
func TestOAuth2SessionsEndWhenReloadRemovesProvider(t *testing.T) {
	h := newTestOAuth2Handler()
	providers := h.cfg.AuthOAuth2Providers
	h.sessions["sid1"] = &oauth2Session{Username: "eve", providerName: "test", createdAt: time.Now()}
	h.sessions["other"] = &oauth2Session{Username: "bob", providerName: "kept", createdAt: time.Now()}

	h.cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{"kept": {}}
	h.OnConfigReloaded()
	h.cfg.AuthOAuth2Providers = providers

	_, found := h.lookupOAuth2UserBySession("sid1")
	assert.False(t, found)
	assert.NotContains(t, h.sessions, "sid1")
	assert.Contains(t, h.sessions, "other", "sessions of providers that are still configured are kept")
}

package otoauth2

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	authTypes "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

type OAuth2Handler struct {
	cfg                 *config.Config
	sessions            map[string]*oauth2Session
	registeredProviders map[string]*oauth2.Config
	stateKey            []byte
	mu                  sync.RWMutex
}

func NewOAuth2Handler(cfg *config.Config) *OAuth2Handler {
	h := &OAuth2Handler{
		cfg:      cfg,
		stateKey: newStateKey(),
	}

	h.sessions = make(map[string]*oauth2Session)
	h.registeredProviders = make(map[string]*oauth2.Config)

	for providerName, providerConfig := range cfg.AuthOAuth2Providers {
		h.registerProvider(providerName, providerConfig)
	}

	return h
}

func (h *OAuth2Handler) registerProvider(providerName string, providerConfig *config.OAuth2Provider) {
	if providerConfig == nil {
		log.Warnf("OAuth2 provider has no settings, ignoring it: %v", providerName)
		return
	}

	warnIfNotBuiltIn(providerName)

	completed := CompletedProvider(providerName, providerConfig)

	h.registeredProviders[providerName] = &oauth2.Config{
		ClientID:     completed.ClientID,
		ClientSecret: completed.ClientSecret,
		Scopes:       completed.Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  completed.AuthUrl,
			TokenURL: completed.TokenUrl,
		},
		RedirectURL: h.cfg.AuthOAuth2RedirectURL,
	}

	log.Debugf("Dumping newly registered provider: %v = %+v", providerName, completed)
}

// newStateKey returns the key that signs login state cookies. It is random
// and only kept in memory, so a restart invalidates logins that are in
// progress, as before.
func newStateKey() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand.Read never returns an error; it panics instead.
	return key
}

// oauth2PendingState is a login that has been started but not finished. It
// is not stored on the server: it travels in a signed cookie, so starting a
// login costs the server nothing.
type oauth2PendingState struct {
	State        string `json:"s"`
	ProviderName string `json:"p"`
	ExpiresAt    int64  `json:"e"`
}

// providerUsergroup is the group the provider gave at login. The provider's
// addToUsergroup is added each time the session is used, from the live
// config, so that a reload which changes it applies to users who are already
// logged in.
type oauth2Session struct {
	createdAt         time.Time
	Username          string
	providerUsergroup string
	providerName      string
}

const (
	oauthStateCookieName   = "olivetin-oauth-state"
	oauthSessionCookieName = "olivetin-sid-oauth"
	oauthStateMaxAge       = 900 // seconds; CSRF pending window
	oauthSessionMaxAge     = 900 // seconds; authenticated session lifetime
	oauthSessionMaxPerUser = 10  // per username and provider; the oldest is ended first
	oauthSessionMaxEntries = 10000
)

var errInvalidStateCookie = errors.New("invalid OAuth state cookie")

func assignIfEmpty(target *string, value string) {
	if *target == "" {
		*target = value
	}
}

func applyProviderDefaults(providerConfig *config.OAuth2Provider, dbConfig *config.OAuth2Provider) {
	assignIfEmpty(&providerConfig.Name, dbConfig.Name)
	assignIfEmpty(&providerConfig.Title, dbConfig.Title)
	assignIfEmpty(&providerConfig.WhoamiUrl, dbConfig.WhoamiUrl)
	assignIfEmpty(&providerConfig.TokenUrl, dbConfig.TokenUrl)
	assignIfEmpty(&providerConfig.AuthUrl, dbConfig.AuthUrl)
	assignIfEmpty(&providerConfig.Icon, dbConfig.Icon)
	assignIfEmpty(&providerConfig.UsernameField, dbConfig.UsernameField)

	if providerConfig.Scopes == nil {
		providerConfig.Scopes = dbConfig.Scopes
	}
}

// CompletedProvider returns a copy of providerConfig with the defaults of the
// built-in provider of the same name filled in. The config is never changed:
// a reload replaces its entries with ones that only hold what the user wrote,
// so the defaults are applied each time a provider is used.
func CompletedProvider(providerName string, providerConfig *config.OAuth2Provider) *config.OAuth2Provider {
	completed := *providerConfig

	if dbConfig, ok := oauth2ProviderDatabase[providerName]; ok {
		applyProviderDefaults(&completed, &dbConfig)
	}

	return &completed
}

func warnIfNotBuiltIn(providerName string) {
	if _, ok := oauth2ProviderDatabase[providerName]; !ok {
		log.Warnf("Provider not found in database: %v", providerName)
	}
}

func (h *OAuth2Handler) consumePendingOAuthCallback(w http.ResponseWriter, r *http.Request) (*oauth2.Config, *config.OAuth2Provider, string, bool) {
	pending, ok := h.consumePendingOAuthState(w, r)
	if !ok {
		return nil, nil, "", false
	}

	oauthConfig, providerConfig, ok := h.pendingProviderStillConfigured(w, pending.ProviderName)
	if !ok {
		return nil, nil, "", false
	}

	return oauthConfig, providerConfig, pending.ProviderName, true
}

// A login can be started before a config reload removes its provider. The
// callback is then refused, so that removing a provider stops it being used.
func (h *OAuth2Handler) pendingProviderStillConfigured(w http.ResponseWriter, providerName string) (*oauth2.Config, *config.OAuth2Provider, bool) {
	oauthConfig, registered := h.registeredProviders[providerName]
	providerConfig, configured := h.liveProvider(providerName)

	if registered && configured {
		return oauthConfig, providerConfig, true
	}

	log.WithFields(log.Fields{
		"provider": providerName,
	}).Warn("OAuth2 callback for a provider that is no longer configured")
	http.Error(w, "OAuth2 provider is no longer configured", http.StatusBadRequest)

	return nil, nil, false
}

// providerConfigured reads the live config, because a reload can remove a
// provider after the handler was built.
func (h *OAuth2Handler) providerConfigured(providerName string) bool {
	return h.cfg != nil && h.cfg.AuthOAuth2Providers[providerName] != nil
}

// liveProvider reads the provider from the live config once, and returns a
// completed copy of it. Callers use that copy throughout a request, because a
// reload can replace or remove the live entry at any time.
func (h *OAuth2Handler) liveProvider(providerName string) (*config.OAuth2Provider, bool) {
	if h.cfg == nil {
		return nil, false
	}

	providerConfig := h.cfg.AuthOAuth2Providers[providerName]
	if providerConfig == nil {
		return nil, false
	}

	return CompletedProvider(providerName, providerConfig), true
}

func (h *OAuth2Handler) getOAuth2Config(providerName string) (*oauth2.Config, error) {
	config, ok := h.registeredProviders[providerName]

	if !ok || !h.providerConfigured(providerName) {
		return nil, fmt.Errorf("provider not found in config: %v", providerName)
	}

	return config, nil
}

func randString(nByte int) (string, error) {
	b := make([]byte, nByte)

	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}

	return base64.URLEncoding.EncodeToString(b), nil
}

func (h *OAuth2Handler) cookieSecure(r *http.Request) bool {
	useTLS := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	return useTLS || h.cfg.Security.ForceSecureCookies
}

func (h *OAuth2Handler) setOAuthCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	cookie := &http.Cookie{
		Name:     name,
		Value:    value,
		MaxAge:   maxAge,
		Secure:   h.cookieSecure(r),
		HttpOnly: true,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
	}

	http.SetCookie(w, cookie)
}

func (h *OAuth2Handler) clearOAuthCookie(w http.ResponseWriter, r *http.Request, name string) {
	h.setOAuthCookie(w, r, name, "", -1)
}

func (h *OAuth2Handler) signState(payload string) string {
	mac := hmac.New(sha256.New, h.stateKey)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// encodeStateCookie returns "<payload>.<signature>", both base64url.
func (h *OAuth2Handler) encodeStateCookie(pending *oauth2PendingState) (string, error) {
	raw, err := json.Marshal(pending)
	if err != nil {
		return "", err
	}

	payload := base64.RawURLEncoding.EncodeToString(raw)

	return payload + "." + h.signState(payload), nil
}

func (h *OAuth2Handler) verifiedStatePayload(value string) (string, error) {
	payload, signature, found := strings.Cut(value, ".")
	if !found || !hmac.Equal([]byte(signature), []byte(h.signState(payload))) {
		return "", errInvalidStateCookie
	}

	return payload, nil
}

func (h *OAuth2Handler) decodeStateCookie(value string) (*oauth2PendingState, error) {
	payload, err := h.verifiedStatePayload(value)
	if err != nil {
		return nil, err
	}

	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, errInvalidStateCookie
	}

	pending := &oauth2PendingState{}
	if err := json.Unmarshal(raw, pending); err != nil || pending.State == "" {
		return nil, errInvalidStateCookie
	}

	return pending, nil
}

func (h *OAuth2Handler) newPendingStateCookie(providerName string) (string, string, error) {
	state, err := randString(16)
	if err != nil {
		return "", "", err
	}

	cookieValue, err := h.encodeStateCookie(&oauth2PendingState{
		State:        state,
		ProviderName: providerName,
		ExpiresAt:    time.Now().Add(oauthStateMaxAge * time.Second).Unix(),
	})

	return state, cookieValue, err
}

func (h *OAuth2Handler) HandleOAuthLogin(w http.ResponseWriter, r *http.Request) {
	providerName := r.URL.Query().Get("provider")
	provider, err := h.getOAuth2Config(providerName)

	if err != nil {
		log.Errorf("Failed to get provider config: %v %v", providerName, err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	state, cookieValue, err := h.newPendingStateCookie(providerName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// CSRF double-submit cookie only — never reuse this value as the session ID.
	h.setOAuthCookie(w, r, oauthStateCookieName, cookieValue, oauthStateMaxAge)

	log.Infof("OAuth2 login redirect for provider %v", providerName)

	http.Redirect(w, r, provider.AuthCodeURL(state), http.StatusFound)
}

func (h *OAuth2Handler) validateStateMatch(queryState, cookieState string) bool {
	return queryState != "" && hmac.Equal([]byte(queryState), []byte(cookieState))
}

func pendingStateExpired(pending *oauth2PendingState, now time.Time) bool {
	return now.Unix() > pending.ExpiresAt
}

func sessionExpired(session *oauth2Session, now time.Time) bool {
	return session.createdAt.Before(now.Add(-oauthSessionMaxAge * time.Second))
}

func (h *OAuth2Handler) readPendingStateCookie(w http.ResponseWriter, r *http.Request) (*oauth2PendingState, bool) {
	cookie, err := r.Cookie(oauthStateCookieName)
	if err != nil {
		log.Errorf("Failed to get OAuth state cookie: %v", err)
		http.Error(w, "State not found", http.StatusBadRequest)
		return nil, false
	}

	pending, err := h.decodeStateCookie(cookie.Value)
	if err != nil {
		h.clearOAuthCookie(w, r, oauthStateCookieName)
		log.Errorf("OAuth2 state cookie rejected: %v", err)
		http.Error(w, "State not valid", http.StatusBadRequest)
		return nil, false
	}

	return pending, true
}

// consumePendingOAuthState checks the state cookie against the callback, and
// clears the cookie once it matches, so that each login state is used once.
func (h *OAuth2Handler) consumePendingOAuthState(w http.ResponseWriter, r *http.Request) (*oauth2PendingState, bool) {
	pending, ok := h.readPendingStateCookie(w, r)
	if !ok {
		return nil, false
	}

	if !h.validateStateMatch(r.URL.Query().Get("state"), pending.State) {
		// Keep the cookie: an unrelated callback (different or missing query
		// state) must not invalidate an in-flight login.
		log.Errorf("OAuth2 state mismatch between query and cookie")
		http.Error(w, "State mismatch", http.StatusBadRequest)
		return nil, false
	}

	h.clearOAuthCookie(w, r, oauthStateCookieName)

	if pendingStateExpired(pending, time.Now()) {
		log.Errorf("OAuth2 pending state expired")
		http.Error(w, "State expired", http.StatusBadRequest)
		return nil, false
	}

	return pending, true
}

type HttpClientSettings struct {
	Transport *http.Transport
	Timeout   time.Duration
}

func getOAuth2HttpClient(providerConfig *config.OAuth2Provider) *HttpClientSettings {
	config := &HttpClientSettings{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: providerConfig.InsecureSkipVerify},
		},
		Timeout: time.Duration(min(3, providerConfig.CallbackTimeout)) * time.Second,
	}

	if providerConfig.CertBundlePath != "" {
		config.Transport.TLSClientConfig.RootCAs = getOAuthCertBundle(providerConfig)
	}

	return config
}

func getOAuthCertBundle(providerConfig *config.OAuth2Provider) *x509.CertPool {
	caCert, err := os.ReadFile(providerConfig.CertBundlePath)

	if err != nil {
		log.Errorf("OAuth2 Cert Bundle - failed to read file: %v", err)

		return nil
	}

	caCertPool := x509.NewCertPool()

	if ok := caCertPool.AppendCertsFromPEM(caCert); !ok {
		log.Errorf("OAuth2 Cert Bundle - failed to append certificates from PEM")
	}

	return caCertPool
}

func (h *OAuth2Handler) exchangeOAuthCode(ctx context.Context, providerConfig *oauth2.Config, code string, clientSettings *HttpClientSettings) (*oauth2.Token, error) {
	exchangeClient := &http.Client{
		Transport: clientSettings.Transport,
		Timeout:   clientSettings.Timeout,
	}

	ctx = context.WithValue(ctx, oauth2.HTTPClient, exchangeClient)

	return providerConfig.Exchange(ctx, code)
}

func (h *OAuth2Handler) createUserInfoClient(ctx context.Context, providerConfig *oauth2.Config, tok *oauth2.Token, clientSettings *HttpClientSettings) *http.Client {
	return &http.Client{
		Transport: &oauth2.Transport{
			Source: providerConfig.TokenSource(ctx, tok),
			Base:   clientSettings.Transport,
		},
		Timeout: clientSettings.Timeout,
	}
}

func (h *OAuth2Handler) computeUsergroup(userinfo *UserInfo, providerConfig *config.OAuth2Provider) string {
	usergroup := userinfo.Usergroup
	if providerConfig != nil && providerConfig.AddToUsergroup != "" {
		if usergroup != "" {
			sep := h.cfg.AuthHttpHeaderUserGroupSep
			if sep == "" {
				sep = " "
			}
			usergroup = usergroup + sep + providerConfig.AddToUsergroup
		} else {
			usergroup = providerConfig.AddToUsergroup
		}
	}
	return usergroup
}

func (h *OAuth2Handler) sweepExpiredSessionsLocked(now time.Time) {
	sessionCutoff := now.Add(-oauthSessionMaxAge * time.Second)
	for sid, entry := range h.sessions {
		if entry.createdAt.Before(sessionCutoff) {
			delete(h.sessions, sid)
		}
	}
}

// oldestSessionLocked returns the oldest session that match accepts, and how
// many sessions match.
func (h *OAuth2Handler) oldestSessionLocked(match func(*oauth2Session) bool) (string, int) {
	oldestID := ""
	var oldest *oauth2Session
	count := 0

	for sid, session := range h.sessions {
		if !match(session) {
			continue
		}

		count++

		if oldest == nil || session.createdAt.Before(oldest.createdAt) {
			oldestID, oldest = sid, session
		}
	}

	return oldestID, count
}

// evictOldestSessionsLocked ends the oldest matching sessions until fewer
// than limit match, to make room for a new one.
func (h *OAuth2Handler) evictOldestSessionsLocked(limit int, match func(*oauth2Session) bool) {
	for {
		oldestID, count := h.oldestSessionLocked(match)
		if count < limit {
			return
		}

		delete(h.sessions, oldestID)
	}
}

func (h *OAuth2Handler) makeRoomForSessionLocked(username, providerName string) {
	h.sweepExpiredSessionsLocked(time.Now())

	h.evictOldestSessionsLocked(oauthSessionMaxPerUser, func(s *oauth2Session) bool {
		return s.Username == username && s.providerName == providerName
	})

	h.evictOldestSessionsLocked(oauthSessionMaxEntries, func(*oauth2Session) bool {
		return true
	})
}

func (h *OAuth2Handler) issueOAuthSession(username, providerUsergroup, providerName string) (string, error) {
	sessionID, err := randString(16)
	if err != nil {
		return "", err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.makeRoomForSessionLocked(username, providerName)

	h.sessions[sessionID] = &oauth2Session{
		createdAt:         time.Now(),
		Username:          username,
		providerUsergroup: providerUsergroup,
		providerName:      providerName,
	}

	return sessionID, nil
}

func (h *OAuth2Handler) HandleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	log.Infof("OAuth2 Callback received")

	oauthConfig, providerConfig, providerName, ok := h.consumePendingOAuthCallback(w, r)
	if !ok {
		return
	}

	code := r.FormValue("code")
	log.Debug("OAuth2 token exchange starting")

	clientSettings := getOAuth2HttpClient(providerConfig)

	ctx := context.Background()
	tok, err := h.exchangeOAuthCode(ctx, oauthConfig, code, clientSettings)
	if err != nil {
		log.Errorf("Failed to exchange code: %v", err)
		http.Error(w, "Failed to exchange code", http.StatusBadRequest)
		return
	}

	userInfoClient := h.createUserInfoClient(ctx, oauthConfig, tok, clientSettings)
	userinfo := getUserInfo(h.cfg, userInfoClient, providerConfig)
	if userinfo.Username == "" {
		log.Errorf("OAuth2 user info returned empty username")
		http.Error(w, "Failed to get user info", http.StatusBadRequest)
		return
	}

	sessionID, err := h.issueOAuthSession(userinfo.Username, userinfo.Usergroup, providerName)
	if err != nil {
		log.Errorf("Failed to issue OAuth session: %v", err)
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	h.setOAuthCookie(w, r, oauthSessionCookieName, sessionID, oauthSessionMaxAge)

	http.Redirect(w, r, "/", http.StatusFound)
}

type UserInfo struct {
	Username  string
	Usergroup string
}

//gocyclo:ignore
func getUserInfo(cfg *config.Config, client *http.Client, provider *config.OAuth2Provider) *UserInfo {
	ret := &UserInfo{}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.WhoamiUrl, nil)

	if err != nil {
		log.Error("Could not construct user data request", err)
		return ret
	}

	res, err := client.Do(req)

	if err != nil {
		log.Errorf("Failed to get user data: %v", err)
		return ret
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		log.Errorf("Failed to get user data: %v", res.StatusCode)
		return ret
	}

	contents, err := io.ReadAll(res.Body)

	if err != nil {
		log.Errorf("Failed to read user data: %v", err)
		return ret
	}

	var userData map[string]any

	if cfg.InsecureAllowDumpOAuth2UserData {
		log.Debugf("OAuth2 User Data: %v+", string(contents))
	}

	err = json.Unmarshal(contents, &userData)

	if err != nil {
		log.Errorf("Failed to unmarshal user data: %v", err)

		return ret
	}

	ret.Username = getDataField(userData, provider.UsernameField)
	ret.Usergroup = getGroupField(userData, provider.UserGroupField, cfg.AuthHttpHeaderUserGroupSep)

	return ret
}

func lookupRawField(data map[string]any, field string) (any, bool) {
	if field == "" {
		return nil, false
	}

	val, ok := data[field]

	if !ok {
		log.Errorf("Failed to get field from user data: %v / %v", data, field)

		return nil, false
	}

	return val, true
}

func getDataField(data map[string]any, field string) string {
	val, ok := lookupRawField(data, field)

	if !ok {
		return ""
	}

	stringVal, ok := val.(string)

	if !ok {
		log.Errorf("Field %v is not a string: %v", field, val)
		return ""
	}

	return stringVal
}

// getGroupField reads a userinfo field that may be either a single string
// group name, or a JSON array of group names (e.g. an OIDC "groups" claim).
// Array elements that aren't strings are skipped and logged, rather than
// discarding the whole claim.
func getGroupField(data map[string]any, field string, sep string) string {
	val, found := lookupRawField(data, field)

	if !found {
		return ""
	}

	if stringVal, isString := val.(string); isString {
		return stringVal
	}

	arrayVal, isArray := val.([]any)

	if !isArray {
		log.Errorf("Field %v is not a string or array: %v", field, val)
		return ""
	}

	return joinGroupArray(arrayVal, field, sep)
}

// joinGroupArray joins the string elements of a group claim array using sep,
// defaulting to a space. Non-string elements are skipped and logged, rather
// than discarding the whole claim.
func joinGroupArray(arrayVal []any, field string, sep string) string {
	groups := make([]string, 0, len(arrayVal))

	for _, v := range arrayVal {
		strVal, isString := v.(string)

		if !isString {
			log.Warnf("Skipping non-string group entry in field %v: %v", field, v)
			continue
		}

		groups = append(groups, strVal)
	}

	if sep == "" {
		sep = " "
	}

	return strings.Join(groups, sep)
}

func (h *OAuth2Handler) lookupOAuth2UserBySession(sessionID string) (*authTypes.AuthenticatedUser, bool) {
	h.mu.RLock()
	session, found := h.sessions[sessionID]
	if !found || session.Username == "" {
		h.mu.RUnlock()
		return nil, false
	}
	usable := h.sessionUsable(session)
	user := &authTypes.AuthenticatedUser{
		Username:      session.Username,
		UsergroupLine: h.sessionUsergroup(session),
		Provider:      "oauth2",
		SID:           sessionID,
	}
	h.mu.RUnlock()

	if !usable {
		h.deleteSessionIfUnusable(sessionID)
		return nil, false
	}

	return user, true
}

func (h *OAuth2Handler) sessionUsergroup(session *oauth2Session) string {
	var providerConfig *config.OAuth2Provider
	if h.cfg != nil {
		providerConfig = h.cfg.AuthOAuth2Providers[session.providerName]
	}

	return h.computeUsergroup(&UserInfo{Usergroup: session.providerUsergroup}, providerConfig)
}

// sessionUsable is false once a session has expired, or once a config reload
// has removed the provider that the user logged in with.
func (h *OAuth2Handler) sessionUsable(session *oauth2Session) bool {
	return !sessionExpired(session, time.Now()) && h.providerConfigured(session.providerName)
}

func (h *OAuth2Handler) deleteSessionIfUnusable(sessionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	session, found := h.sessions[sessionID]
	if found && !h.sessionUsable(session) {
		delete(h.sessions, sessionID)
	}
}

// OnConfigReloaded ends the sessions of providers that the reloaded config no
// longer has. Doing it at the reload, rather than when a session is next used,
// means that adding a provider back does not bring its old sessions back.
func (h *OAuth2Handler) OnConfigReloaded() {
	h.mu.Lock()
	defer h.mu.Unlock()

	for sid, session := range h.sessions {
		if !h.providerConfigured(session.providerName) {
			delete(h.sessions, sid)
		}
	}
}

func (h *OAuth2Handler) RevokeSession(sid string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, sid)
}

func (h *OAuth2Handler) CheckUserFromOAuth2Cookie(context *authTypes.AuthCheckingContext) *authTypes.AuthenticatedUser {
	cookie, err := context.Request.Cookie(oauthSessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}

	user, found := h.lookupOAuth2UserBySession(cookie.Value)
	if !found {
		log.WithFields(log.Fields{
			"provider": "oauth2",
		}).Warnf("Stale OAuth2 session")
		return nil
	}
	return user
}

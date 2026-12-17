package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// OAuthService is Nando's own OAuth 2.1 authorization server, which lets a
// Connector get tokens for /mcp. It serves the metadata a Connector starts
// from under /.well-known/, and the OAuth endpoints under /oauth/.
type OAuthService struct {
	clients    model.OAuthClientsRepository
	requests   model.AuthorizationRequestsRepository
	connectors model.ConnectorsRepository
	codes      model.AuthorizationCodesRepository
	// apiURL is the API's own URL, https://api.<domain>: the issuer.
	apiURL string
	// consentURL is the web app's consent page, where the Owner approves a
	// Connector.
	consentURL string
	// toolsDescriptions returns what the Tools of Core and every Module let a
	// Connector do, for the consent page.
	toolsDescriptions func() []string
	now               func() time.Time
}

const (
	// maxClientNameLength is the most characters a Connector's name may have.
	maxClientNameLength = 100
	// maxRedirectURIs is the most redirect URIs a Connector may register.
	maxRedirectURIs = 10
	// maxRegistrationBytes caps a registration's body: anyone may register,
	// and each one is kept for a day.
	maxRegistrationBytes = 64 << 10
	// maxStateLength caps an authorization request's state, kept for its
	// lifetime. An S256 code challenge is always 43 characters.
	maxStateLength = 2048
	// unapprovedClientLifetime is how long a registration is kept before the
	// Owner approves a Connector for it.
	unapprovedClientLifetime = 24 * time.Hour
	// authorizationRequestLifetime is how long the Owner has to approve a
	// Connector on the consent page.
	authorizationRequestLifetime = 10 * time.Minute
	// authorizationCodeLifetime is how long an approved Connector has to
	// exchange its code for tokens.
	authorizationCodeLifetime = time.Minute
	// accessTokenLifetime is how long a Connector's access token works on /mcp.
	accessTokenLifetime = time.Hour
	// refreshTokenLifetime is how long a Connector's refresh token lasts
	// unused, the same as a Session.
	refreshTokenLifetime = sessionLifetime
)

// NewOAuth returns the OAuthService of the API at apiURL, whose consent page
// is on the web app at webURL, with now as its clock.
func NewOAuth(
	clients model.OAuthClientsRepository,
	requests model.AuthorizationRequestsRepository,
	connectors model.ConnectorsRepository,
	codes model.AuthorizationCodesRepository,
	apiURL, webURL string,
	toolsDescriptions func() []string,
	now func() time.Time,
) *OAuthService {
	return &OAuthService{
		clients:           clients,
		requests:          requests,
		connectors:        connectors,
		codes:             codes,
		apiURL:            apiURL,
		consentURL:        webURL + "/connect",
		toolsDescriptions: toolsDescriptions,
		now:               now,
	}
}

// Routes adds the metadata documents, the OAuth endpoints, and the consent
// page's routes under /auth/connect/ except approving, which needs a
// Passkey and so is the IdentityService's.
func (s *OAuthService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.protectedResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.authorizationServerMetadata)
	mux.HandleFunc("POST /oauth/register", s.register)
	mux.HandleFunc("GET /oauth/authorize", s.authorize)
	mux.HandleFunc("POST /oauth/token", s.token)
	mux.HandleFunc("GET /auth/connect/{request}", s.pendingRequest)
	mux.HandleFunc("POST /auth/connect/{request}/deny", s.deny)
}

// protectedResourceMetadata answers that /mcp takes tokens from this server.
func (s *OAuthService) protectedResourceMetadata(w http.ResponseWriter, _ *http.Request) {
	utils.WriteJSON(w, http.StatusOK, model.ProtectedResourceMetadataJSON{
		Resource:             s.apiURL + "/mcp",
		AuthorizationServers: []string{s.apiURL},
	})
}

// authorizationServerMetadata answers with this server's endpoints: public
// clients only, authorization codes with S256 PKCE, and refresh tokens.
func (s *OAuthService) authorizationServerMetadata(w http.ResponseWriter, _ *http.Request) {
	utils.WriteJSON(w, http.StatusOK, model.AuthorizationServerMetadataJSON{
		Issuer:                            s.apiURL,
		AuthorizationEndpoint:             s.apiURL + "/oauth/authorize",
		TokenEndpoint:                     s.apiURL + "/oauth/token",
		RegistrationEndpoint:              s.apiURL + "/oauth/register",
		ResponseTypesSupported:            []string{"code"},
		GrantTypesSupported:               []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:     []string{"S256"},
		TokenEndpointAuthMethodsSupported: []string{"none"},
	})
}

// register registers a Connector as a public client (RFC 7591): it never
// gets a client secret, whatever it asks for, since PKCE protects its codes.
func (s *OAuthService) register(w http.ResponseWriter, r *http.Request) {
	var metadata model.ClientMetadataJSON
	r.Body = http.MaxBytesReader(w, r.Body, maxRegistrationBytes)
	if err := json.NewDecoder(r.Body).Decode(&metadata); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body isn't client metadata")
		return
	}
	if len(metadata.RedirectURIs) == 0 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must list at least one URI")
		return
	}
	if len(metadata.RedirectURIs) > maxRedirectURIs {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata",
			fmt.Sprintf("redirect_uris must list at most %d URIs", maxRedirectURIs))
		return
	}
	for _, uri := range metadata.RedirectURIs {
		if err := checkRedirectURI(uri); err != nil {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
			return
		}
	}
	metadata.ClientName = strings.TrimSpace(metadata.ClientName)
	if metadata.ClientName == "" {
		first, _ := url.Parse(metadata.RedirectURIs[0])
		metadata.ClientName = first.Hostname()
	}
	if utf8.RuneCountInString(metadata.ClientName) > maxClientNameLength {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata",
			fmt.Sprintf("client_name must be at most %d characters", maxClientNameLength))
		return
	}
	if len(metadata.GrantTypes) == 0 {
		// Every Connector gets a refresh token, so the registration says so.
		metadata.GrantTypes = []string{"authorization_code", "refresh_token"}
	}
	for _, grant := range metadata.GrantTypes {
		if grant != "authorization_code" && grant != "refresh_token" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata",
				"grant_types may only be authorization_code and refresh_token")
			return
		}
	}
	if len(metadata.ResponseTypes) == 0 {
		metadata.ResponseTypes = []string{"code"}
	}
	if slices.ContainsFunc(metadata.ResponseTypes, func(t string) bool { return t != "code" }) {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "response_types may only be code")
		return
	}
	metadata.TokenEndpointAuthMethod = "none"
	now := s.now()
	expiresAt := now.Add(unapprovedClientLifetime)
	client := model.OAuthClient{
		ID:           rand.Text(),
		Name:         metadata.ClientName,
		RedirectURIs: metadata.RedirectURIs,
		CreatedAt:    now,
		ExpiresAt:    &expiresAt,
	}
	insertion := s.clients.Insert(r.Context(), client)
	if insertion.IsError() {
		utils.ServerError(w, insertion.Error())
		return
	}
	utils.WriteJSON(w, http.StatusCreated, model.ClientJSON{
		ClientID:           client.ID,
		ClientIDIssuedAt:   now.Unix(),
		ClientMetadataJSON: metadata,
	})
}

// authorize starts a Connector's authorization (RFC 6749 section 4.1.1, with
// PKCE): it keeps the request and sends the Owner's browser to the consent
// page. An unknown client or a redirect URI it didn't register is shown as a
// plain error, since redirecting there could hand the error to anyone; every
// other error is sent back to the Connector at its redirect URI.
func (s *OAuthService) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientRes := s.clients.FindByID(r.Context(), q.Get("client_id"), s.now())
	if clientRes.IsError() {
		if errors.Is(clientRes.Error(), utils.ErrNotFound) {
			http.Error(w, "this app isn't registered, or its registration has expired; connect it again", http.StatusBadRequest)
			return
		}
		utils.ServerError(w, clientRes.Error())
		return
	}
	client := clientRes.MustGet()
	redirectURI := q.Get("redirect_uri")
	if !isRegisteredRedirect(client.RedirectURIs, redirectURI) {
		http.Error(w, "redirect_uri isn't one this app registered", http.StatusBadRequest)
		return
	}
	state := q.Get("state")
	switch {
	case q.Get("response_type") == "":
		redirectError(w, r, redirectURI, "invalid_request", "response_type is required", state)
		return
	case q.Get("response_type") != "code":
		redirectError(w, r, redirectURI, "unsupported_response_type", "response_type must be code", state)
		return
	case len(q.Get("code_challenge")) != 43 || q.Get("code_challenge_method") != "S256":
		redirectError(w, r, redirectURI, "invalid_request", "a code_challenge with code_challenge_method S256 is required", state)
		return
	case state == "":
		redirectError(w, r, redirectURI, "invalid_request", "state is required", state)
		return
	case len(state) > maxStateLength:
		redirectError(w, r, redirectURI, "invalid_request", fmt.Sprintf("state must be at most %d bytes", maxStateLength), "")
		return
	}

	request := model.AuthorizationRequest{
		ID:            rand.Text(),
		ClientID:      client.ID,
		RedirectURI:   redirectURI,
		CodeChallenge: q.Get("code_challenge"),
		State:         state,
		ExpiresAt:     s.now().Add(authorizationRequestLifetime),
	}
	insertion := s.requests.Insert(r.Context(), request)
	if insertion.IsError() {
		utils.ServerError(w, insertion.Error())
		return
	}
	http.Redirect(w, r, s.consentURL+"?"+url.Values{"request": {request.ID}}.Encode(), http.StatusFound)
}

// requestError answers a consent page call for a request that isn't pending.
func requestError(w http.ResponseWriter, err error) {
	if errors.Is(err, utils.ErrNoRequest) || errors.Is(err, utils.ErrNotFound) {
		http.Error(w, "that request is unknown, already answered or expired; connect the app again", http.StatusNotFound)
		return
	}
	utils.ServerError(w, err)
}

// pendingRequest answers which app asks to become a Connector, for the
// consent page to show before the Owner approves it.
func (s *OAuthService) pendingRequest(w http.ResponseWriter, r *http.Request) {
	request := s.requests.FindByID(r.Context(), r.PathValue("request"), s.now())
	if request.IsError() {
		requestError(w, request.Error())
		return
	}
	client := s.clients.FindByID(r.Context(), request.MustGet().ClientID, s.now())
	if client.IsError() {
		requestError(w, client.Error())
		return
	}
	redirect, err := url.Parse(request.MustGet().RedirectURI)
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	utils.WriteJSON(w, http.StatusOK, model.AuthorizationRequestJSON{
		ClientName:        client.MustGet().Name,
		RedirectHost:      redirect.Hostname(),
		ToolsDescriptions: s.toolsDescriptions(),
	})
}

// findRequest returns the pending request with id, or utils.ErrNoRequest.
func (s *OAuthService) findRequest(ctx context.Context, id string) mo.Result[model.AuthorizationRequest] {
	request := s.requests.FindByID(ctx, id, s.now())
	if request.IsError() {
		if errors.Is(request.Error(), utils.ErrNotFound) {
			return mo.Err[model.AuthorizationRequest](utils.ErrNoRequest)
		}
		return mo.Err[model.AuthorizationRequest](request.Error())
	}
	return mo.Ok(request.MustGet())
}

// deny answers a request the Owner refused: the browser goes back to the
// Connector with access_denied.
func (s *OAuthService) deny(w http.ResponseWriter, r *http.Request) {
	request := s.requests.Take(r.Context(), r.PathValue("request"), s.now())
	if request.IsError() {
		requestError(w, request.Error())
		return
	}
	redirect, err := withQuery(
		request.MustGet().RedirectURI,
		url.Values{"error": {"access_denied"}, "state": {request.MustGet().State}},
	)
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	utils.WriteJSON(w, http.StatusOK, model.RedirectJSON{Redirect: redirect})
}

// approve answers a request the Owner approved with a Passkey: it creates the
// Connector, keeps its registration, and returns where to send the browser,
// the redirect URI with a single-use authorization code. It returns
// utils.ErrNoRequest if the request was answered or expired meanwhile.
func (s *OAuthService) approve(ctx context.Context, requestID string) mo.Result[string] {
	now := s.now()
	requestRes := s.requests.Take(ctx, requestID, now)
	if errors.Is(requestRes.Error(), utils.ErrNotFound) {
		return mo.Err[string](utils.ErrNoRequest)
	}
	if requestRes.IsError() {
		return mo.Err[string](requestRes.Error())
	}
	request := requestRes.MustGet()
	clientRes := s.clients.FindByID(ctx, request.ClientID, now)
	if errors.Is(clientRes.Error(), utils.ErrNotFound) {
		return mo.Err[string](utils.ErrNoRequest)
	}
	if clientRes.IsError() {
		return mo.Err[string](clientRes.Error())
	}
	client := clientRes.MustGet()
	connector := model.Connector{ID: rand.Text(), ClientID: client.ID, Name: client.Name, ApprovedAt: now}
	connectorRes := s.connectors.Insert(ctx, connector)
	if connectorRes.IsError() {
		return mo.Err[string](connectorRes.Error())
	}
	approveRes := s.clients.Approve(ctx, client.ID)
	if approveRes.IsError() {
		return mo.Err[string](approveRes.Error())
	}
	code := rand.Text()
	codeRes := s.codes.Insert(ctx, model.AuthorizationCode{
		Hash:          utils.Sha256Of(code),
		ConnectorID:   connector.ID,
		ClientID:      client.ID,
		RedirectURI:   request.RedirectURI,
		CodeChallenge: request.CodeChallenge,
		ExpiresAt:     now.Add(authorizationCodeLifetime),
	})
	if codeRes.IsError() {
		return mo.Err[string](codeRes.Error())
	}
	return mo.TupleToResult(withQuery(request.RedirectURI, url.Values{"code": {code}, "state": {request.State}}))
}

// token answers a Connector's token request (RFC 6749 section 3.2), never
// to be cached.
func (s *OAuthService) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the body isn't a form")
		return
	}
	switch grant := r.PostForm.Get("grant_type"); grant {
	case "authorization_code":
		s.exchangeCode(w, r)
	case "refresh_token":
		s.refreshTokens(w, r)
	case "":
		oauthError(w, http.StatusBadRequest, "invalid_request", "grant_type is required")
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
	}
}

// exchangeCode gives an approved Connector its first tokens for its
// authorization code (RFC 6749 section 4.1.3, with PKCE). Any attempt uses
// the code up, even a refused one, so a wrong code_verifier can't be retried.
// A code exchanged again may have been stolen, so its Connector is removed,
// with any tokens it got (RFC 6749 section 4.1.2).
func (s *OAuthService) exchangeCode(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	now := s.now()
	codeUse := s.codes.Use(r.Context(), utils.Sha256Of(form.Get("code")), now)
	if codeUse.IsError() {
		if errors.Is(codeUse.Error(), utils.ErrNotFound) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the code is unknown or expired")
			return
		}
		utils.ServerError(w, codeUse.Error())
		return
	}
	code := codeUse.MustGet()
	if code.UsedAt != nil {
		log.Printf("Connector %s removed: its authorization code was exchanged twice", code.ConnectorID)
		connectorRemoval := removeConnector(r.Context(), s.connectors, s.clients, code.ConnectorID, now)
		if connectorRemoval.IsError() {
			utils.ServerError(w, connectorRemoval.Error())
			return
		}
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the code was already used, so the Connector is removed; connect the app again")
		return
	}
	if form.Get("client_id") != code.ClientID || form.Get("redirect_uri") != code.RedirectURI {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the code was issued to another client or redirect_uri")
		return
	}
	if !pkceMatches(form.Get("code_verifier"), code.CodeChallenge) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "code_verifier doesn't match the code_challenge")
		return
	}
	s.issueTokens(w, now, func(tokens model.ConnectorTokens) error {
		return s.connectors.SetTokens(r.Context(), code.ConnectorID, tokens).Error()
	})
}

// refreshTokens gives a Connector new tokens for its refresh token (RFC 6749
// section 6), replacing both: the old refresh token is retired. A retired one
// used again may have been stolen, so its Connector is removed (OAuth 2.1
// section 4.3.1); so is one refreshed twice at once, as only the first
// rotates it.
func (s *OAuthService) refreshTokens(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	now := s.now()
	hash := utils.Sha256Of(form.Get("refresh_token"))
	connectorRes := s.connectors.FindByRefreshToken(r.Context(), hash)
	if connectorRes.IsError() {
		if errors.Is(connectorRes.Error(), utils.ErrNotFound) {
			s.refuseRefreshToken(w, r, hash)
			return
		}
		utils.ServerError(w, connectorRes.Error())
		return
	}
	connector := connectorRes.MustGet()
	if form.Get("client_id") != connector.ClientID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token was issued to another client")
		return
	}
	if !connector.Tokens.RefreshExpiresAt.After(now) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token expired unused; connect the app again")
		return
	}
	s.issueTokens(w, now, func(tokens model.ConnectorTokens) error {
		rotateRes := s.connectors.Rotate(r.Context(), connector.ID, hash, tokens)
		if rotateRes.IsError() {
			if errors.Is(rotateRes.Error(), utils.ErrNotFound) {
				if removeErr := s.removeReusedConnector(r.Context(), connector); removeErr != nil {
					return removeErr
				}
			}
		}
		return rotateRes.Error()
	})
}

// refuseRefreshToken answers a refresh token that isn't any Connector's
// current one. If it is a retired one, its Connector is removed, unless the
// answer to its refresh was lost (lostRefreshAnswer): then the Connector
// gets new tokens once more.
func (s *OAuthService) refuseRefreshToken(w http.ResponseWriter, r *http.Request, hash []byte) {
	connectorRes := s.connectors.FindByRetiredRefreshToken(r.Context(), hash)
	if connectorRes.IsError() {
		if errors.Is(connectorRes.Error(), utils.ErrNotFound) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token is unknown")
			return
		}
		utils.ServerError(w, connectorRes.Error())
		return
	}
	connector := connectorRes.MustGet()

	if r.PostForm.Get("client_id") == connector.ClientID && lostRefreshAnswer(connector, hash, s.now()) {
		log.Printf("Connector %s (%s) refreshed again: the answer to its last refresh was never used", connector.ID, connector.Name)
		s.issueTokens(w, s.now(), func(tokens model.ConnectorTokens) error {
			return s.connectors.Rotate(r.Context(), connector.ID, connector.Tokens.RefreshTokenHash, tokens).Error()
		})
		return
	}
	if err := s.removeReusedConnector(r.Context(), connector); err != nil {
		utils.ServerError(w, err)
		return
	}
	oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token was already used, so the Connector is removed; connect the app again")
}

// lostRefreshAnswer reports whether hash, a retired refresh token of
// connector, is sent again because the answer to its refresh never arrived,
// as when a Mac sleeps or its connection drops mid-request: it is the token
// retired last, and the tokens that replaced it, still current and
// unexpired at now, were never used. A thief who refreshed first and never
// used the tokens can't be told apart, but the tokens it got are retired
// here, so using them later removes the Connector.
func lostRefreshAnswer(connector model.Connector, hash []byte, now time.Time) bool {
	retired := connector.RetiredRefreshTokenHashes
	if len(retired) == 0 || !bytes.Equal(retired[len(retired)-1], hash) || !connector.Tokens.RefreshExpiresAt.After(now) {
		return false
	}
	issuedAt := connector.Tokens.AccessExpiresAt.Add(-accessTokenLifetime)
	return connector.LastUsedAt == nil || connector.LastUsedAt.Before(issuedAt)
}

// removeReusedConnector removes connector, whose refresh token was used twice.
func (s *OAuthService) removeReusedConnector(ctx context.Context, connector model.Connector) error {
	log.Printf("Connector %s (%s) removed: a refresh token was used twice", connector.ID, connector.Name)
	return removeConnector(ctx, s.connectors, s.clients, connector.ID, s.now()).Error()
}

// pkceMatches reports whether verifier is the one the S256 challenge was
// made from (RFC 7636 section 4.6).
func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

// issueTokens makes a new access token and refresh token, has save store
// them as a Connector's, and answers with them. If save finds no Connector to
// store them on, it was removed, and the request is refused.
func (s *OAuthService) issueTokens(w http.ResponseWriter, now time.Time, save func(model.ConnectorTokens) error) {
	access, refresh := rand.Text(), rand.Text()
	err := save(model.ConnectorTokens{
		AccessTokenHash:  utils.Sha256Of(access),
		AccessExpiresAt:  now.Add(accessTokenLifetime),
		RefreshTokenHash: utils.Sha256Of(refresh),
		RefreshExpiresAt: now.Add(refreshTokenLifetime),
	})
	if errors.Is(err, utils.ErrNotFound) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the Connector has been removed; connect the app again")
		return
	}
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	utils.WriteJSON(w, http.StatusOK, model.TokenJSON{
		AccessToken:  access,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenLifetime / time.Second),
		RefreshToken: refresh,
	})
}

// withQuery is uri with params added to its query.
func withQuery(uri string, params url.Values) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for key, values := range params {
		q[key] = values
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// redirectError sends the browser back to a trusted redirectURI with an OAuth
// error and the Connector's state, if it sent one.
func redirectError(w http.ResponseWriter, r *http.Request, redirectURI, code, description, state string) {
	params := url.Values{"error": {code}, "error_description": {description}}
	if state != "" {
		params.Set("state", state)
	}
	redirect, err := withQuery(redirectURI, params)
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	http.Redirect(w, r, redirect, http.StatusFound)
}

// isRegisteredRedirect reports whether uri is one of the registered redirect
// URIs. A loopback one matches on any port (RFC 8252 section 7.3), since a
// local app listens on whichever port is free each time it runs.
func isRegisteredRedirect(registered []string, uri string) bool {
	if slices.Contains(registered, uri) {
		return true
	}
	portless := withoutLoopbackPort(uri)
	if portless == "" {
		return false
	}
	return slices.ContainsFunc(registered, func(r string) bool { return withoutLoopbackPort(r) == portless })
}

// withoutLoopbackPort is uri without its port if it is an http: loopback
// URI, or "" if it isn't one.
func withoutLoopbackPort(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return ""
	}
	u.Host = u.Hostname()
	return u.String()
}

// isLoopback reports whether host is one of the loopback names a local app
// may be sent back to over plain http:.
func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1"
}

// checkRedirectURI accepts a https: URL, or plain http: to localhost or
// 127.0.0.1 on any port, where a local app such as Claude Code listens. It
// refuses a fragment or user info, as an authorization code must reach only
// the registered page.
func checkRedirectURI(uri string) error {
	u, err := url.Parse(uri)
	switch {
	case err != nil || u.Host == "" || u.Hostname() == "":
		return fmt.Errorf("redirect URI %q is not an absolute URL", uri)
	case u.Fragment != "" || strings.Contains(uri, "#"):
		return fmt.Errorf("redirect URI %q must not have a fragment", uri)
	case u.User != nil:
		return fmt.Errorf("redirect URI %q must not have user info", uri)
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && isLoopback(u.Hostname()):
		return nil
	default:
		return fmt.Errorf("redirect URI %q must be https:, or http: to localhost or 127.0.0.1", uri)
	}
}

// oauthError answers an OAuth error.
func oauthError(w http.ResponseWriter, status int, code, description string) {
	utils.WriteJSON(w, status, model.OAuthErrorJSON{Error: code, ErrorDescription: description})
}

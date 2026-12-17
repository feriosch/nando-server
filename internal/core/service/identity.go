package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

const (
	enrollmentCodeLifetime = 15 * time.Minute
	// ceremonyTimeout is how long the Owner has to answer the Face ID prompt.
	ceremonyTimeout = 5 * time.Minute
	// enrollmentCodeAlphabet has 32 symbols, leaving out I, L, O and U, which
	// are easily misread.
	enrollmentCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	// signInRefused is the answer to every refused Passkey, so a copied Passkey
	// isn't told what gave it away.
	signInRefused = "that passkey is unknown or could not be verified"
)

// IdentityService checks it is the Owner, with a Passkey, under /auth/:
// registering a Passkey with an Enrollment Code and signing in, which both
// end by having the SessionsService start a Session, and approving a
// Connector, which ends by having the OAuthService create it.
type IdentityService struct {
	enrollmentCodes model.EnrollmentCodesRepository
	ceremonies      model.CeremoniesRepository
	passkeys        model.PasskeysRepository
	sessions        *SessionsService
	oauth           *OAuthService
	syncKeys        *SyncKeysService
	webauthn        *webauthn.WebAuthn
	now             func() time.Time
}

// NewIdentity returns the IdentityService for Passkeys of domain, used from
// origins, with now as its clock.
func NewIdentity(
	enrollmentCodes model.EnrollmentCodesRepository,
	ceremonies model.CeremoniesRepository,
	passkeys model.PasskeysRepository,
	sessions *SessionsService,
	oauth *OAuthService,
	syncKeys *SyncKeysService,
	domain string,
	origins []string,
	now func() time.Time,
) (*IdentityService, error) {
	relyingParty, err := webauthn.New(&webauthn.Config{
		RPID:          domain,
		RPDisplayName: "Nando",
		RPOrigins:     origins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTimeout},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTimeout},
		},
	})
	if err != nil {
		return nil, err
	}
	return &IdentityService{
		enrollmentCodes: enrollmentCodes,
		ceremonies:      ceremonies,
		passkeys:        passkeys,
		sessions:        sessions,
		oauth:           oauth,
		syncKeys:        syncKeys,
		webauthn:        relyingParty,
		now:             now,
	}, nil
}

// Routes adds the signing-in and Connector-approving routes to mux, under /auth/.
func (s *IdentityService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register/begin", s.beginRegistration)
	mux.HandleFunc("POST /auth/register/finish", s.finishRegistration)
	mux.HandleFunc("POST /auth/signin/begin", s.beginSignIn)
	mux.HandleFunc("POST /auth/signin/finish", s.finishSignIn)
	mux.HandleFunc("POST /auth/connect/{request}/begin", s.beginApproval)
	mux.HandleFunc("POST /auth/connect/{request}/finish", s.finishApproval)
	mux.HandleFunc("POST /api/sync-keys/begin", s.beginSyncKey)
	mux.HandleFunc("POST /api/sync-keys/finish", s.finishSyncKey)
}

// IssueEnrollmentCode stores and returns a new Enrollment Code.
func (s *IdentityService) IssueEnrollmentCode(ctx context.Context) mo.Result[string] {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = enrollmentCodeAlphabet[int(b[i])%len(enrollmentCodeAlphabet)]
	}
	code := string(b[:5]) + "-" + string(b[5:])
	insertionRes := s.enrollmentCodes.Insert(ctx, model.EnrollmentCode{
		Hash:      utils.Sha256Of(code),
		ExpiresAt: s.now().Add(enrollmentCodeLifetime),
	})
	if insertionRes.IsError() {
		return mo.Err[string](insertionRes.Error())
	}
	return mo.Ok(code)
}

// owner is the Owner as go-webauthn sees them. There is only one, so the user
// handle is fixed.
type owner struct {
	credentials []webauthn.Credential
}

func (owner) WebAuthnID() []byte                           { return []byte("owner") }
func (owner) WebAuthnName() string                         { return "Nando" }
func (owner) WebAuthnDisplayName() string                  { return "Nando" }
func (o owner) WebAuthnCredentials() []webauthn.Credential { return o.credentials }

// beginRegistration answers {"code": "..."} with the options for
// navigator.credentials.create, if the code is a valid Enrollment Code.
func (s *IdentityService) beginRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `body must be {"code": "..."}`, http.StatusBadRequest)
		return
	}
	codeHash := utils.Sha256Of(req.Code)
	findRes := s.enrollmentCodes.Find(r.Context(), codeHash, s.now())
	if findRes.IsError() {
		enrollmentCodeError(w, findRes.Error())
		return
	}

	// Excluding the Owner's Passkeys stops a device that already has one from
	// silently replacing it, which would leave the old one listed but unusable.
	o := s.loadOwner(r.Context())
	if o.IsError() {
		utils.ServerError(w, o.Error())
		return
	}
	exclusions := webauthn.Credentials(o.MustGet().credentials).CredentialDescriptors()
	creation, sessionData, err := s.webauthn.BeginRegistration(o.MustGet(), webauthn.WithExclusions(exclusions))
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	ceremonyBeginning := s.beginCeremony(r.Context(), sessionData, model.Ceremony{EnrollmentCodeHash: codeHash})
	if ceremonyBeginning.IsError() {
		utils.ServerError(w, ceremonyBeginning.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, creation)
}

// finishRegistration stores the new Passkey from navigator.credentials.create,
// uses up the Enrollment Code and starts a Session.
func (s *IdentityService) finishRegistration(w http.ResponseWriter, r *http.Request) {
	parsed, err := protocol.ParseCredentialCreationResponseBody(r.Body)
	if err != nil {
		http.Error(w, "body must be a PublicKeyCredential", http.StatusBadRequest)
		return
	}
	ceremonyRes := s.takeCeremony(r.Context(), parsed.Response.CollectedClientData.Challenge)
	if ceremonyRes.IsError() {
		ceremonyError(w, ceremonyRes.Error(), http.StatusUnauthorized)
		return
	}
	ceremony := ceremonyRes.MustGet()
	if ceremony.EnrollmentCodeHash == nil {
		http.Error(w, "that challenge was not for a registration", http.StatusBadRequest)
		return
	}
	credential, err := s.webauthn.CreateCredential(owner{}, ceremony.state, parsed)
	if err != nil {
		http.Error(w, "the passkey could not be verified", http.StatusUnauthorized)
		return
	}

	stored, err := json.Marshal(credential)
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	insertion := s.passkeys.Insert(r.Context(), model.Passkey{ID: credential.ID, Credential: stored, CreatedAt: s.now()})
	if insertion.IsError() {
		utils.ServerError(w, insertion.Error())
		return
	}
	// The code is used up only once the Passkey is stored, so a canceled
	// Face ID prompt or a failed insert doesn't waste it. If another
	// registration used it first, this Passkey is taken back out.
	use := s.enrollmentCodes.Use(r.Context(), ceremony.EnrollmentCodeHash, s.now())
	if use.IsError() {
		deletion := s.passkeys.Delete(r.Context(), credential.ID)
		if deletion.IsError() {
			utils.ServerError(w, errors.Join(use.Error(), deletion.Error()))
			return
		}
		enrollmentCodeError(w, use.Error())
		return
	}
	sessionStart := s.sessions.startSession(w, r)
	if sessionStart.IsError() {
		utils.ServerError(w, sessionStart.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// beginSignIn answers with the options for navigator.credentials.get, letting
// the Owner pick any of their Passkeys.
func (s *IdentityService) beginSignIn(w http.ResponseWriter, r *http.Request) {
	assertion, sessionData, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	ceremonyBeginning := s.beginCeremony(r.Context(), sessionData, model.Ceremony{})
	if ceremonyBeginning.IsError() {
		utils.ServerError(w, ceremonyBeginning.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, assertion)
}

// finishSignIn checks the Passkey's answer from navigator.credentials.get
// and starts a Session.
func (s *IdentityService) finishSignIn(w http.ResponseWriter, r *http.Request) {
	parsed, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		http.Error(w, "body must be a PublicKeyCredential", http.StatusBadRequest)
		return
	}
	ceremonyRes := s.takeCeremony(r.Context(), parsed.Response.CollectedClientData.Challenge)
	if ceremonyRes.IsError() {
		ceremonyError(w, ceremonyRes.Error(), http.StatusUnauthorized)
		return
	}
	ceremony := ceremonyRes.MustGet()
	if ceremony.EnrollmentCodeHash != nil || ceremony.AuthorizationRequestID != "" || ceremony.SyncKeyName != "" {
		http.Error(w, "that challenge was not for a sign-in", http.StatusBadRequest)
		return
	}
	if !s.checkPasskey(w, r, parsed, ceremony.state) {
		return
	}
	sessionStart := s.sessions.startSession(w, r)
	if sessionStart.IsError() {
		utils.ServerError(w, sessionStart.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// beginApproval answers with the options for navigator.credentials.get, for
// the Owner to approve the pending request in the path with any of their
// Passkeys. A Session is never enough to approve a Connector.
func (s *IdentityService) beginApproval(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("request")
	requestRes := s.oauth.findRequest(r.Context(), requestID)
	if requestRes.IsError() {
		requestError(w, requestRes.Error())
		return
	}
	assertion, sessionData, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	ceremonyBeginning := s.beginCeremony(r.Context(), sessionData, model.Ceremony{AuthorizationRequestID: requestID})
	if ceremonyBeginning.IsError() {
		utils.ServerError(w, ceremonyBeginning.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, assertion)
}

// finishApproval checks the Passkey's answer from navigator.credentials.get
// and has the OAuthService create the Connector, answering where to send the
// browser: back to the Connector with its authorization code.
func (s *IdentityService) finishApproval(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("request")
	parsed, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		http.Error(w, "body must be a PublicKeyCredential", http.StatusBadRequest)
		return
	}
	ceremonyRes := s.takeCeremony(r.Context(), parsed.Response.CollectedClientData.Challenge)
	if ceremonyRes.IsError() {
		ceremonyError(w, ceremonyRes.Error(), http.StatusUnauthorized)
		return
	}
	ceremony := ceremonyRes.MustGet()
	if ceremony.AuthorizationRequestID != requestID {
		http.Error(w, "that challenge was not for approving this Connector", http.StatusBadRequest)
		return
	}
	if !s.checkPasskey(w, r, parsed, ceremony.state) {
		return
	}
	redirectRes := s.oauth.approve(r.Context(), requestID)
	if redirectRes.IsError() {
		requestError(w, redirectRes.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, model.RedirectJSON{Redirect: redirectRes.MustGet()})
}

// beginSyncKey answers with the options for navigator.credentials.get, for
// the Owner to approve creating a Sync Key with the name in the body. A
// Session is never enough to create one.
func (s *IdentityService) beginSyncKey(w http.ResponseWriter, r *http.Request) {
	var body model.SyncKeyNameJSON
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "body must be {\"name\": ...}", http.StatusBadRequest)
		return
	}
	nameRes := syncKeyName(body.Name)
	if nameRes.IsError() {
		http.Error(w, nameRes.Error().Error(), http.StatusBadRequest)
		return
	}
	assertion, sessionData, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		utils.ServerError(w, err)
		return
	}
	ceremonyBeginning := s.beginCeremony(r.Context(), sessionData, model.Ceremony{SyncKeyName: nameRes.MustGet()})
	if ceremonyBeginning.IsError() {
		utils.ServerError(w, ceremonyBeginning.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, assertion)
}

// finishSyncKey checks the Passkey's answer from navigator.credentials.get
// and creates the Sync Key, answering it with its key, which is never
// answered again.
func (s *IdentityService) finishSyncKey(w http.ResponseWriter, r *http.Request) {
	parsed, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		http.Error(w, "body must be a PublicKeyCredential", http.StatusBadRequest)
		return
	}
	ceremonyRes := s.takeCeremony(r.Context(), parsed.Response.CollectedClientData.Challenge)
	if ceremonyRes.IsError() {
		ceremonyError(w, ceremonyRes.Error(), http.StatusForbidden)
		return
	}
	ceremony := ceremonyRes.MustGet()
	if ceremony.SyncKeyName == "" {
		http.Error(w, "that challenge was not for creating a Sync Key", http.StatusBadRequest)
		return
	}
	// 403, not 401: this is under /api/, where the web app takes a 401 for a
	// lost Session and signs the Owner out.
	if !s.checkPasskeyAs(w, r, parsed, ceremony.state, http.StatusForbidden) {
		return
	}
	creation := s.syncKeys.create(r.Context(), ceremony.SyncKeyName)
	if creation.IsError() {
		utils.ServerError(w, creation.Error())
		return
	}
	utils.WriteJSON(w, http.StatusCreated, creation.MustGet())
}

// checkPasskey checks the Passkey's answer to a sign-in or approval ceremony
// and saves its new sign count. If the Passkey is refused, it answers r with
// 401 and returns false.
func (s *IdentityService) checkPasskey(
	w http.ResponseWriter,
	r *http.Request,
	parsed *protocol.ParsedCredentialAssertionData,
	sessionData webauthn.SessionData,
) bool {
	return s.checkPasskeyAs(w, r, parsed, sessionData, http.StatusUnauthorized)
}

// checkPasskeyAs is checkPasskey answering a refused Passkey with status. A
// Sync Key creation uses it with 403, since it is under /api/, where a 401
// signs the Owner out.
func (s *IdentityService) checkPasskeyAs(
	w http.ResponseWriter,
	r *http.Request,
	parsed *protocol.ParsedCredentialAssertionData,
	sessionData webauthn.SessionData,
	refused int,
) bool {
	var passkey model.Passkey
	_, credential, err := s.webauthn.ValidatePasskeyLogin(s.findOwner(r.Context(), &passkey), sessionData, parsed)
	if err != nil {
		http.Error(w, signInRefused, refused)
		return false
	}
	// A sign count that didn't go up means another copy of the Passkey may
	// exist. Synced Passkeys always report 0, which never sets this, so it
	// guards hardware security keys.
	if credential.Authenticator.CloneWarning {
		log.Printf("passkey refused: passkey %x reported sign count %d, not above the stored %d; it may have been copied",
			credential.ID, parsed.Response.AuthenticatorData.Counter, credential.Authenticator.SignCount)
		http.Error(w, signInRefused, refused)
		return false
	}
	stored, err := json.Marshal(credential)
	if err != nil {
		utils.ServerError(w, err)
		return false
	}
	// Saved only if unchanged since it was read: of two sign-ins checked
	// against the same sign count, only the first counts, and a Passkey
	// deleted meanwhile can't sign in.
	updateRes := s.passkeys.Update(r.Context(), passkey.ID, passkey.Credential, stored)
	if updateRes.IsError() {
		if errors.Is(updateRes.Error(), utils.ErrNotFound) {
			log.Printf("passkey refused: passkey %x was deleted or used again meanwhile", passkey.ID)
			http.Error(w, signInRefused, refused)
		} else {
			utils.ServerError(w, updateRes.Error())
		}
		return false
	}
	return true
}

// findOwner finds the Owner by the Passkey they signed in with, keeping that
// Passkey as it was stored in found.
func (s *IdentityService) findOwner(ctx context.Context, found *model.Passkey) webauthn.DiscoverableUserHandler {
	return func(rawID, userHandle []byte) (webauthn.User, error) {
		passkey := s.passkeys.FindByID(ctx, rawID)
		if passkey.IsError() {
			return nil, passkey.Error()
		}
		*found = passkey.MustGet()
		credential := credentialOf(passkey.MustGet())
		if credential.IsError() {
			return nil, credential.Error()
		}
		return owner{credentials: []webauthn.Credential{credential.MustGet()}}, nil
	}
}

// loadOwner returns the Owner with all their Passkeys.
func (s *IdentityService) loadOwner(ctx context.Context) mo.Result[owner] {
	passkeys := s.passkeys.List(ctx)
	if passkeys.IsError() {
		return mo.Err[owner](passkeys.Error())
	}
	var o owner
	for _, passkey := range passkeys.MustGet() {
		credential := credentialOf(passkey)
		if credential.IsError() {
			return mo.Err[owner](credential.Error())
		}
		o.credentials = append(o.credentials, credential.MustGet())
	}
	return mo.Ok(o)
}

func credentialOf(passkey model.Passkey) mo.Result[webauthn.Credential] {
	var credential webauthn.Credential
	if err := json.Unmarshal(passkey.Credential, &credential); err != nil {
		return mo.Errf[webauthn.Credential]("passkey %x: %w", passkey.ID, err)
	}
	return mo.Ok(credential)
}

func enrollmentCodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, utils.ErrNotFound) {
		http.Error(w, "that Enrollment Code is unknown, used or expired", http.StatusUnauthorized)
		return
	}
	utils.ServerError(w, err)
}

// beginCeremony keeps sessionData, go-webauthn's state, until the ceremony's
// finish request, with what the ceremony is for set in purpose: the
// Enrollment Code of a registration, the pending request of an approval, the
// name of a Sync Key creation, or none of them for a sign-in.
func (s *IdentityService) beginCeremony(ctx context.Context, sessionData *webauthn.SessionData, purpose model.Ceremony) mo.Result[bool] {
	stored, err := json.Marshal(sessionData)
	if err != nil {
		return mo.Err[bool](err)
	}
	purpose.Challenge = sessionData.Challenge
	purpose.SessionData = stored
	purpose.ExpiresAt = s.now().Add(ceremonyTimeout)
	return s.ceremonies.Insert(ctx, purpose)
}

// begunCeremony is a ceremony with go-webauthn's state decoded.
type begunCeremony struct {
	model.Ceremony
	state webauthn.SessionData
}

// takeCeremony ends the ceremony with this challenge, so it can finish only once.
func (s *IdentityService) takeCeremony(ctx context.Context, challenge string) mo.Result[begunCeremony] {
	ceremony := s.ceremonies.Take(ctx, challenge, s.now())
	if errors.Is(ceremony.Error(), utils.ErrNotFound) {
		return mo.Err[begunCeremony](utils.ErrNoCeremony)
	}
	if ceremony.IsError() {
		return mo.Err[begunCeremony](ceremony.Error())
	}
	begun := begunCeremony{Ceremony: ceremony.MustGet()}
	if err := json.Unmarshal(begun.SessionData, &begun.state); err != nil {
		return mo.Errf[begunCeremony]("ceremony %s: %w", challenge, err)
	}
	return mo.Ok(begun)
}

// ceremonyError answers a missing ceremony with status.
func ceremonyError(w http.ResponseWriter, err error, status int) {
	if errors.Is(err, utils.ErrNoCeremony) {
		http.Error(w, "that challenge is unknown, used or expired; start again", status)
		return
	}
	utils.ServerError(w, err)
}

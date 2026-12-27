package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

// VaultItemDTO is the strictly redacted metadata view of a vault item.
// It never carries passwords, private keys, environment values, or TOTP secrets.
type VaultItemDTO struct {
	ID                  string   `json:"id"`
	Kind                string   `json:"kind"`
	Subtype             string   `json:"subtype"`
	Subkind             string   `json:"subkind,omitempty"`
	Title               string   `json:"title"`
	Username            string   `json:"username"`
	URL                 string   `json:"url"`
	Hosts               []string `json:"hosts"`
	TargetNodeID        string   `json:"targetNodeId"`
	HasTOTP             bool     `json:"hasTotp"`
	HasNote             bool     `json:"hasNote,omitempty"`
	HasRecoveryCodes    bool     `json:"hasRecoveryCodes,omitempty"`
	OTPType             string   `json:"otpType,omitempty"`
	PasskeyRPID         string   `json:"passkeyRpId,omitempty"`
	PasskeyCredentialID string   `json:"passkeyCredentialId,omitempty"`
	PasskeyUserHandle   string   `json:"passkeyUserHandle,omitempty"`
	ExternalSource      string   `json:"externalSource,omitempty"`
	Tags                []string `json:"tags,omitempty"`
	SSHHost             string   `json:"sshHost,omitempty"`
	SSHPort             int      `json:"sshPort,omitempty"`
	EnvKeys             []string `json:"envKeys,omitempty"`
	CardBrand           string   `json:"cardBrand,omitempty"`
	CardLast4           string   `json:"cardLast4,omitempty"`
	CardExpMonth        int      `json:"cardExpMonth,omitempty"`
	CardExpYear         int      `json:"cardExpYear,omitempty"`
	CardNickname        string   `json:"cardNickname,omitempty"`
	BillingAddressID    string   `json:"billingAddressId,omitempty"`
	HasCVV              bool     `json:"hasCvv,omitempty"`
	BankName            string   `json:"bankName,omitempty"`
	AccountType         string   `json:"accountType,omitempty"`
	AccountLast4        string   `json:"accountLast4,omitempty"`
	AddrLabel           string   `json:"addrLabel,omitempty"`
	AddrCitySummary     string   `json:"addrCitySummary,omitempty"`
	Note                string   `json:"note,omitempty"`
	UpdatedAt           string   `json:"updatedAt"`
}

var emptyStringSlice = []string{}

func toVaultItemDTO(it vault.ItemSummary) VaultItemDTO {
	hosts := it.Hosts
	if hosts == nil {
		hosts = emptyStringSlice
	}
	return VaultItemDTO{
		ID:                  it.ID,
		Kind:                it.Kind,
		Subtype:             it.Subkind,
		Subkind:             it.Subkind,
		Title:               it.Title,
		Username:            it.Username,
		URL:                 it.URL,
		Hosts:               hosts,
		TargetNodeID:        it.TargetNodeID,
		HasTOTP:             it.HasTOTP,
		HasNote:             it.HasNote,
		HasRecoveryCodes:    it.HasRecoveryCodes,
		OTPType:             it.OTPType,
		PasskeyRPID:         it.PasskeyRPID,
		PasskeyCredentialID: it.PasskeyCredentialID,
		PasskeyUserHandle:   it.PasskeyUserHandle,
		ExternalSource:      it.ExternalSource,
		Tags:                it.Tags,
		SSHHost:             it.SSHHost,
		SSHPort:             it.SSHPort,
		EnvKeys:             it.EnvKeys,
		CardBrand:           it.CardBrand,
		CardLast4:           it.CardLast4,
		CardExpMonth:        it.CardExpMonth,
		CardExpYear:         it.CardExpYear,
		CardNickname:        it.CardNickname,
		BillingAddressID:    it.BillingAddressID,
		HasCVV:              it.HasCVV,
		BankName:            it.BankName,
		AccountType:         it.AccountType,
		AccountLast4:        it.AccountLast4,
		AddrLabel:           it.AddrLabel,
		AddrCitySummary:     it.AddrCitySummary,
		UpdatedAt:           it.UpdatedAt,
	}
}

type createVaultItemRequest struct {
	ID           string            `json:"id,omitempty"`
	Kind         string            `json:"kind"`
	Subtype      string            `json:"subtype,omitempty"`
	Subkind      string            `json:"subkind,omitempty"`
	Title        string            `json:"title"`
	URL          string            `json:"url,omitempty"`
	Hosts        []string          `json:"hosts,omitempty"`
	Username     string            `json:"username,omitempty"`
	Password     *string           `json:"password,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	GenerateSSH  bool              `json:"generateSsh,omitempty"`
	PrivateKey   *string           `json:"privateKey,omitempty"`
	Passphrase   *string           `json:"passphrase,omitempty"`
	SSHHost      string            `json:"sshHost,omitempty"`
	SSHPort      int               `json:"sshPort,omitempty"`
	TOTPSecret   *string           `json:"totpSecret,omitempty"`
	Note         *string           `json:"note,omitempty"`
	TargetNodeID     string            `json:"targetNodeId,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	PAN              *string           `json:"pan,omitempty"`
	Cardholder       *string           `json:"cardholder,omitempty"`
	ExpMonth         *int              `json:"expMonth,omitempty"`
	ExpYear          *int              `json:"expYear,omitempty"`
	CVV              *string           `json:"cvv,omitempty"`
	CardPIN          *string           `json:"cardPin,omitempty"`
	SkipLuhn         bool              `json:"skipLuhn,omitempty"`
	CardNickname     *string           `json:"cardNickname,omitempty"`
	BillingAddressID *string           `json:"billingAddressId,omitempty"`
	BankName         *string           `json:"bankName,omitempty"`
	AccountType      *string           `json:"accountType,omitempty"`
	AccountHolder    *string           `json:"accountHolder,omitempty"`
	AccountNumber    *string           `json:"accountNumber,omitempty"`
	RoutingNumber    *string           `json:"routingNumber,omitempty"`
	SwiftBIC         *string           `json:"swiftBic,omitempty"`
	IBAN             *string           `json:"iban,omitempty"`
	Branch           *string           `json:"branch,omitempty"`
	AddrLabel        *string           `json:"addrLabel,omitempty"`
	Recipient        *string           `json:"recipient,omitempty"`
	Line1            *string           `json:"line1,omitempty"`
	Line2            *string           `json:"line2,omitempty"`
	City             *string           `json:"city,omitempty"`
	StateProvince    *string           `json:"stateProvince,omitempty"`
	PostalCode       *string           `json:"postalCode,omitempty"`
	Country          *string           `json:"country,omitempty"`
	Phone            *string           `json:"phone,omitempty"`
	Email            *string           `json:"email,omitempty"`
}

func (s *Server) proxyVaultToPebble(w http.ResponseWriter, r *http.Request) bool {
	if s.pebbleClient == nil {
		return false
	}
	return s.pebbleClient.ProxyVaultRequest(w, r) == nil
}

type vaultItemsListResponse struct {
	Items []VaultItemDTO `json:"items"`
}

func (s *Server) invalidateVaultCaches() {
	s.vaultItemsCache.Store(nil)
	s.vaultStatusCache.Store(nil)
	s.bootstrapCache.Store(nil)
	s.diagnosticsCache.Store(nil)
}

var vaultItemsJSONBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 2048)
		return &b
	},
}

func appendJSONStringSlice(dst []byte, vals []string) []byte {
	dst = append(dst, '[')
	for i, s := range vals {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendJSONString(dst, s)
	}
	return append(dst, ']')
}

func appendVaultItemSummaryJSON(dst []byte, it *vault.ItemSummary) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, it.ID)
	dst = append(dst, `,"kind":`...)
	dst = appendJSONString(dst, it.Kind)
	dst = append(dst, `,"subtype":`...)
	dst = appendJSONString(dst, it.Subkind)
	if it.Subkind != "" {
		dst = append(dst, `,"subkind":`...)
		dst = appendJSONString(dst, it.Subkind)
	}
	dst = append(dst, `,"title":`...)
	dst = appendJSONString(dst, it.Title)
	dst = append(dst, `,"username":`...)
	dst = appendJSONString(dst, it.Username)
	dst = append(dst, `,"url":`...)
	dst = appendJSONString(dst, it.URL)
	dst = append(dst, `,"hosts":`...)
	dst = appendJSONStringSlice(dst, it.Hosts)
	dst = append(dst, `,"targetNodeId":`...)
	dst = appendJSONString(dst, it.TargetNodeID)
	dst = append(dst, `,"hasTotp":`...)
	dst = strconv.AppendBool(dst, it.HasTOTP)
	if it.HasNote {
		dst = append(dst, `,"hasNote":true`...)
	}
	if it.HasRecoveryCodes {
		dst = append(dst, `,"hasRecoveryCodes":true`...)
	}
	if it.OTPType != "" {
		dst = append(dst, `,"otpType":`...)
		dst = appendJSONString(dst, it.OTPType)
	}
	if it.PasskeyRPID != "" {
		dst = append(dst, `,"passkeyRpId":`...)
		dst = appendJSONString(dst, it.PasskeyRPID)
	}
	if it.PasskeyCredentialID != "" {
		dst = append(dst, `,"passkeyCredentialId":`...)
		dst = appendJSONString(dst, it.PasskeyCredentialID)
	}
	if it.PasskeyUserHandle != "" {
		dst = append(dst, `,"passkeyUserHandle":`...)
		dst = appendJSONString(dst, it.PasskeyUserHandle)
	}
	if it.ExternalSource != "" {
		dst = append(dst, `,"externalSource":`...)
		dst = appendJSONString(dst, it.ExternalSource)
	}
	if len(it.Tags) > 0 {
		dst = append(dst, `,"tags":`...)
		dst = appendJSONStringSlice(dst, it.Tags)
	}
	if it.SSHHost != "" {
		dst = append(dst, `,"sshHost":`...)
		dst = appendJSONString(dst, it.SSHHost)
	}
	if it.SSHPort != 0 {
		dst = append(dst, `,"sshPort":`...)
		dst = strconv.AppendInt(dst, int64(it.SSHPort), 10)
	}
	if len(it.EnvKeys) > 0 {
		dst = append(dst, `,"envKeys":`...)
		dst = appendJSONStringSlice(dst, it.EnvKeys)
	}
	if it.CardBrand != "" {
		dst = append(dst, `,"cardBrand":`...)
		dst = appendJSONString(dst, it.CardBrand)
	}
	if it.CardLast4 != "" {
		dst = append(dst, `,"cardLast4":`...)
		dst = appendJSONString(dst, it.CardLast4)
	}
	if it.CardExpMonth != 0 {
		dst = append(dst, `,"cardExpMonth":`...)
		dst = strconv.AppendInt(dst, int64(it.CardExpMonth), 10)
	}
	if it.CardExpYear != 0 {
		dst = append(dst, `,"cardExpYear":`...)
		dst = strconv.AppendInt(dst, int64(it.CardExpYear), 10)
	}
	if it.CardNickname != "" {
		dst = append(dst, `,"cardNickname":`...)
		dst = appendJSONString(dst, it.CardNickname)
	}
	if it.BillingAddressID != "" {
		dst = append(dst, `,"billingAddressId":`...)
		dst = appendJSONString(dst, it.BillingAddressID)
	}
	if it.HasCVV {
		dst = append(dst, `,"hasCvv":true`...)
	}
	if it.BankName != "" {
		dst = append(dst, `,"bankName":`...)
		dst = appendJSONString(dst, it.BankName)
	}
	if it.AccountType != "" {
		dst = append(dst, `,"accountType":`...)
		dst = appendJSONString(dst, it.AccountType)
	}
	if it.AccountLast4 != "" {
		dst = append(dst, `,"accountLast4":`...)
		dst = appendJSONString(dst, it.AccountLast4)
	}
	if it.AddrLabel != "" {
		dst = append(dst, `,"addrLabel":`...)
		dst = appendJSONString(dst, it.AddrLabel)
	}
	if it.AddrCitySummary != "" {
		dst = append(dst, `,"addrCitySummary":`...)
		dst = appendJSONString(dst, it.AddrCitySummary)
	}
	dst = append(dst, `,"updatedAt":`...)
	dst = appendJSONString(dst, it.UpdatedAt)
	return append(dst, '}')
}

func appendVaultItemsListJSON(dst []byte, items []vault.ItemSummary) []byte {
	dst = append(dst, `{"items":[`...)
	for i := range items {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendVaultItemSummaryJSON(dst, &items[i])
	}
	return append(dst, "]}\n"...)
}

func (s *Server) loadVaultItemsCached() (*cachedVaultItems, error) {
	now := time.Now().UnixNano()
	if snap := s.vaultItemsCache.Load(); snap != nil && now < snap.expiresAt {
		return snap, nil
	}
	return s.vaultItemsFlight.Do("vault-items", func() (*cachedVaultItems, error) {
		if snap := s.vaultItemsCache.Load(); snap != nil && time.Now().UnixNano() < snap.expiresAt {
			return snap, nil
		}
		items, err := s.vault.ListItems("", "", "")
		if err != nil {
			return nil, err
		}
		estCap := 16 + len(items)*384
		encoded := appendVaultItemsListJSON(make([]byte, 0, estCap), items)
		snap := &cachedVaultItems{
			items:         items,
			jsonBytes:     encoded,
			contentLength: contentLengthHeader(len(encoded)),
			expiresAt:     time.Now().Add(vaultCacheTTL).UnixNano(),
		}
		s.vaultItemsCache.Store(snap)
		return snap, nil
	})
}

func (s *Server) getVaultDescriptorsCached() ([]autofill.CredentialDescriptor, error) {
	snap, err := s.loadVaultItemsCached()
	if err != nil {
		return nil, err
	}
	snap.descriptorsOnce.Do(func() {
		snap.descriptors = bridge.VaultItemsToDescriptors(snap.items)
	})
	return snap.descriptors, nil
}

func appendVaultAuditEntryJSON(dst []byte, e *vault.AuditEntry) []byte {
	dst = append(dst, `{"id":`...)
	dst = strconv.AppendInt(dst, e.ID, 10)
	dst = append(dst, `,"itemId":`...)
	dst = appendJSONString(dst, e.ItemID)
	dst = append(dst, `,"itemTitle":`...)
	dst = appendJSONString(dst, e.ItemTitle)
	dst = append(dst, `,"actorKind":`...)
	dst = appendJSONString(dst, e.ActorKind)
	dst = append(dst, `,"actorId":`...)
	dst = appendJSONString(dst, e.ActorID)
	if e.CallerCwd != "" {
		dst = append(dst, `,"callerCwd":`...)
		dst = appendJSONString(dst, e.CallerCwd)
	}
	dst = append(dst, `,"action":`...)
	dst = appendJSONString(dst, e.Action)
	dst = append(dst, `,"createdAt":`...)
	dst = appendJSONString(dst, e.CreatedAt)
	dst = append(dst, '}')
	return dst
}

func appendVaultStatusJSON(dst []byte, status *vault.VaultStatus) []byte {
	dst = append(dst, `{"unlocked":`...)
	dst = strconv.AppendBool(dst, status.Unlocked)
	dst = append(dst, `,"suite":`...)
	dst = appendJSONString(dst, status.Suite)
	dst = append(dst, `,"activeKeyId":`...)
	dst = appendJSONString(dst, status.ActiveKeyID)
	dst = append(dst, `,"keyCount":`...)
	dst = strconv.AppendInt(dst, int64(status.KeyCount), 10)
	dst = append(dst, `,"kemPublicFingerprint":`...)
	dst = appendJSONString(dst, status.KEMPublicFingerprint)
	dst = append(dst, `,"totalItems":`...)
	dst = strconv.AppendInt(dst, int64(status.TotalItems), 10)
	dst = append(dst, `,"systemKeyCount":`...)
	dst = strconv.AppendInt(dst, int64(status.SystemKeyCount), 10)
	dst = append(dst, `,"sshKeyCount":`...)
	dst = strconv.AppendInt(dst, int64(status.SSHKeyCount), 10)
	dst = append(dst, `,"websiteLoginCount":`...)
	dst = strconv.AppendInt(dst, int64(status.WebsiteLoginCount), 10)
	dst = append(dst, `,"passkeyCount":`...)
	dst = strconv.AppendInt(dst, int64(status.PasskeyCount), 10)
	dst = append(dst, `,"paymentCardCount":`...)
	dst = strconv.AppendInt(dst, int64(status.PaymentCardCount), 10)
	dst = append(dst, `,"bankAccountCount":`...)
	dst = strconv.AppendInt(dst, int64(status.BankAccountCount), 10)
	dst = append(dst, `,"billingAddressCount":`...)
	dst = strconv.AppendInt(dst, int64(status.BillingAddressCount), 10)
	dst = append(dst, `,"personalInfoCount":`...)
	dst = strconv.AppendInt(dst, int64(status.PersonalInfoCount), 10)
	dst = append(dst, `,"externalAgentEnabled":`...)
	dst = strconv.AppendBool(dst, status.ExternalAgentEnabled)
	if status.ExternalAgentTokenPath != "" {
		dst = append(dst, `,"externalAgentTokenPath":`...)
		dst = appendJSONString(dst, status.ExternalAgentTokenPath)
	}
	dst = append(dst, `,"sshAgentSockEnabled":`...)
	dst = strconv.AppendBool(dst, status.SSHAgentSockEnabled)
	if status.SSHAgentSockPath != "" {
		dst = append(dst, `,"sshAgentSockPath":`...)
		dst = appendJSONString(dst, status.SSHAgentSockPath)
	}
	if len(status.RecentAudit) > 0 {
		dst = append(dst, `,"recentAudit":[`...)
		for i := range status.RecentAudit {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendVaultAuditEntryJSON(dst, &status.RecentAudit[i])
		}
		dst = append(dst, ']')
	}
	dst = append(dst, "}\n"...)
	return dst
}

func (s *Server) loadVaultStatusCached() (*cachedVaultStatus, error) {
	now := time.Now().UnixNano()
	if snap := s.vaultStatusCache.Load(); snap != nil && now < snap.expiresAt {
		return snap, nil
	}
	return s.vaultStatusFlight.Do("vault-status", func() (*cachedVaultStatus, error) {
		if snap := s.vaultStatusCache.Load(); snap != nil && time.Now().UnixNano() < snap.expiresAt {
			return snap, nil
		}
		status, err := s.vault.Status()
		if err != nil {
			return nil, err
		}
		encoded := appendVaultStatusJSON(make([]byte, 0, 320+len(status.RecentAudit)*160), &status)
		snap := &cachedVaultStatus{
			status:    status,
			jsonBytes: encoded,
			expiresAt: time.Now().Add(vaultCacheTTL).UnixNano(),
		}
		s.vaultStatusCache.Store(snap)
		return snap, nil
	})
}

func (s *Server) handleVaultListItems(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	kind := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "kind"))
	query := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "q"))
	if kind == "" && query == "" {
		snap, err := s.loadVaultItemsCached()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writePreEncodedJSONWithLength(w, http.StatusOK, snap.jsonBytes, snap.contentLength)
		return
	}
	items, err := s.vault.ListItems(kind, query, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	bp := vaultItemsJSONBufPool.Get().(*[]byte)
	buf := appendVaultItemsListJSON((*bp)[:0], items)
	writePreEncodedJSON(w, http.StatusOK, buf)
	if cap(buf) <= 128<<10 {
		*bp = buf[:0]
		vaultItemsJSONBufPool.Put(bp)
	}
}

func (s *Server) upsertVaultItem(w http.ResponseWriter, r *http.Request, overrideID string) {
	action := "created"
	successStatus := http.StatusCreated
	if overrideID != "" {
		action = "updated"
		successStatus = http.StatusOK
	}
	if s.proxyVaultToPebble(w, r) {
		s.invalidateVaultCaches()
		s.broadcastEvent("vault_changed", map[string]any{"action": action})
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	var req createVaultItemRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	id := req.ID
	if overrideID != "" {
		id = overrideID
	}
	subkind := strings.TrimSpace(req.Subtype)
	if subkind == "" {
		subkind = strings.TrimSpace(req.Subkind)
	}
	item, err := s.vault.UpsertItem(vault.UpsertInput{
		ID:           id,
		Kind:         req.Kind,
		Subkind:      subkind,
		Title:        req.Title,
		URL:          req.URL,
		Hosts:        req.Hosts,
		Username:     req.Username,
		Password:     req.Password,
		Env:          req.Env,
		GenerateSSH:  req.GenerateSSH,
		PrivateKey:   req.PrivateKey,
		Passphrase:   req.Passphrase,
		SSHHost:      req.SSHHost,
		SSHPort:      req.SSHPort,
		TOTPSecret:   req.TOTPSecret,
		Note:         req.Note,
		TargetNodeID:     req.TargetNodeID,
		Tags:             req.Tags,
		PAN:              req.PAN,
		Cardholder:       req.Cardholder,
		ExpMonth:         req.ExpMonth,
		ExpYear:          req.ExpYear,
		CVV:              req.CVV,
		CardPIN:          req.CardPIN,
		SkipLuhn:         req.SkipLuhn,
		CardNickname:     req.CardNickname,
		BillingAddressID: req.BillingAddressID,
		BankName:         req.BankName,
		AccountType:      req.AccountType,
		AccountHolder:    req.AccountHolder,
		AccountNumber:    req.AccountNumber,
		RoutingNumber:    req.RoutingNumber,
		SwiftBIC:         req.SwiftBIC,
		IBAN:             req.IBAN,
		Branch:           req.Branch,
		AddrLabel:        req.AddrLabel,
		Recipient:        req.Recipient,
		Line1:            req.Line1,
		Line2:            req.Line2,
		City:             req.City,
		StateProvince:    req.StateProvince,
		PostalCode:       req.PostalCode,
		Country:          req.Country,
		Phone:            req.Phone,
		Email:            req.Email,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vault.ErrInvalidKind) || errors.Is(err, vault.ErrInvalidInput) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	s.invalidateVaultCaches()
	s.broadcastEvent("vault_changed", map[string]any{"action": action, "id": item.ID})
	writeJSON(w, successStatus, toVaultItemDTO(item))
}

func (s *Server) handleVaultCreateItem(w http.ResponseWriter, r *http.Request) {
	s.upsertVaultItem(w, r, "")
}

func (s *Server) handleVaultUpdateItem(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.invalidateVaultCaches()
		s.broadcastEvent("vault_changed", map[string]any{"action": "updated"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "item id is required")
		return
	}
	s.upsertVaultItem(w, r, id)
}

func (s *Server) handleVaultDeleteItem(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.invalidateVaultCaches()
		s.broadcastEvent("vault_changed", map[string]any{"action": "deleted"})
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "item id is required")
		return
	}
	if err := s.vault.DeleteItem(id); err != nil {
		if errors.Is(err, vault.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateVaultCaches()
	s.broadcastEvent("vault_changed", map[string]any{"action": "deleted", "id": id})
	writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
}

func (s *Server) handleVaultRevealItem(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuthPromptCached(w, r, ownerAuthPrompt{
		Action: ownerAuthActionVaultReveal,
		Reason: "reveal a Vault credential",
	}) {
		return
	}
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "item id is required")
		return
	}
	revealed, err := s.vault.RevealItem(id)
	if err != nil {
		if errors.Is(err, vault.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, revealed)
}

func (s *Server) handleVaultOTP(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuthPromptCached(w, r, ownerAuthPrompt{
		Action: ownerAuthActionVaultOTP,
		Reason: "view a Vault verification code",
	}) {
		return
	}
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	var req vault.OTPRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	res, err := s.vault.GetOTP(req, "", "owner", "host-owner", "", true)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, vault.ErrItemNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVaultPasskeyAssert(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuthPromptCached(w, r, ownerAuthPrompt{
		Action: ownerAuthActionVaultPasskey,
		Reason: "use a Vault passkey",
	}) {
		return
	}
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	var req vault.PasskeyAssertRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	res, err := s.vault.AssertPasskeyForCaller(req, "", "owner", "host-owner", "", true)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, vault.ErrItemNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVaultCheckout(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		return
	}
	writeError(w, http.StatusServiceUnavailable, "pebble daemon unavailable for vault checkout")
}

func (s *Server) handleVaultStatus(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	snap, err := s.loadVaultStatusCached()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
}

func (s *Server) handleVaultExport(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuthPrompt(w, r, ownerAuthPrompt{
		Action: ownerAuthActionVaultExport,
		Reason: "export Vault credentials",
	}) {
		return
	}
	if s.proxyVaultToPebble(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	var req vault.ExportRequest
	if err := decodeJSON(r, &req, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	res, err := s.vault.Export(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVaultImport(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.invalidateVaultCaches()
		s.broadcastEvent("vault_changed", map[string]any{"action": "imported"})
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	var req vault.ImportRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	res, err := s.vault.Import(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.invalidateVaultCaches()
	s.broadcastEvent("vault_changed", map[string]any{"action": "imported"})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVaultItemTOTP(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuthPromptCached(w, r, ownerAuthPrompt{
		Action: ownerAuthActionVaultOTP,
		Reason: "view a Vault verification code",
	}) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "item id is required")
		return
	}

	var totpRaw string
	if s.pebbleClient != nil {
		rawSecret, statusCode, err := s.pebbleClient.RevealVaultItemTOTP(r.Context(), id)
		if err == nil {
			if statusCode == http.StatusNotFound {
				writeError(w, http.StatusNotFound, "vault item not found")
				return
			}
			if statusCode >= 200 && statusCode < 300 {
				totpRaw = trimASCIIWhitespace(rawSecret)
				if totpRaw == "" {
					writeError(w, http.StatusBadRequest, "vault item does not have TOTP configured")
					return
				}
				writeTOTPResponse(w, totpRaw)
				return
			}
		}
	}

	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	revealed, err := s.vault.RevealItem(id)
	if err != nil {
		if errors.Is(err, vault.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	totpRaw = strings.TrimSpace(revealed.Secret.TOTPSecret)
	if totpRaw == "" {
		writeError(w, http.StatusBadRequest, "vault item does not have TOTP configured")
		return
	}
	writeTOTPResponse(w, totpRaw)
}

type totpResponse struct {
	Code         string `json:"code"`
	RemainingSec int    `json:"remainingSec"`
	Period       int    `json:"period"`
}

func writeTOTPResponse(w http.ResponseWriter, totpRaw string) {
	cfg, err := vault.ParseTOTPSecret(totpRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	code, rem, err := vault.GenerateTOTP(totpRaw, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var stackBuf [96]byte
	buf := appendTOTPResponseJSON(stackBuf[:0], code, rem, cfg.Period)
	writePreEncodedJSON(w, http.StatusOK, buf)
}

func appendTOTPResponseJSON(dst []byte, code string, remainingSec, period int) []byte {
	dst = append(dst, `{"code":`...)
	dst = appendJSONString(dst, code)
	dst = append(dst, `,"remainingSec":`...)
	dst = strconv.AppendInt(dst, int64(remainingSec), 10)
	dst = append(dst, `,"period":`...)
	dst = strconv.AppendInt(dst, int64(period), 10)
	dst = append(dst, "}\n"...)
	return dst
}

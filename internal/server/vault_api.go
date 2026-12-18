package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/vault"
)

// VaultItemDTO is the strictly redacted metadata view of a vault item.
// It never carries passwords, private keys, environment values, or TOTP secrets.
type VaultItemDTO struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Subtype      string   `json:"subtype"`
	Subkind      string   `json:"subkind,omitempty"`
	Title        string   `json:"title"`
	Username     string   `json:"username"`
	URL          string   `json:"url"`
	Hosts        []string `json:"hosts"`
	TargetNodeID string   `json:"targetNodeId"`
	HasTOTP      bool     `json:"hasTotp"`
	HasNote      bool     `json:"hasNote,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	SSHHost      string   `json:"sshHost,omitempty"`
	SSHPort      int      `json:"sshPort,omitempty"`
	EnvKeys      []string `json:"envKeys,omitempty"`
	Note         string   `json:"note,omitempty"`
	UpdatedAt    string   `json:"updatedAt"`
}

var emptyStringSlice = []string{}

func toVaultItemDTO(it vault.ItemSummary) VaultItemDTO {
	hosts := it.Hosts
	if hosts == nil {
		hosts = emptyStringSlice
	}
	return VaultItemDTO{
		ID:           it.ID,
		Kind:         it.Kind,
		Subtype:      it.Subkind,
		Subkind:      it.Subkind,
		Title:        it.Title,
		Username:     it.Username,
		URL:          it.URL,
		Hosts:        hosts,
		TargetNodeID: it.TargetNodeID,
		HasTOTP:      it.HasTOTP,
		HasNote:      it.HasNote,
		Tags:         it.Tags,
		SSHHost:      it.SSHHost,
		SSHPort:      it.SSHPort,
		EnvKeys:      it.EnvKeys,
		UpdatedAt:    it.UpdatedAt,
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
	TargetNodeID string            `json:"targetNodeId,omitempty"`
	Tags         []string          `json:"tags,omitempty"`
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
	items, err := s.vault.ListItems(kind, query, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]VaultItemDTO, len(items))
	for i, it := range items {
		out[i] = toVaultItemDTO(it)
	}
	writeJSON(w, http.StatusOK, vaultItemsListResponse{Items: out})
}

func (s *Server) handleVaultCreateItem(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.bootstrapCache.Store(nil)
		s.broadcastEvent("vault_changed", map[string]any{"action": "created"})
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
	subkind := strings.TrimSpace(req.Subtype)
	if subkind == "" {
		subkind = strings.TrimSpace(req.Subkind)
	}
	created, err := s.vault.UpsertItem(vault.UpsertInput{
		ID:           req.ID,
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
		TargetNodeID: req.TargetNodeID,
		Tags:         req.Tags,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vault.ErrInvalidKind) || errors.Is(err, vault.ErrInvalidInput) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	s.bootstrapCache.Store(nil)
	s.broadcastEvent("vault_changed", map[string]any{"action": "created", "id": created.ID})
	writeJSON(w, http.StatusCreated, toVaultItemDTO(created))
}

func (s *Server) handleVaultUpdateItem(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.bootstrapCache.Store(nil)
		s.broadcastEvent("vault_changed", map[string]any{"action": "updated"})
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
	var req createVaultItemRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	subkind := strings.TrimSpace(req.Subtype)
	if subkind == "" {
		subkind = strings.TrimSpace(req.Subkind)
	}
	updated, err := s.vault.UpsertItem(vault.UpsertInput{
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
		TargetNodeID: req.TargetNodeID,
		Tags:         req.Tags,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vault.ErrInvalidKind) || errors.Is(err, vault.ErrInvalidInput) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	s.bootstrapCache.Store(nil)
	s.broadcastEvent("vault_changed", map[string]any{"action": "updated", "id": updated.ID})
	writeJSON(w, http.StatusOK, toVaultItemDTO(updated))
}

func (s *Server) handleVaultDeleteItem(w http.ResponseWriter, r *http.Request) {
	if s.proxyVaultToPebble(w, r) {
		s.bootstrapCache.Store(nil)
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
	s.bootstrapCache.Store(nil)
	s.broadcastEvent("vault_changed", map[string]any{"action": "deleted", "id": id})
	writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
}

func (s *Server) handleVaultRevealItem(w http.ResponseWriter, r *http.Request) {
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
	status, err := s.vault.Status()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleVaultExport(w http.ResponseWriter, r *http.Request) {
	if !s.requireHostOwnerAuth(w, r, "Export vault credentials") {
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
		s.bootstrapCache.Store(nil)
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
	s.bootstrapCache.Store(nil)
	s.broadcastEvent("vault_changed", map[string]any{"action": "imported"})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVaultItemTOTP(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "item id is required")
		return
	}

	var totpRaw string
	if s.pebbleClient != nil {
		revealedMap, statusCode, err := s.pebbleClient.RevealVaultItem(r.Context(), id)
		if err == nil {
			if statusCode == http.StatusNotFound {
				writeError(w, http.StatusNotFound, "vault item not found")
				return
			}
			if statusCode >= 200 && statusCode < 300 {
				if sec, ok := revealedMap["secret"].(map[string]any); ok {
					if raw, ok := sec["totpSecret"].(string); ok {
						totpRaw = strings.TrimSpace(raw)
					}
				}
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

package server

import (
	"errors"
	"net/http"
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
	Title        string   `json:"title"`
	Username     string   `json:"username"`
	URL          string   `json:"url"`
	Hosts        []string `json:"hosts"`
	TargetNodeID string   `json:"targetNodeId"`
	HasTOTP      bool     `json:"hasTotp"`
	UpdatedAt    string   `json:"updatedAt"`
}

func toVaultItemDTO(it vault.ItemSummary) VaultItemDTO {
	hosts := it.Hosts
	if hosts == nil {
		hosts = []string{}
	}
	return VaultItemDTO{
		ID:           it.ID,
		Kind:         it.Kind,
		Subtype:      it.Subkind,
		Title:        it.Title,
		Username:     it.Username,
		URL:          it.URL,
		Hosts:        hosts,
		TargetNodeID: it.TargetNodeID,
		HasTOTP:      it.HasTOTP,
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

func (s *Server) handleVaultListItems(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	items, err := s.vault.ListItems(kind, query, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]VaultItemDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toVaultItemDTO(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": out,
	})
}

func (s *Server) handleVaultCreateItem(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusCreated, toVaultItemDTO(created))
}

func (s *Server) handleVaultDeleteItem(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleVaultItemTOTP(w http.ResponseWriter, r *http.Request) {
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
	totpRaw := strings.TrimSpace(revealed.Secret.TOTPSecret)
	if totpRaw == "" {
		writeError(w, http.StatusBadRequest, "vault item does not have TOTP configured")
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{
		"code":         code,
		"remainingSec": rem,
		"period":       cfg.Period,
	})
}

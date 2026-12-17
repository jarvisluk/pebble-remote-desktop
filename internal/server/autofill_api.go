package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func (s *Server) proxyAutofillIfNeeded(w http.ResponseWriter, r *http.Request) bool {
	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil || hasDesktopProxyHop(r) {
			writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
			return true
		}
		if err := s.pebbleClient.ProxyAutofillRequest(w, r); err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
		}
		return true
	}
	if s.pebbleClient != nil && !hasDesktopProxyHop(r) {
		if err := s.pebbleClient.ProxyAutofillRequest(w, r); err == nil {
			return true
		}
	}
	return false
}

type autofillProbeResponse struct {
	Focus         autofill.FocusContext `json:"focus"`
	IsSecureField bool                  `json:"isSecureField"`
	FocusHash     string                `json:"focusHash"`
}

type autofillMatchResponse struct {
	Focus         autofill.FocusContext `json:"focus"`
	IsSecureField bool                  `json:"isSecureField"`
	Match         autofill.MatchResult  `json:"match"`
}

type autofillChallengeResponse struct {
	Challenge autofill.FillChallenge `json:"challenge"`
}

type autofillExecuteResponse struct {
	Result autofill.FillExecuteResult `json:"result"`
}

type autofillAuditResponse struct {
	Events []autofill.AuditEvent `json:"events"`
}

type autofillPolicyErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func (s *Server) handleAutofillProbe(w http.ResponseWriter, r *http.Request) {
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	if s.prober == nil {
		writeError(w, http.StatusServiceUnavailable, "autofill context prober is not configured")
		return
	}
	focus, err := s.prober.ProbeFocus(r.Context(), autofill.ContextProbeRequest{
		TargetNodeID:   s.nodeID,
		IncludeURL:     true,
		IncludeAXFocus: true,
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	isSecure := autofill.IsSecureField(focus)
	focus.IsSecureField = isSecure
	writeJSON(w, http.StatusOK, autofillProbeResponse{
		Focus:         focus,
		IsSecureField: isSecure,
		FocusHash:     focus.FocusHash(),
	})
}

type autofillMatchRequest struct {
	Focus *autofill.FocusContext `json:"focus,omitempty"`
}

func (s *Server) handleAutofillMatch(w http.ResponseWriter, r *http.Request) {
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	if s.vault == nil {
		writeError(w, http.StatusServiceUnavailable, "vault service is not configured")
		return
	}

	var req autofillMatchRequest
	if err := decodeJSON(r, &req, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	var focus autofill.FocusContext
	if req.Focus != nil && (req.Focus.App != "" || req.Focus.URL != "" || req.Focus.WindowTitle != "" || req.Focus.BundleID != "") {
		focus = *req.Focus
		if strings.TrimSpace(focus.TargetNodeID) == "" {
			focus.TargetNodeID = s.nodeID
		}
		if focus.ProbedAt.IsZero() {
			focus.ProbedAt = time.Now().UTC()
		}
	} else {
		if s.prober == nil {
			writeError(w, http.StatusServiceUnavailable, "autofill context prober is not configured")
			return
		}
		probed, err := s.prober.ProbeFocus(r.Context(), autofill.ContextProbeRequest{
			TargetNodeID:   s.nodeID,
			IncludeURL:     true,
			IncludeAXFocus: true,
		})
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		focus = probed
	}

	items, err := s.vault.ListItems("", "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	descriptors := bridge.VaultItemsToDescriptors(items)
	match := autofill.MatchCandidates(focus, descriptors)
	if match.Candidates == nil {
		match.Candidates = []autofill.FillCandidate{}
	}

	isSecure := autofill.IsSecureField(focus)
	focus.IsSecureField = isSecure

	writeJSON(w, http.StatusOK, autofillMatchResponse{
		Focus:         focus,
		IsSecureField: isSecure,
		Match:         match,
	})
}

type autofillChallengeRequest struct {
	ItemID       string                `json:"itemId"`
	Mode         string                `json:"mode"`
	Focus        autofill.FocusContext `json:"focus"`
	TargetNodeID string                `json:"targetNodeId,omitempty"`
}

func (s *Server) handleAutofillChallenge(w http.ResponseWriter, r *http.Request) {
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	if s.autofill == nil {
		writeError(w, http.StatusServiceUnavailable, "autofill engine is not configured")
		return
	}
	var req autofillChallengeRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	focus := req.Focus
	if strings.TrimSpace(focus.TargetNodeID) == "" {
		if strings.TrimSpace(req.TargetNodeID) != "" {
			focus.TargetNodeID = strings.TrimSpace(req.TargetNodeID)
		} else {
			focus.TargetNodeID = s.nodeID
		}
	}
	if focus.ProbedAt.IsZero() {
		focus.ProbedAt = time.Now().UTC()
	}

	ch, err := s.autofill.IssueChallenge(r.Context(), focus, req.ItemID, autofill.FillMode(strings.TrimSpace(req.Mode)))
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, autofill.ErrInvalidChallenge) || errors.Is(err, autofill.ErrInvalidFillMode) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, autofillChallengeResponse{
		Challenge: ch,
	})
}

type autofillExecuteRequest struct {
	ChallengeID        string `json:"challengeId"`
	Nonce              string `json:"nonce"`
	ItemID             string `json:"itemId"`
	TargetNodeID       string `json:"targetNodeId,omitempty"`
	Mode               string `json:"mode"`
	ConfirmedBy        string `json:"confirmedBy"`
	Submit             bool   `json:"submit,omitempty"`
	SubmitAfterFill    bool   `json:"submitAfterFill,omitempty"`
	RequireSecureField *bool  `json:"requireSecureField,omitempty"`
}

func (s *Server) handleAutofillExecute(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	if s.autofill == nil {
		writeError(w, http.StatusServiceUnavailable, "autofill engine is not configured")
		return
	}
	var req autofillExecuteRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.RequireSecureField != nil && !*req.RequireSecureField {
		writeJSON(w, http.StatusForbidden, autofillPolicyErrorResponse{
			Error: "client cannot override requireSecureField host policy",
			Code:  "secure_field_policy_violation",
		})
		return
	}
	if s.settings.Get().RequireBiometricAutofill {
		if !s.requireHostOwnerAuth(w, r, "Authorize credential autofill") {
			return
		}
	}

	targetNode := strings.TrimSpace(req.TargetNodeID)
	if targetNode == "" {
		targetNode = s.nodeID
	}

	enforceSecureField := true
	execReq := autofill.FillExecuteRequest{
		ChallengeID:        req.ChallengeID,
		Nonce:              req.Nonce,
		ItemID:             req.ItemID,
		TargetNodeID:       targetNode,
		Mode:               autofill.FillMode(strings.TrimSpace(req.Mode)),
		ConfirmedBy:        req.ConfirmedBy,
		SubmitAfterFill:    req.Submit || req.SubmitAfterFill,
		RequireSecureField: &enforceSecureField,
	}

	res, _ := s.autofill.ExecuteFill(r.Context(), execReq)
	writeJSON(w, http.StatusOK, autofillExecuteResponse{
		Result: res,
	})
}

func (s *Server) handleAutofillAudit(w http.ResponseWriter, r *http.Request) {
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	events := []autofill.AuditEvent{}
	if s.audit != nil {
		events = s.audit.Events()
		if events == nil {
			events = []autofill.AuditEvent{}
		}
	}
	writeJSON(w, http.StatusOK, autofillAuditResponse{
		Events: events,
	})
}

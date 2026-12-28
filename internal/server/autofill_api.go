package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
)

var autofillJSONBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 1024)
		return &b
	},
}

func appendFocusContextJSON(dst []byte, fc *autofill.FocusContext) []byte {
	dst = append(dst, `{"app":`...)
	dst = appendJSONString(dst, fc.App)
	if fc.BundleID != "" {
		dst = append(dst, `,"bundleId":`...)
		dst = appendJSONString(dst, fc.BundleID)
	}
	if fc.PID != 0 {
		dst = append(dst, `,"pid":`...)
		dst = strconv.AppendInt(dst, int64(fc.PID), 10)
	}
	if fc.WindowID != 0 {
		dst = append(dst, `,"windowId":`...)
		dst = strconv.AppendUint(dst, uint64(fc.WindowID), 10)
	}
	if fc.WindowTitle != "" {
		dst = append(dst, `,"windowTitle":`...)
		dst = appendJSONString(dst, fc.WindowTitle)
	}
	if fc.URL != "" {
		dst = append(dst, `,"url":`...)
		dst = appendJSONString(dst, fc.URL)
	}
	if fc.FocusedRole != "" {
		dst = append(dst, `,"focusedRole":`...)
		dst = appendJSONString(dst, fc.FocusedRole)
	}
	if fc.FocusedSubrole != "" {
		dst = append(dst, `,"focusedSubrole":`...)
		dst = appendJSONString(dst, fc.FocusedSubrole)
	}
	if fc.FocusedLabel != "" {
		dst = append(dst, `,"focusedLabel":`...)
		dst = appendJSONString(dst, fc.FocusedLabel)
	}
	dst = append(dst, `,"isSecureField":`...)
	dst = strconv.AppendBool(dst, fc.IsSecureField)
	if fc.TargetNodeID != "" {
		dst = append(dst, `,"targetNodeId":`...)
		dst = appendJSONString(dst, fc.TargetNodeID)
	}
	dst = append(dst, `,"probedAt":"`...)
	dst = fc.ProbedAt.AppendFormat(dst, time.RFC3339Nano)
	return append(dst, `"}`...)
}

func appendCredentialDescriptorJSON(dst []byte, d *autofill.CredentialDescriptor) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, d.ID)
	dst = append(dst, `,"kind":`...)
	dst = appendJSONString(dst, d.Kind)
	if d.Subkind != "" {
		dst = append(dst, `,"subkind":`...)
		dst = appendJSONString(dst, d.Subkind)
	}
	dst = append(dst, `,"title":`...)
	dst = appendJSONString(dst, d.Title)
	if d.Subtitle != "" {
		dst = append(dst, `,"subtitle":`...)
		dst = appendJSONString(dst, d.Subtitle)
	}
	if d.URL != "" {
		dst = append(dst, `,"url":`...)
		dst = appendJSONString(dst, d.URL)
	}
	if len(d.Hosts) > 0 {
		dst = append(dst, `,"hosts":`...)
		dst = appendJSONStringSlice(dst, d.Hosts)
	}
	if d.Username != "" {
		dst = append(dst, `,"username":`...)
		dst = appendJSONString(dst, d.Username)
	}
	if d.TargetNodeID != "" {
		dst = append(dst, `,"targetNodeId":`...)
		dst = appendJSONString(dst, d.TargetNodeID)
	}
	dst = append(dst, `,"hasTotp":`...)
	dst = strconv.AppendBool(dst, d.HasTOTP)
	if len(d.Tags) > 0 {
		dst = append(dst, `,"tags":`...)
		dst = appendJSONStringSlice(dst, d.Tags)
	}
	dst = append(dst, `,"autoApprove":`...)
	dst = strconv.AppendBool(dst, d.AutoApprove)
	if d.UsageCount != 0 {
		dst = append(dst, `,"usageCount":`...)
		dst = strconv.AppendInt(dst, int64(d.UsageCount), 10)
	}
	if d.LastUsedAt != "" {
		dst = append(dst, `,"lastUsedAt":`...)
		dst = appendJSONString(dst, d.LastUsedAt)
	}
	return append(dst, '}')
}

func appendAutofillProbeResponseJSON(dst []byte, focus *autofill.FocusContext, isSecure bool, focusHash string) []byte {
	dst = append(dst, `{"focus":`...)
	dst = appendFocusContextJSON(dst, focus)
	dst = append(dst, `,"isSecureField":`...)
	dst = strconv.AppendBool(dst, isSecure)
	dst = append(dst, `,"focusHash":`...)
	dst = appendJSONString(dst, focusHash)
	return append(dst, "}\n"...)
}

func appendAutofillMatchResponseJSON(dst []byte, focus *autofill.FocusContext, isSecure bool, match *autofill.MatchResult) []byte {
	dst = append(dst, `{"focus":`...)
	dst = appendFocusContextJSON(dst, focus)
	dst = append(dst, `,"isSecureField":`...)
	dst = strconv.AppendBool(dst, isSecure)
	dst = append(dst, `,"match":{"candidates":[`...)
	for i := range match.Candidates {
		if i > 0 {
			dst = append(dst, ',')
		}
		c := &match.Candidates[i]
		dst = append(dst, `{"item":`...)
		dst = appendCredentialDescriptorJSON(dst, &c.Item)
		dst = append(dst, `,"score":`...)
		dst = strconv.AppendInt(dst, int64(c.Score), 10)
		dst = append(dst, `,"reason":`...)
		dst = appendJSONString(dst, c.Reason)
		dst = append(dst, `,"recommendedMode":`...)
		dst = appendJSONString(dst, string(c.RecommendedMode))
		if c.LowConfidence {
			dst = append(dst, `,"lowConfidence":true`...)
		}
		dst = append(dst, '}')
	}
	dst = append(dst, `],"ambiguous":`...)
	dst = strconv.AppendBool(dst, match.Ambiguous)
	dst = append(dst, `,"isOsAuthContext":`...)
	dst = strconv.AppendBool(dst, match.IsOSAuthContext)
	if match.NormalizedHost != "" {
		dst = append(dst, `,"normalizedHost":`...)
		dst = appendJSONString(dst, match.NormalizedHost)
	}
	return append(dst, "}}\n"...)
}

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
	bufPtr := autofillJSONBufPool.Get().(*[]byte)
	raw := appendAutofillProbeResponseJSON((*bufPtr)[:0], &focus, isSecure, focus.FocusHash())
	writePreEncodedJSON(w, http.StatusOK, raw)
	if cap(raw) <= 64<<10 {
		*bufPtr = raw[:0]
		autofillJSONBufPool.Put(bufPtr)
	}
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

	descriptors, err := s.getVaultDescriptorsCached()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	match := autofill.MatchCandidates(focus, descriptors)
	if match.Candidates == nil {
		match.Candidates = []autofill.FillCandidate{}
	}

	isSecure := autofill.IsSecureField(focus)
	focus.IsSecureField = isSecure

	bufPtr := autofillJSONBufPool.Get().(*[]byte)
	raw := appendAutofillMatchResponseJSON((*bufPtr)[:0], &focus, isSecure, &match)
	writePreEncodedJSON(w, http.StatusOK, raw)
	if cap(raw) <= 64<<10 {
		*bufPtr = raw[:0]
		autofillJSONBufPool.Put(bufPtr)
	}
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
	// Buffer the request body so local security gates (RequireSecureField and
	// RequireBiometricAutofill) ALWAYS run before proxying to a linked daemon or
	// remote peer, while still preserving the exact JSON payload for proxy forwarding.
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: request body is required")
		return
	}
	rawBody, err := readLimitedBody(r.Body, 1<<20+1)
	_ = r.Body.Close()
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body: "+err.Error())
		return
	}
	if len(rawBody) > 1<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}

	var req autofillExecuteRequest
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		writeError(w, http.StatusBadRequest, "invalid JSON body: EOF")
		return
	}
	if err := json.Unmarshal(trimmed, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.RequireSecureField != nil && !*req.RequireSecureField {
		writeCodeError(w, http.StatusForbidden, "secure_field_policy_violation", "client cannot override requireSecureField host policy")
		return
	}
	if s.settings.Get().RequireBiometricAutofill {
		if !s.requireHostOwnerAuthPrompt(w, r, ownerAuthPrompt{
			Action: ownerAuthActionAutofillExecute,
			Reason: "autofill a Vault credential",
		}) {
			return
		}
	}

	// Restore body before optional proxy forwarding.
	r.Body = io.NopCloser(bytes.NewReader(rawBody))
	r.ContentLength = int64(len(rawBody))
	if s.proxyAutofillIfNeeded(w, r) {
		return
	}
	if s.autofill == nil {
		writeError(w, http.StatusServiceUnavailable, "autofill engine is not configured")
		return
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

package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func newVaultTestServerWithPebble(t *testing.T, pebbleClient *bridge.PebbleDaemonClient) (*Server, func()) {
	t.Helper()
	tmpDir := t.TempDir()
	store, err := bridge.NewFileVaultStore(filepath.Join(tmpDir, "vault.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	vSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       tmpDir,
		Store:          store,
		HostIDProvider: func() string { return "test-node" },
	})
	if err != nil {
		t.Fatalf("vault.NewService: %v", err)
	}
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "test-node",
		Hostname:     "mac-mini.local",
		DataDir:      tmpDir,
		Vault:        vSvc,
		PebbleClient: pebbleClient,
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	return srv, func() {
		srv.Close()
		vSvc.Close()
	}
}

func TestVaultProxyToPebbleDaemon(t *testing.T) {
	const wantToken = "pebble-secret-token"
	var lastMethod, lastPath, lastQuery, lastBody string

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/events" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		lastMethod = r.Method
		lastPath = r.URL.Path
		lastQuery = r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/vault/items":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":          "vlt_real_01",
						"kind":        "system_key",
						"subkind":     "api_env",
						"title":       "SiliconFlow API",
						"envKeys":     []string{"SILICONFLOW_API_KEY"},
						"pqProtected": true,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/items":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "vlt_created_01", "title": "Created"})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/vault/items/vlt_real_01":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "vlt_real_01", "title": "Updated"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/vault/items/vlt_real_01":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/items/vlt_real_01/reveal":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "vlt_real_01",
				"secret": map[string]any{
					"totpSecret": "JBSWY3DPEHPK3PXP",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/checkout":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "checkedOut": 1})
		case r.Method == http.MethodGet && r.URL.Path == "/api/vault/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"unlocked": true, "totalItems": 29})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/export":
			_ = json.NewEncoder(w).Encode(map[string]any{"format": "pebble-vault", "content": "encrypted-blob"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/import":
			_ = json.NewEncoder(w).Encode(map[string]any{"imported": 3})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	client := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})
	srv, cleanup := newVaultTestServerWithPebble(t, client)
	defer cleanup()
	h := hostTestHandler(srv)

	// 1. GET /api/vault/items?kind=system_key
	rec := doJSON(t, h, http.MethodGet, "/api/vault/items?kind=system_key", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "vlt_real_01") {
		t.Fatalf("GET /api/vault/items: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if lastQuery != "kind=system_key" {
		t.Fatalf("expected query preserved, got %q", lastQuery)
	}

	// 2. POST /api/vault/items
	rec = doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{"title": "Created"})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "vlt_created_01") {
		t.Fatalf("POST /api/vault/items: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. PUT /api/vault/items/{id} translated to PATCH upstream
	rec = doJSON(t, h, http.MethodPut, "/api/vault/items/vlt_real_01", map[string]any{"title": "Updated"})
	if rec.Code != http.StatusOK || lastMethod != http.MethodPatch || !strings.Contains(lastBody, "Updated") {
		t.Fatalf("PUT -> PATCH proxy failed: code=%d method=%s body=%s", rec.Code, lastMethod, lastBody)
	}

	// 4. POST /api/vault/items/{id}/reveal
	rec = doJSON(t, h, http.MethodPost, "/api/vault/items/vlt_real_01/reveal", nil)
	if rec.Code != http.StatusOK || lastPath != "/api/vault/items/vlt_real_01/reveal" {
		t.Fatalf("reveal proxy failed: code=%d path=%s", rec.Code, lastPath)
	}

	// 5. GET /api/vault/items/{id}/totp computes code from linked Pebble reveal
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items/vlt_real_01/totp", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("totp via linked daemon failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var totpResp struct {
		Code   string `json:"code"`
		Period int    `json:"period"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &totpResp); err != nil || len(totpResp.Code) != 6 || totpResp.Period != 30 {
		t.Fatalf("unexpected totp response: %+v (err=%v)", totpResp, err)
	}

	// 6. POST /api/vault/checkout
	rec = doJSON(t, h, http.MethodPost, "/api/vault/checkout", map[string]any{"id": "vlt_real_01"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"checkedOut":1`) {
		t.Fatalf("checkout proxy failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 7. GET /api/vault/status
	rec = doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"totalItems":29`) {
		t.Fatalf("status proxy failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 8. POST /api/vault/export & /api/vault/import
	rec = doJSON(t, h, http.MethodPost, "/api/vault/export", map[string]any{"format": "pebble-vault"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "encrypted-blob") {
		t.Fatalf("export proxy failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodPost, "/api/vault/import", map[string]any{"content": "encrypted-blob"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":3`) {
		t.Fatalf("import proxy failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 9. DELETE /api/vault/items/{id}
	rec = doJSON(t, h, http.MethodDelete, "/api/vault/items/vlt_real_01", nil)
	if rec.Code != http.StatusOK || lastMethod != http.MethodDelete {
		t.Fatalf("delete proxy failed: code=%d method=%s", rec.Code, lastMethod)
	}
}

func TestVaultProxyFallbackToLocalStoreWhenDaemonUnreachable(t *testing.T) {
	closedSrv := httptest.NewServer(http.NewServeMux())
	deadURL := closedSrv.URL
	closedSrv.Close()

	deadClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: deadURL,
		Token:   "unused-token",
	})
	srv, cleanup := newVaultTestServerWithPebble(t, deadClient)
	defer cleanup()
	h := hostTestHandler(srv)

	// POST falls back cleanly to local vault with restored body.
	rec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":     "website_login",
		"title":    "Local Fallback Login",
		"url":      "https://example.com",
		"username": "alice",
		"password": "local-password-123",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("fallback POST status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created VaultItemDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}

	// GET falls back to local vault and returns the created item.
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), created.ID) {
		t.Fatalf("fallback GET status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// PUT falls back to local vault update.
	rec = doJSON(t, h, http.MethodPut, "/api/vault/items/"+created.ID, map[string]any{
		"kind":     "website_login",
		"title":    "Local Fallback Renamed",
		"url":      "https://example.com",
		"username": "alice",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Local Fallback Renamed") {
		t.Fatalf("fallback PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// GET /api/vault/status falls back to local vault.
	rec = doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// DELETE falls back to local vault.
	rec = doJSON(t, h, http.MethodDelete, "/api/vault/items/"+created.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback DELETE status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestVaultItemDTOMaskedPaymentFields(t *testing.T) {
	items := []vault.ItemSummary{
		{
			ID:               "vlt_card_1",
			Kind:             "payment_card",
			Title:            "Personal Visa",
			CardBrand:        "visa",
			CardLast4:        "4242",
			CardExpMonth:     12,
			CardExpYear:      2029,
			CardNickname:     "Travel",
			BillingAddressID: "vlt_addr_1",
			HasCVV:           true,
			UpdatedAt:        "2026-12-20T00:00:00Z",
		},
		{
			ID:           "vlt_bank_1",
			Kind:         "bank_account",
			Title:        "Chase Checking",
			BankName:     "Chase",
			AccountType:  "checking",
			AccountLast4: "6789",
			UpdatedAt:    "2026-12-20T00:00:00Z",
		},
		{
			ID:              "vlt_addr_1",
			Kind:            "billing_address",
			Title:           "Home Address",
			AddrLabel:       "Home",
			AddrCitySummary: "San Francisco, CA",
			UpdatedAt:       "2026-12-20T00:00:00Z",
		},
	}

	raw := string(appendVaultItemsListJSON(nil, items))
	var parsed struct {
		Items []VaultItemDTO `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("unmarshal appendVaultItemsListJSON: %v\nraw=%s", err, raw)
	}
	if len(parsed.Items) != 3 {
		t.Fatalf("len(items) = %d, want 3", len(parsed.Items))
	}

	card := parsed.Items[0]
	if card.CardBrand != "visa" || card.CardLast4 != "4242" || card.CardExpMonth != 12 || card.CardExpYear != 2029 || card.CardNickname != "Travel" || card.BillingAddressID != "vlt_addr_1" || !card.HasCVV {
		t.Fatalf("unexpected card DTO: %+v", card)
	}
	bank := parsed.Items[1]
	if bank.BankName != "Chase" || bank.AccountType != "checking" || bank.AccountLast4 != "6789" {
		t.Fatalf("unexpected bank DTO: %+v", bank)
	}
	addr := parsed.Items[2]
	if addr.AddrLabel != "Home" || addr.AddrCitySummary != "San Francisco, CA" {
		t.Fatalf("unexpected address DTO: %+v", addr)
	}

	// Ensure toVaultItemDTO preserves all masked fields identically.
	if dto := toVaultItemDTO(items[0]); dto.CardLast4 != "4242" || !dto.HasCVV || dto.BillingAddressID != "vlt_addr_1" {
		t.Fatalf("toVaultItemDTO card mismatch: %+v", dto)
	}

	// Ensure forbidden sensitive field names never appear in masked JSON output.
	for _, forbidden := range []string{
		`"cardNumber"`, `"pan"`, `"cvv"`, `"pin"`,
		`"accountNumber"`, `"routingNumber"`, `"swift"`, `"iban"`,
		`"street"`, `"line1"`, `"postalCode"`,
	} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("masked DTO JSON leaked forbidden key %s: %s", forbidden, raw)
		}
	}
}


// assertNoCanaryLeak5Variants verifies none of the synthetic secret canaries appear
// in payload under any of the 5 leak variants: raw, URL-encoded, JSON-escaped,
// Base64 (standard/raw), or any 8-character sliding window substring.
func assertNoCanaryLeak5Variants(t *testing.T, label, payload string, canaries []string) {
	t.Helper()
	for _, secret := range canaries {
		if len(secret) < 8 {
			t.Fatalf("canary %q must be at least 8 chars for sliding-window scan", secret)
		}
		if strings.Contains(payload, secret) {
			t.Fatalf("%s leaked raw canary", label)
		}
		if esc := url.QueryEscape(secret); esc != secret && strings.Contains(payload, esc) {
			t.Fatalf("%s leaked URL-encoded canary", label)
		}
		if jb, err := json.Marshal(secret); err == nil {
			je := strings.Trim(string(jb), `"`)
			if je != secret && strings.Contains(payload, je) {
				t.Fatalf("%s leaked JSON-escaped canary", label)
			}
		}
		if b64 := base64.StdEncoding.EncodeToString([]byte(secret)); strings.Contains(payload, b64) {
			t.Fatalf("%s leaked Base64-std canary", label)
		}
		if b64r := base64.RawStdEncoding.EncodeToString([]byte(secret)); strings.Contains(payload, b64r) {
			t.Fatalf("%s leaked Base64-raw canary", label)
		}
		for i := 0; i+8 <= len(secret); i++ {
			win := secret[i : i+8]
			if strings.Contains(payload, win) {
				t.Fatalf("%s leaked 8-char sliding window at offset %d", label, i)
			}
		}
	}
}

func TestVaultCanary5VariantLeakScan(t *testing.T) {
	srv, cleanup := newVaultTestServerWithPebble(t, nil)
	defer cleanup()
	h := hostTestHandler(srv)

	canaryPass := "CNRY-PASS-9f8e7d6c-5b4a!"
	canaryTOTP := "JBSWY3DPEHPK3PXPQ7Z5K2M4"
	canaryEnv := "CNRY-ENV-a1b2c3d4e5f6+g7h="
	canaryNote := "CNRY-NOTE-private-line-998877"
	canaries := []string{canaryPass, canaryTOTP, canaryEnv, canaryNote}

	rec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":       "website_login",
		"title":      "Canary Login",
		"username":   "canary-user",
		"url":        "https://example.invalid/login",
		"password":   canaryPass,
		"totpSecret": canaryTOTP,
		"env":        map[string]string{"CANARY_API_KEY": canaryEnv},
		"note":       canaryNote,
	})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("POST /api/vault/items status=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "POST /api/vault/items", rec.Body.String(), canaries)

	var created VaultItemDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created DTO: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("created ID is empty: %s", rec.Body.String())
	}

	// List endpoint (fast-path appendVaultItemsListJSON)
	listRec := doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/vault/items status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "GET /api/vault/items", listRec.Body.String(), canaries)

	// Status endpoint must also never leak any canary variant.
	statusRec := doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("GET /api/vault/status status=%d body=%s", statusRec.Code, statusRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "GET /api/vault/status", statusRec.Body.String(), canaries)

	// Single-item GET is disallowed (405) to prevent accidental raw secret exposure.
	getRec := doJSON(t, h, http.MethodGet, "/api/vault/items/"+created.ID, nil)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/vault/items/%s status=%d, want 405 body=%s", created.ID, getRec.Code, getRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "GET /api/vault/items/{id}", getRec.Body.String(), canaries)
}

func TestVaultPaymentTypesCreateAndCanary5VariantLeakScan(t *testing.T) {
	srv, cleanup := newVaultTestServerWithPebble(t, nil)
	defer cleanup()
	h := hostTestHandler(srv)

	// Invalid PAN must be rejected with 400 (Luhn check delegated to pebble-kit/vault).
	badRec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":     "payment_card",
		"title":    "Bad Card",
		"pan":      "4242424242424243",
		"expMonth": 12,
		"expYear":  2029,
	})
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid PAN status=%d, want 400 body=%s", badRec.Code, badRec.Body.String())
	}

	canaryPAN := "4242424242424242"
	canaryHolder := "CNRY-HOLDER-ALICE-VANCE"
	canaryCVV := "8741"
	canaryPIN := "9632"
	canaryAcct := "9876543210987654"
	canaryRouting := "021000021"
	canarySwift := "CNRYUS33XXX"
	canaryIBAN := "GB29NWBK60161331926819"
	canaryBranch := "CNRY-MIDTOWN-BRANCH"
	canaryRecipient := "CNRY-RECIPIENT-BOB"
	canaryLine1 := "742 Evergreen Canary Terrace"
	canaryLine2 := "Suite 904B-Secret"
	canaryPostal := "94107-8842"
	canaryPhone := "+14155550199"
	canaryEmail := "canary.billing@example.invalid"

	// 8+ char canaries for 5-variant leak scanning.
	canaries := []string{
		canaryPAN, canaryHolder,
		canaryAcct, canaryRouting, canarySwift, canaryIBAN, canaryBranch,
		canaryRecipient, canaryLine1, canaryLine2, canaryPostal, canaryPhone, canaryEmail,
	}

	// 1. Billing address
	addrRec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":          "billing_address",
		"title":         "Canary Address",
		"addrLabel":     "Office",
		"recipient":     canaryRecipient,
		"line1":         canaryLine1,
		"line2":         canaryLine2,
		"city":          "San Francisco",
		"stateProvince": "CA",
		"postalCode":    canaryPostal,
		"country":       "US",
		"phone":         canaryPhone,
		"email":         canaryEmail,
	})
	if addrRec.Code != http.StatusCreated && addrRec.Code != http.StatusOK {
		t.Fatalf("POST billing_address status=%d body=%s", addrRec.Code, addrRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "POST billing_address", addrRec.Body.String(), canaries)
	var addrDTO VaultItemDTO
	if err := json.Unmarshal(addrRec.Body.Bytes(), &addrDTO); err != nil {
		t.Fatalf("unmarshal billing_address: %v", err)
	}
	if addrDTO.ID == "" || addrDTO.AddrLabel != "Office" || !strings.Contains(addrDTO.AddrCitySummary, "San Francisco") {
		t.Fatalf("unexpected billing_address DTO: %+v", addrDTO)
	}

	// 2. Payment card linked to billing address
	cardRec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":             "payment_card",
		"title":            "Canary Visa",
		"pan":              canaryPAN,
		"cardholder":       canaryHolder,
		"expMonth":         12,
		"expYear":          2029,
		"cvv":              canaryCVV,
		"cardPin":          canaryPIN,
		"cardNickname":     "Travel",
		"billingAddressId": addrDTO.ID,
	})
	if cardRec.Code != http.StatusCreated && cardRec.Code != http.StatusOK {
		t.Fatalf("POST payment_card status=%d body=%s", cardRec.Code, cardRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "POST payment_card", cardRec.Body.String(), canaries)
	var cardDTO VaultItemDTO
	if err := json.Unmarshal(cardRec.Body.Bytes(), &cardDTO); err != nil {
		t.Fatalf("unmarshal payment_card: %v", err)
	}
	if cardDTO.ID == "" || cardDTO.CardBrand != "visa" || cardDTO.CardLast4 != "4242" || !cardDTO.HasCVV || cardDTO.BillingAddressID != addrDTO.ID {
		t.Fatalf("unexpected payment_card DTO: %+v", cardDTO)
	}

	// 3. Bank account
	bankRec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":          "bank_account",
		"title":         "Canary Checking",
		"bankName":      "Example Bank",
		"accountType":   "checking",
		"accountHolder": canaryHolder,
		"accountNumber": canaryAcct,
		"routingNumber": canaryRouting,
		"swiftBic":      canarySwift,
		"iban":          canaryIBAN,
		"branch":        canaryBranch,
	})
	if bankRec.Code != http.StatusCreated && bankRec.Code != http.StatusOK {
		t.Fatalf("POST bank_account status=%d body=%s", bankRec.Code, bankRec.Body.String())
	}
	assertNoCanaryLeak5Variants(t, "POST bank_account", bankRec.Body.String(), canaries)
	var bankDTO VaultItemDTO
	if err := json.Unmarshal(bankRec.Body.Bytes(), &bankDTO); err != nil {
		t.Fatalf("unmarshal bank_account: %v", err)
	}
	if bankDTO.ID == "" || bankDTO.BankName != "Example Bank" || bankDTO.AccountType != "checking" || bankDTO.AccountLast4 != "7654" {
		t.Fatalf("unexpected bank_account DTO: %+v", bankDTO)
	}

	// Verify list & status endpoints leak zero canaries and short CVV/PIN never appear as raw JSON values.
	for _, ep := range []string{"/api/vault/items", "/api/vault/status"} {
		rec := doJSON(t, h, http.MethodGet, ep, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", ep, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		assertNoCanaryLeak5Variants(t, "GET "+ep, body, canaries)
		for _, shortSec := range []string{`"` + canaryCVV + `"`, `"` + canaryPIN + `"`} {
			if strings.Contains(body, shortSec) {
				t.Fatalf("GET %s leaked short secret %s", ep, shortSec)
			}
		}
		for _, forbidden := range []string{`"pan"`, `"cvv"`, `"cardPin"`, `"accountNumber"`, `"routingNumber"`, `"swiftBic"`, `"iban"`, `"line1"`, `"postalCode"`} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("GET %s leaked forbidden key %s", ep, forbidden)
			}
		}
	}

	// Single-item GET must remain disallowed (405) for all 3 new types.
	for _, id := range []string{addrDTO.ID, cardDTO.ID, bankDTO.ID} {
		getRec := doJSON(t, h, http.MethodGet, "/api/vault/items/"+id, nil)
		if getRec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET /api/vault/items/%s status=%d, want 405 body=%s", id, getRec.Code, getRec.Body.String())
		}
		assertNoCanaryLeak5Variants(t, "GET /api/vault/items/{id}", getRec.Body.String(), canaries)
	}
}

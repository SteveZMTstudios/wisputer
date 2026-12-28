package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"wisputer/internal/auth"
)

const (
	passkeyCookie    = "wisputer_webauthn"
	maxWebauthnItems = 128
	maxCBORDepth     = 8
	maxCBORItems     = 64
	maxCBORBytes     = 1 << 20
)

type webauthnChallenge struct {
	kind       string
	challenge  string
	rpID       string
	origin     string
	userHandle string
	expires    time.Time
}

type webauthnManager struct {
	mu    sync.Mutex
	items map[string]webauthnChallenge
}

func newWebauthnManager() *webauthnManager {
	return &webauthnManager{items: map[string]webauthnChallenge{}}
}

func (m *webauthnManager) put(c webauthnChallenge, now time.Time) (string, []byte, error) {
	idBytes := make([]byte, 24)
	chBytes := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return "", nil, err
	}
	if _, err := rand.Read(chBytes); err != nil {
		return "", nil, err
	}
	c.challenge = b64u(chBytes)
	c.expires = now.Add(5 * time.Minute)
	id := b64u(idBytes)
	m.mu.Lock()
	for k, v := range m.items {
		if now.After(v.expires) {
			delete(m.items, k)
		}
	}
	if len(m.items) >= maxWebauthnItems {
		var oldestKey string
		var oldest time.Time
		for k, v := range m.items {
			if oldestKey == "" || v.expires.Before(oldest) {
				oldestKey, oldest = k, v.expires
			}
		}
		if oldestKey != "" {
			delete(m.items, oldestKey)
		}
	}
	m.items[id] = c
	m.mu.Unlock()
	return id, chBytes, nil
}

func (m *webauthnManager) take(id, kind string, now time.Time) (webauthnChallenge, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok || c.kind != kind || now.After(c.expires) {
		delete(m.items, id)
		return webauthnChallenge{}, false
	}
	delete(m.items, id)
	return c, true
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
func unb64u(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// passkeyRP derives RP ID and origin from the HTTPS host the browser used.
func (s *Server) passkeyRP(r *http.Request) (string, string, error) {
	hostPort := s.requestHost(r)
	if hostPort == "" {
		return "", "", errors.New("missing Host")
	}
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.Trim(host, "[]")
	}
	scheme := s.requestScheme(r)
	if scheme != "https" && host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return "", "", errors.New("Passkeys require HTTPS and a domain name (or localhost for development)")
	}
	return host, scheme + "://" + hostPort, nil
}

func (s *Server) setPasskeyCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: passkeyCookie, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.requestIsHTTPS(r), MaxAge: maxAge})
}

func (s *Server) passkeyChallengeCookie(r *http.Request) string {
	c, err := r.Cookie(passkeyCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) passkeyChallengeFor(w http.ResponseWriter, r *http.Request, id string) {
	s.setPasskeyCookie(w, r, id, 300)
}

// --- minimal CBOR decoder (definite lengths) ---------------------------------

func cborDecode(data []byte) (value any, rest []byte, err error) {
	defer func() {
		if recover() != nil {
			value, rest, err = nil, nil, errors.New("invalid CBOR")
		}
	}()
	return cborDecodeDepth(data, 0)
}

func cborDecodeDepth(data []byte, depth int) (any, []byte, error) {
	if depth > maxCBORDepth {
		return nil, nil, errors.New("CBOR nesting too deep")
	}
	if len(data) == 0 {
		return nil, nil, errors.New("empty CBOR")
	}
	ib := data[0]
	major, ai := ib>>5, ib&31
	pos := 1
	var val uint64
	switch {
	case ai < 24:
		val = uint64(ai)
	case ai == 24:
		if len(data) < pos+1 {
			return nil, nil, errors.New("truncated CBOR")
		}
		val = uint64(data[pos])
		pos++
	case ai == 25:
		if len(data) < pos+2 {
			return nil, nil, errors.New("truncated CBOR")
		}
		val = uint64(binary.BigEndian.Uint16(data[pos:]))
		pos += 2
	case ai == 26:
		if len(data) < pos+4 {
			return nil, nil, errors.New("truncated CBOR")
		}
		val = uint64(binary.BigEndian.Uint32(data[pos:]))
		pos += 4
	case ai == 27:
		if len(data) < pos+8 {
			return nil, nil, errors.New("truncated CBOR")
		}
		val = binary.BigEndian.Uint64(data[pos:])
		pos += 8
	default:
		return nil, nil, errors.New("unsupported CBOR length")
	}
	readN := func(n uint64) ([]byte, error) {
		if n > maxCBORBytes || n > uint64(len(data)-pos) {
			return nil, errors.New("truncated CBOR payload")
		}
		b := data[pos : pos+int(n)]
		pos += int(n)
		return b, nil
	}
	switch major {
	case 0:
		if val > uint64(^uint64(0)>>1) {
			return nil, nil, errors.New("CBOR integer overflow")
		}
		return int64(val), data[pos:], nil
	case 1:
		if val > uint64(^uint64(0)>>1) {
			return nil, nil, errors.New("CBOR integer overflow")
		}
		return -1 - int64(val), data[pos:], nil
	case 2:
		b, err := readN(val)
		if err != nil {
			return nil, nil, err
		}
		return append([]byte(nil), b...), data[pos:], nil
	case 3:
		b, err := readN(val)
		if err != nil {
			return nil, nil, err
		}
		return string(b), data[pos:], nil
	case 4:
		rest := data[pos:]
		if val > maxCBORItems || val > uint64(len(rest)) {
			return nil, nil, errors.New("CBOR array too large")
		}
		arr := make([]any, 0, int(val))
		for i := uint64(0); i < val; i++ {
			var v any
			var err error
			v, rest, err = cborDecodeDepth(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			arr = append(arr, v)
		}
		return arr, rest, nil
	case 5:
		rest := data[pos:]
		if val > maxCBORItems || val > uint64(len(rest))/2 {
			return nil, nil, errors.New("CBOR map too large")
		}
		mp := make(map[any]any, int(val))
		for i := uint64(0); i < val; i++ {
			var k, v any
			var err error
			k, rest, err = cborDecodeDepth(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			v, rest, err = cborDecodeDepth(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			if k != nil {
				switch k.(type) {
				case int64, string, bool:
					mp[k] = v
				}
			}
		}
		return mp, rest, nil
	case 6:
		if depth+1 > maxCBORDepth {
			return nil, nil, errors.New("CBOR nesting too deep")
		}
		return cborDecodeDepth(data[pos:], depth+1)
	case 7:
		switch ai {
		case 20:
			return false, data[pos:], nil
		case 21:
			return true, data[pos:], nil
		case 22:
			return nil, data[pos:], nil
		}
		return nil, nil, errors.New("unsupported CBOR simple value")
	}
	return nil, nil, errors.New("invalid CBOR")
}

func cborMap(v any) (map[any]any, bool) {
	m, ok := v.(map[any]any)
	return m, ok
}

func cborUint(v any) (uint64, bool) {
	n, ok := v.(int64)
	if !ok || n < 0 {
		return 0, false
	}
	return uint64(n), true
}

// --- WebAuthn data validation ------------------------------------------------

type parsedAuthData struct {
	rpHash []byte
	flags  byte
	count  uint32
	credID []byte
	pub    *ecdsa.PublicKey
}

func parseAuthData(b []byte) (parsedAuthData, error) {
	var out parsedAuthData
	if len(b) < 37 {
		return out, errors.New("authData too short")
	}
	out.rpHash = b[:32]
	out.flags = b[32]
	out.count = binary.BigEndian.Uint32(b[33:37])
	pos := 37
	if out.flags&0x40 == 0 {
		return out, nil
	}
	if len(b) < pos+18 {
		return out, errors.New("attested credential data too short")
	}
	pos += 16
	credLen := int(binary.BigEndian.Uint16(b[pos : pos+2]))
	pos += 2
	if credLen <= 0 || credLen > 1023 || len(b) < pos+credLen {
		return out, errors.New("invalid credential id length")
	}
	out.credID = append([]byte(nil), b[pos:pos+credLen]...)
	pos += credLen
	keyVal, _, err := cborDecode(b[pos:])
	if err != nil {
		return out, err
	}
	km, ok := cborMap(keyVal)
	if !ok {
		return out, errors.New("credential key is not a CBOR map")
	}
	kty, _ := cborUint(km[int64(1)])
	algVal, _ := km[int64(3)].(int64)
	crv, _ := cborUint(km[int64(-1)])
	if kty != 2 || algVal != -7 || crv != 1 {
		return out, errors.New("only ES256 (P-256) passkeys are supported")
	}
	x, ok1 := km[int64(-2)].([]byte)
	y, ok2 := km[int64(-3)].([]byte)
	if !ok1 || !ok2 || len(x) != 32 || len(y) != 32 {
		return out, errors.New("invalid P-256 public key")
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	if !elliptic.P256().IsOnCurve(pub.X, pub.Y) {
		return out, errors.New("public key is not on P-256")
	}
	out.pub = pub
	return out, nil
}

func parseClientData(raw []byte, wantType, wantChallenge, wantOrigin string) error {
	var cd struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin *bool  `json:"crossOrigin"`
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return errors.New("invalid clientDataJSON")
	}
	if cd.Type != wantType {
		return errors.New("unexpected clientData type")
	}
	if strings.TrimRight(cd.Challenge, "=") != wantChallenge {
		return errors.New("challenge mismatch")
	}
	if cd.Origin != wantOrigin {
		return fmt.Errorf("origin mismatch: got %q", cd.Origin)
	}
	if cd.CrossOrigin != nil && *cd.CrossOrigin {
		return errors.New("cross-origin WebAuthn is not accepted")
	}
	return nil
}

func verifyAssertion(clientDataRaw, authData, sig []byte, ch webauthnChallenge, cred auth.PasskeyCredential) (uint32, error) {
	if cred.ID == "" {
		return 0, errors.New("unknown passkey")
	}
	ad, err := parseAuthData(authData)
	if err != nil {
		return 0, err
	}
	if ad.flags&0x01 == 0 {
		return 0, errors.New("user presence is required")
	}
	wantRP := sha256.Sum256([]byte(ch.rpID))
	if !bytes.Equal(ad.rpHash, wantRP[:]) {
		return 0, errors.New("rpIdHash mismatch")
	}
	if err := parseClientData(clientDataRaw, "webauthn.get", ch.challenge, ch.origin); err != nil {
		return 0, err
	}
	xb, err := unb64u(cred.PublicKeyX)
	if err != nil || len(xb) != 32 {
		return 0, errors.New("stored public key X invalid")
	}
	yb, err := unb64u(cred.PublicKeyY)
	if err != nil || len(yb) != 32 {
		return 0, errors.New("stored public key Y invalid")
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}
	cdHash := sha256.Sum256(clientDataRaw)
	signedHash := sha256.Sum256(append(append([]byte(nil), authData...), cdHash[:]...))
	if !ecdsa.VerifyASN1(pub, signedHash[:], sig) {
		return 0, errors.New("signature verification failed")
	}
	if cred.SignCount > 0 && ad.count <= cred.SignCount {
		return 0, errors.New("authenticator sign counter did not increase")
	}
	return ad.count, nil
}

// --- handlers -----------------------------------------------------------------

func (s *Server) allowPasskeyOptions(r *http.Request) bool {
	ip := "unknown"
	if pip := s.clientIP(r); pip != nil {
		ip = pip.String()
	}
	_, ok := s.WebAuthnLim.Allow("webauthn:"+ip, s.nowTime())
	return ok
}

func (s *Server) handlePasskeyRegisterOptions(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	if !s.allowPasskeyOptions(r) {
		s.writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "too many passkey requests; retry shortly"})
		return
	}
	rpID, origin, err := s.passkeyRP(r)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	userHandle := s.Passkeys.UserHandle()
	var uh []byte
	if userHandle != "" {
		uh, _ = unb64u(userHandle)
	}
	if len(uh) == 0 {
		uh = make([]byte, 16)
		if _, err := rand.Read(uh); err != nil {
			s.writeError(w, r, http.StatusInternalServerError, "failed", err.Error(), 0)
			return
		}
		userHandle = b64u(uh)
	}
	now := s.nowTime()
	id, ch, err := s.webauthn.put(webauthnChallenge{kind: "register", rpID: rpID, origin: origin, userHandle: userHandle}, now)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "failed", err.Error(), 0)
		return
	}
	s.passkeyChallengeFor(w, r, id)
	exclude := []map[string]any{}
	for _, c := range s.Passkeys.List() {
		if raw, err := unb64u(c.ID); err == nil {
			exclude = append(exclude, map[string]any{"type": "public-key", "id": b64u(raw), "transports": []string{"internal", "usb", "nfc", "ble"}})
		}
	}
	deviceUser := s.Config().Auth.DeviceUser
	opts := map[string]any{
		"challenge": b64u(ch),
		"rp":        map[string]any{"name": "wisputer", "id": rpID},
		"user": map[string]any{
			"id": userHandle, "name": deviceUser + "@" + rpID, "displayName": s.hostname() + " · " + deviceUser,
		},
		"pubKeyCredParams":       []map[string]any{{"type": "public-key", "alg": -7}},
		"timeout":                60000,
		"attestation":            "none",
		"excludeCredentials":     exclude,
		"authenticatorSelection": map[string]any{"residentKey": "preferred", "userVerification": "preferred"},
	}
	_ = tr
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
}

type passkeyRegistrationResponse struct {
	ID       string `json:"id"`
	RawID    string `json:"rawId"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Response struct {
		ClientDataJSON    string `json:"clientDataJSON"`
		AttestationObject string `json:"attestationObject"`
	} `json:"response"`
}

func (s *Server) handlePasskeyRegisterVerify(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body passkeyRegistrationResponse
	if !s.decodeJSONBody(w, r, &body) {
		return
	}
	ctx := r.Context()
	_ = ctx
	ch, ok := s.webauthn.take(s.passkeyChallengeCookie(r), "register", s.nowTime())
	if !ok {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": tr.T("注册已过期，重试。", "Registration expired. Try again.")})
		return
	}
	s.setPasskeyCookie(w, r, "", -1)
	cdRaw, err := unb64u(body.Response.ClientDataJSON)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid clientDataJSON"})
		return
	}
	if err := parseClientData(cdRaw, "webauthn.create", ch.challenge, ch.origin); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	attRaw, err := unb64u(body.Response.AttestationObject)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid attestationObject"})
		return
	}
	attVal, _, err := cborDecode(attRaw)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid attestation CBOR"})
		return
	}
	att, ok := cborMap(attVal)
	if !ok {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid attestation map"})
		return
	}
	authData, ok := att["authData"].([]byte)
	if !ok {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "missing authData"})
		return
	}
	ad, err := parseAuthData(authData)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if ad.flags&0x01 == 0 || ad.flags&0x40 == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": tr.T("认证器未返回有效凭证数据", "Authenticator did not return credential data")})
		return
	}
	wantRP := sha256.Sum256([]byte(ch.rpID))
	if !bytes.Equal(ad.rpHash, wantRP[:]) {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "rpIdHash mismatch"})
		return
	}
	rawID := ad.credID
	if body.RawID != "" {
		if b, err := unb64u(body.RawID); err == nil && !bytes.Equal(b, rawID) {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "credential id mismatch"})
			return
		}
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = fmt.Sprintf("Passkey %s", s.nowTime().Format("2006-01-02 15:04"))
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	cred := auth.PasskeyCredential{
		ID: b64u(rawID), PublicKeyX: b64u(ad.pub.X.FillBytes(make([]byte, 32))),
		PublicKeyY: b64u(ad.pub.Y.FillBytes(make([]byte, 32))),
		UserHandle: ch.userHandle, Name: name, SignCount: ad.count, Created: s.nowTime(),
	}
	if err := s.Passkeys.Add(cred); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": tr.T("已创建 Passkey 凭证。", "Passkey credential created.")})
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	id := formField(r, "id")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/settings"
	}
	if id == "" {
		s.redirectFlash(w, r, back, "warning", tr.T("Passkey 不存在或已删除。", "Passkey not found or already removed."))
		return
	}
	removed, err := s.Passkeys.Remove(id)
	if err != nil {
		s.log.Error("persist passkey delete", "err", err)
		s.redirectFlash(w, r, back, "danger", tr.T("无法保存 Passkey 状态", "Could not persist passkey state"))
		return
	}
	if !removed {
		s.redirectFlash(w, r, back, "warning", tr.T("Passkey 不存在或已删除。", "Passkey not found or already removed."))
		return
	}
	s.redirectFlash(w, r, back, "success", tr.T("已删除 Passkey。", "Passkey removed."))
}

func (s *Server) handlePasskeyLoginOptions(w http.ResponseWriter, r *http.Request) {
	if !s.loginOriginAllowed(r) {
		s.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "cross-site login request refused"})
		return
	}
	if !s.allowPasskeyOptions(r) {
		s.writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "too many passkey requests; retry shortly"})
		return
	}
	rpID, origin, err := s.passkeyRP(r)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	now := s.nowTime()
	id, ch, err := s.webauthn.put(webauthnChallenge{kind: "login", rpID: rpID, origin: origin}, now)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.passkeyChallengeFor(w, r, id)
	opts := map[string]any{
		"challenge": b64u(ch), "rpId": rpID, "timeout": 60000,
		"userVerification": "preferred", "allowCredentials": []any{},
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
}

type passkeyAssertionResponse struct {
	ID        string `json:"id"`
	RawID     string `json:"rawId"`
	Type      string `json:"type"`
	Temporary bool   `json:"temporary"`
	Next      string `json:"next"`
	Response  struct {
		ClientDataJSON    string `json:"clientDataJSON"`
		AuthenticatorData string `json:"authenticatorData"`
		Signature         string `json:"signature"`
		UserHandle        string `json:"userHandle"`
	} `json:"response"`
}

func (s *Server) handlePasskeyLoginVerify(w http.ResponseWriter, r *http.Request) {
	if !s.loginOriginAllowed(r) {
		s.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "cross-site login request refused"})
		return
	}
	var body passkeyAssertionResponse
	if !s.decodeJSONBody(w, r, &body) {
		return
	}
	now := s.nowTime()
	ip := "unknown"
	if pip := s.clientIP(r); pip != nil {
		ip = pip.String()
	}
	limKey := "login:" + ip
	if wait, ok := s.LoginLim.Check(limKey, now); !ok {
		secs := int(wait.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", fmt.Sprintf("%d", secs))
		s.writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": fmt.Sprintf("too many attempts; retry in %d s", secs)})
		return
	}
	ch, ok := s.webauthn.take(s.passkeyChallengeCookie(r), "login", now)
	if !ok {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "login challenge expired; try again"})
		return
	}
	s.setPasskeyCookie(w, r, "", -1)
	credID := body.ID
	if credID == "" {
		credID = body.RawID
	}
	if b, err := unb64u(credID); err == nil {
		credID = b64u(b)
	}
	cred, found := s.Passkeys.Find(credID)
	if !found {
		s.LoginLim.Fail(limKey, now)
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unknown passkey"})
		return
	}
	cdRaw, e1 := unb64u(body.Response.ClientDataJSON)
	adRaw, e2 := unb64u(body.Response.AuthenticatorData)
	sig, e3 := unb64u(body.Response.Signature)
	if e1 != nil || e2 != nil || e3 != nil {
		s.LoginLim.Fail(limKey, now)
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid passkey response encoding"})
		return
	}
	counter, err := verifyAssertion(cdRaw, adRaw, sig, ch, cred)
	if err != nil {
		s.LoginLim.Fail(limKey, now)
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if body.Response.UserHandle != "" && cred.UserHandle != "" {
		if uh, err := unb64u(body.Response.UserHandle); err == nil && b64u(uh) != cred.UserHandle {
			s.LoginLim.Fail(limKey, now)
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "user handle mismatch"})
			return
		}
	}
	if err := s.Passkeys.UpdateCounter(cred.ID, counter, now); err != nil {
		s.log.Error("persist passkey counter", "err", err)
		s.LoginLim.Fail(limKey, now)
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "could not update passkey counter"})
		return
	}
	s.LoginLim.Success(limKey)
	cfg := s.Config()
	lifetime := time.Duration(cfg.Session.RememberDays) * 24 * time.Hour
	persistent := !body.Temporary
	if body.Temporary {
		lifetime = time.Duration(cfg.Session.TemporaryHours) * time.Hour
	}
	token, sess, err := s.Sessions.Create("passkey", ip, r.UserAgent(), now, lifetime, persistent)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "could not create session"})
		return
	}
	s.setSessionCookie(w, r, token, int(lifetime.Seconds()))
	s.log.Info("passkey login", "ip", ip, "session", sess.ID, "credential", credID[:min(len(credID), 8)])
	next := safeNext(body.Next)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": next})
}

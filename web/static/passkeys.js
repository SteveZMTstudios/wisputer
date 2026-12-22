/* WebAuthn/FIDO2 passkeys: create from Settings, sign in from the login page. */
(function () {
  "use strict";
  var regBtn = document.getElementById("passkey-register");
  var loginBtn = document.getElementById("passkey-login");
  if (!regBtn && !loginBtn) return;

  function csrf() {
    var m = document.querySelector('meta[name="csrf-token"]');
    return m ? m.getAttribute("content") : "";
  }
  function b64uToBuf(s) {
    s = String(s).replace(/-/g, "+").replace(/_/g, "/");
    var pad = s.length % 4;
    if (pad) s += "====".slice(pad);
    var raw = atob(s);
    var out = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
    return out.buffer;
  }
  function bufToB64u(buf) {
    if (!buf) return "";
    var bytes = new Uint8Array(buf);
    var s = "";
    for (var i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }
  function setStatus(el, text, bad) {
    if (!el) return;
    el.textContent = text;
    el.className = "small mt-2 " + (bad ? "text-danger" : "text-success");
  }
  async function postJSON(url, body) {
    var r = await fetch(url, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() },
      body: JSON.stringify(body || {})
    });
    var data = {};
    try { data = await r.json(); } catch (e) {}
    if (!r.ok || data.ok === false) throw new Error(data.error || ("HTTP " + r.status));
    return data;
  }
  function webAuthnError(e) {
    if (e && e.name === "NotAllowedError") return "Passkey operation was cancelled or timed out.";
    if (e && e.name === "InvalidStateError") return "This passkey is already registered on this device.";
    if (e && e.name === "SecurityError") return "Passkeys require HTTPS and a matching domain name.";
    return (e && e.message) || String(e);
  }
  function available() {
    return !!(window.PublicKeyCredential && navigator.credentials && navigator.credentials.create && window.isSecureContext);
  }

  if (regBtn) {
    var regStatus = document.getElementById("passkey-register-status");
    regBtn.addEventListener("click", async function () {
      if (!available()) {
        setStatus(regStatus, "Passkeys require HTTPS (or localhost) in a browser with WebAuthn support.", true);
        return;
      }
      regBtn.disabled = true;
      setStatus(regStatus, "Waiting for the authenticator / passkey prompt…", false);
      try {
        var begin = await postJSON("/passkeys/register/options", {});
        var opts = begin.options;
        var pk = {
          challenge: b64uToBuf(opts.challenge),
          rp: opts.rp,
          user: { id: b64uToBuf(opts.user.id), name: opts.user.name, displayName: opts.user.displayName },
          pubKeyCredParams: opts.pubKeyCredParams,
          timeout: opts.timeout,
          attestation: opts.attestation || "none",
          authenticatorSelection: opts.authenticatorSelection,
          excludeCredentials: (opts.excludeCredentials || []).map(function (c) {
            return { type: c.type, id: b64uToBuf(c.id), transports: c.transports };
          })
        };
        var cred = await navigator.credentials.create({ publicKey: pk });
        var nameEl = document.getElementById("passkey-name");
        var payload = {
          id: cred.id, rawId: bufToB64u(cred.rawId), type: cred.type,
          name: nameEl ? nameEl.value : "",
          response: {
            clientDataJSON: bufToB64u(cred.response.clientDataJSON),
            attestationObject: bufToB64u(cred.response.attestationObject)
          }
        };
        await postJSON("/passkeys/register/verify", payload);
        setStatus(regStatus, "Passkey created; reloading…", false);
        window.location.reload();
      } catch (e) {
        setStatus(regStatus, webAuthnError(e), true);
        regBtn.disabled = false;
      }
    });
  }

  if (loginBtn) {
    var loginStatus = document.getElementById("passkey-login-status");
    loginBtn.addEventListener("click", async function () {
      if (!available()) {
        setStatus(loginStatus, "Passkeys require HTTPS (or localhost) in a browser with WebAuthn support.", true);
        return;
      }
      loginBtn.disabled = true;
      setStatus(loginStatus, "Waiting for your passkey…", false);
      try {
        var begin = await postJSON("/passkeys/login/options", {});
        var opts = begin.options;
        var pk = {
          challenge: b64uToBuf(opts.challenge),
          rpId: opts.rpId,
          timeout: opts.timeout,
          userVerification: opts.userVerification || "preferred",
          allowCredentials: []
        };
        var cred = await navigator.credentials.get({ publicKey: pk });
        var response = {
          clientDataJSON: bufToB64u(cred.response.clientDataJSON),
          authenticatorData: bufToB64u(cred.response.authenticatorData),
          signature: bufToB64u(cred.response.signature)
        };
        if (cred.response.userHandle) response.userHandle = bufToB64u(cred.response.userHandle);
        var temp = document.getElementById("temporary");
        var nextEl = document.querySelector('form[action="/login"] input[name="next"]');
        var out = await postJSON("/passkeys/login/verify", {
          id: cred.id, rawId: bufToB64u(cred.rawId), type: cred.type,
          temporary: !!(temp && temp.checked),
          next: nextEl ? nextEl.value : "/",
          response: response
        });
        window.location.href = out.redirect || "/";
      } catch (e) {
        setStatus(loginStatus, webAuthnError(e), true);
        loginBtn.disabled = false;
      }
    });
  }
})();

// Run the passkey ceremonies for buttons marked data-passkey="register" or "sign-in".
// A button with data-name-field sends that field's value as the name of the passkey it registers.
// The server sends WebAuthn options as JSON with base64url binary fields, and takes the browser's answer the same way.
"use strict";

function decode(text) {
  const base64 = text.replace(/-/g, "+").replace(/_/g, "/");
  return Uint8Array.from(atob(base64), (character) => character.charCodeAt(0));
}

function encode(buffer) {
  let binary = "";
  for (const byte of new Uint8Array(buffer)) {
    binary += String.fromCharCode(byte);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

async function post(url, body) {
  const response = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    credentials: "same-origin",
  });
  const answer = await response.json();
  if (!response.ok) {
    throw new Error(answer.message || "The server refused the passkey.");
  }
  return answer;
}

function credentialDescriptors(descriptors) {
  return (descriptors || []).map((descriptor) => ({ ...descriptor, id: decode(descriptor.id) }));
}

async function register(endpoint, begin) {
  const options = (await post(endpoint + "/begin", begin)).publicKey;
  options.challenge = decode(options.challenge);
  options.user.id = decode(options.user.id);
  options.excludeCredentials = credentialDescriptors(options.excludeCredentials);
  const credential = await navigator.credentials.create({ publicKey: options });
  return post(endpoint + "/finish", {
    id: credential.id,
    rawId: encode(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment || undefined,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      clientDataJSON: encode(credential.response.clientDataJSON),
      attestationObject: encode(credential.response.attestationObject),
      transports: credential.response.getTransports ? credential.response.getTransports() : [],
    },
  });
}

async function signIn(endpoint) {
  const options = (await post(endpoint + "/begin", {})).publicKey;
  options.challenge = decode(options.challenge);
  options.allowCredentials = credentialDescriptors(options.allowCredentials);
  const credential = await navigator.credentials.get({ publicKey: options });
  const response = {
    clientDataJSON: encode(credential.response.clientDataJSON),
    authenticatorData: encode(credential.response.authenticatorData),
    signature: encode(credential.response.signature),
  };
  if (credential.response.userHandle) {
    response.userHandle = encode(credential.response.userHandle);
  }
  return post(endpoint + "/finish", {
    id: credential.id,
    rawId: encode(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment || undefined,
    clientExtensionResults: credential.getClientExtensionResults(),
    response,
  });
}

const ceremonies = { register, "sign-in": signIn };

for (const button of document.querySelectorAll("[data-passkey]")) {
  button.addEventListener("click", async () => {
    const status = document.getElementById("passkey-status");
    if (!window.PublicKeyCredential) {
      status.textContent = "This browser does not support passkeys.";
      return;
    }
    const nameField = button.dataset.nameField && document.getElementById(button.dataset.nameField);
    if (nameField && !nameField.reportValidity()) {
      return;
    }
    const begin = nameField ? { name: nameField.value } : {};
    button.disabled = true;
    status.textContent = "Waiting for your passkey…";
    try {
      const answer = await ceremonies[button.dataset.passkey](button.dataset.endpoint, begin);
      window.location.assign(answer.location);
    } catch (error) {
      status.textContent = error.message;
      button.disabled = false;
    }
  });
}

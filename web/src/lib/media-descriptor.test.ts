import assert from "node:assert/strict";
import { Buffer } from "node:buffer";
import test from "node:test";

import { decryptMediaDescriptorPayload, parseMediaDescriptor, type SealedMediaDescriptor } from "./media-descriptor";

const testIV = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
const placeholder = {
    iv: Buffer.from(testIV).toString("base64url"),
    ciphertext: Buffer.alloc(17, 0xff).toString("base64url"),
};
const payload = {
    url: "https://media.example/video.mp4?signature=a%2Bb",
    expiresAt: 2_000_000_000_123,
    nonce: "__8",
};

function importTestKey(bytes = 32, fill = 0) {
    return crypto.subtle.importKey("raw", new Uint8Array(bytes).fill(fill), "AES-GCM", false, ["encrypt", "decrypt"]);
}

async function sealTestPayload(key: CryptoKey, plaintext: string, aad = "bashart:media-descriptor:v1"): Promise<SealedMediaDescriptor> {
    const encoder = new TextEncoder();
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: encoder.encode(aad), tagLength: 128 }, key, encoder.encode(plaintext));
    return { iv: Buffer.from(iv).toString("base64url"), ciphertext: Buffer.from(ciphertext).toString("base64url") };
}

test("parseMediaDescriptor preserves the three origins and optional metadata", () => {
    for (const origin of ["direct", "store", "cleaned"]) {
        assert.deepEqual(parseMediaDescriptor({ origin }), { origin });
    }
    const descriptor = { origin: "store", resourceId: "resource-1", mimeType: "image/png", sizeBytes: 0, sha256: "f".repeat(64), sealed: placeholder };
    assert.deepEqual(parseMediaDescriptor({ ...descriptor, url: payload.url, sealed: { ...placeholder, url: payload.url } }), descriptor);
});

test("parseMediaDescriptor rejects malformed shape, length and base64url input", () => {
    const descriptor = { origin: "direct", sealed: placeholder };
    for (const invalid of [
        null,
        [],
        { ...descriptor, origin: "buffer" },
        { ...descriptor, origin: "cleaned" },
        { ...descriptor, sealed: null },
        { ...descriptor, resourceId: "" },
        { ...descriptor, mimeType: 7 },
        { ...descriptor, sizeBytes: -1 },
        { ...descriptor, sizeBytes: 2.5 },
        { ...descriptor, sha256: null },
        { ...descriptor, sealed: { ...placeholder, iv: "AA" } },
        { ...descriptor, sealed: { ...placeholder, iv: `${placeholder.iv}=` } },
        { ...descriptor, sealed: { ...placeholder, ciphertext: "A" } },
        { ...descriptor, sealed: { ...placeholder, ciphertext: Buffer.alloc(16).toString("base64url") } },
        { ...descriptor, sealed: { ...placeholder, ciphertext: `${placeholder.ciphertext.slice(0, -1)}9` } },
        { ...descriptor, sealed: { ...placeholder, ciphertext: placeholder.ciphertext.replace(/_/g, "/") } },
    ]) {
        assert.throws(() => parseMediaDescriptor(invalid), /media descriptor/);
    }
});

test("decryptMediaDescriptorPayload authenticates AES-256-GCM and returns the exact wire payload", async () => {
    const key = await importTestKey();
    const wire = await sealTestPayload(key, JSON.stringify(payload));
    const { sealed } = parseMediaDescriptor({ origin: "direct", sealed: wire });
    assert.ok(sealed);
    assert.deepEqual(await decryptMediaDescriptorPayload(sealed, key), payload);

    const relativePayload = { ...payload, url: "/api/resources/example?signature=a%2Bb" };
    const relativeWire = await sealTestPayload(key, JSON.stringify(relativePayload));
    assert.deepEqual(await decryptMediaDescriptorPayload(relativeWire, key), relativePayload);
});

test("decryptMediaDescriptorPayload rejects the wrong key size, key, AAD and tag", async () => {
    const key = await importTestKey();
    const json = JSON.stringify(payload);
    const sealed = await sealTestPayload(key, json);
    await assert.rejects(decryptMediaDescriptorPayload(sealed, await importTestKey(16)), /256-bit key/);
    await assert.rejects(decryptMediaDescriptorPayload(sealed, await importTestKey(32, 1)));
    await assert.rejects(decryptMediaDescriptorPayload(await sealTestPayload(key, json, "bashart:media-descriptor:v2"), key));

    const tampered = Buffer.from(sealed.ciphertext, "base64url");
    tampered[tampered.length - 1] ^= 1;
    await assert.rejects(decryptMediaDescriptorPayload({ ...sealed, ciphertext: tampered.toString("base64url") }, key));
});

test("decryptMediaDescriptorPayload rejects invalid authenticated JSON and payload fields", async () => {
    const key = await importTestKey();
    for (const plaintext of [
        `{"url":"${payload.url}"`,
        JSON.stringify({ ...payload, url: "" }),
        JSON.stringify({ ...payload, url: "javascript:void(0)" }),
        JSON.stringify({ ...payload, url: "//media.example/file" }),
        JSON.stringify({ ...payload, url: "https://user:password@media.example/file" }),
        JSON.stringify({ ...payload, expiresAt: "2000000000123" }),
        JSON.stringify({ ...payload, expiresAt: -1 }),
        JSON.stringify({ ...payload, expiresAt: 0 }),
        JSON.stringify({ ...payload, expiresAt: 1.5 }),
        JSON.stringify({ ...payload, nonce: "__8=" }),
        JSON.stringify({ ...payload, nonce: "__9" }),
    ]) {
        const sealed = await sealTestPayload(key, plaintext);
        await assert.rejects(decryptMediaDescriptorPayload(sealed, key), { message: "Invalid media descriptor payload" });
    }
});

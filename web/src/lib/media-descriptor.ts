export type SealedMediaDescriptor = {
    iv: string;
    ciphertext: string;
};

export type MediaDescriptor = {
    origin: "direct" | "store" | "cleaned";
    resourceId?: string;
    mimeType?: string;
    sizeBytes?: number;
    sha256?: string;
    sealed?: SealedMediaDescriptor;
};

export type MediaDescriptorPayload = {
    url: string;
    expiresAt: number;
    nonce: string;
};

const KEY_BITS = 256;
const IV_BYTES = 12;
const TAG_BITS = 128;
const AAD = "bashart:media-descriptor:v1";

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isNonemptyString(value: unknown): value is string {
    return typeof value === "string" && value.trim().length > 0;
}

function isNonnegativeInteger(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function isMediaDeliveryURL(value: unknown): value is string {
    if (typeof value !== "string" || /[\\ \t\r\n]/.test(value)) return false;
    const isOriginRelative = value.startsWith("/") && !value.startsWith("//");
    if (!isOriginRelative && !/^https?:\/\//i.test(value)) return false;
    try {
        const url = isOriginRelative ? new URL(value, "https://media.invalid") : new URL(value);
        return !url.username && !url.password && !url.hash;
    } catch {
        return false;
    }
}

function decodeBase64Url(value: string): Uint8Array<ArrayBuffer> | undefined {
    if (!/^[A-Za-z0-9_-]+$/.test(value) || value.length % 4 === 1) return undefined;
    const base64 = value.replace(/-/g, "+").replace(/_/g, "/");
    const binary = atob(base64);
    if (btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "") !== value) return undefined;
    return Uint8Array.from(binary, (char) => char.charCodeAt(0));
}

export async function importMediaDescriptorKey(value: unknown): Promise<CryptoKey> {
    const keyBytes = typeof value === "string" && value.length === 43 ? decodeBase64Url(value) : undefined;
    if (keyBytes?.byteLength !== KEY_BITS / 8) throw new Error("Invalid media descriptor key");
    try {
        return await crypto.subtle.importKey("raw", keyBytes, { name: "AES-GCM", length: KEY_BITS }, false, ["decrypt"]);
    } finally {
        keyBytes.fill(0);
    }
}

function decodeSealed(sealed: unknown) {
    if (!isRecord(sealed) || typeof sealed.iv !== "string" || typeof sealed.ciphertext !== "string") {
        throw new Error("Invalid sealed media descriptor");
    }
    const iv = decodeBase64Url(sealed.iv);
    if (iv?.byteLength !== IV_BYTES) throw new Error("Invalid media descriptor IV");
    const ciphertext = decodeBase64Url(sealed.ciphertext);
    if (!ciphertext || ciphertext.byteLength <= TAG_BITS / 8) throw new Error("Invalid media descriptor ciphertext");
    return { iv, ciphertext, encoded: { iv: sealed.iv, ciphertext: sealed.ciphertext } };
}

export function parseMediaDescriptor(value: unknown): MediaDescriptor {
    if (!isRecord(value)) throw new Error("Invalid media descriptor");
    const { origin, resourceId, mimeType, sizeBytes, sha256, sealed } = value;
    if (origin !== "direct" && origin !== "store" && origin !== "cleaned") throw new Error("Invalid media descriptor origin");
    if (resourceId !== undefined && !isNonemptyString(resourceId)) throw new Error("Invalid media descriptor resourceId");
    if (mimeType !== undefined && !isNonemptyString(mimeType)) throw new Error("Invalid media descriptor mimeType");
    if (sizeBytes !== undefined && !isNonnegativeInteger(sizeBytes)) throw new Error("Invalid media descriptor sizeBytes");
    if (sha256 !== undefined && !isNonemptyString(sha256)) throw new Error("Invalid media descriptor sha256");
    if (origin === "cleaned" && sealed !== undefined) throw new Error("Invalid sealed media descriptor for cleaned origin");

    return {
        origin,
        ...(resourceId !== undefined ? { resourceId } : {}),
        ...(mimeType !== undefined ? { mimeType } : {}),
        ...(sizeBytes !== undefined ? { sizeBytes } : {}),
        ...(sha256 !== undefined ? { sha256 } : {}),
        ...(sealed !== undefined ? { sealed: decodeSealed(sealed).encoded } : {}),
    };
}

/** Authenticate and decode the payload. Callers decide whether the timestamp permits use. */
export async function decryptMediaDescriptorPayload(sealed: SealedMediaDescriptor, key: CryptoKey): Promise<MediaDescriptorPayload> {
    const algorithm = key.algorithm as Partial<AesKeyAlgorithm>;
    if (key.type !== "secret" || algorithm.name !== "AES-GCM" || algorithm.length !== KEY_BITS) {
        throw new Error("Media descriptor requires an AES-GCM 256-bit key");
    }
    const { iv, ciphertext } = decodeSealed(sealed);
    const plaintext = await crypto.subtle.decrypt({ name: "AES-GCM", iv, additionalData: new TextEncoder().encode(AAD), tagLength: TAG_BITS }, key, ciphertext);

    let payload: unknown;
    try {
        payload = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(plaintext));
    } catch {
        throw new Error("Invalid media descriptor payload");
    }
    if (!isRecord(payload)) throw new Error("Invalid media descriptor payload");
    const { url, expiresAt, nonce } = payload;
    if (!isMediaDeliveryURL(url) || !isNonnegativeInteger(expiresAt) || expiresAt === 0 || typeof nonce !== "string" || !decodeBase64Url(nonce)) {
        throw new Error("Invalid media descriptor payload");
    }
    return { url, expiresAt, nonce };
}

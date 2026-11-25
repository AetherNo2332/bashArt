import { collect, emptyAlbum, type Album, type Receipt } from "./catalog";

function openDatabase(): Promise<IDBDatabase> {
    return new Promise((resolve, reject) => {
        const request = indexedDB.open("studio-film-card-collection", 2);
        request.onupgradeneeded = () => {
            const db = request.result;
            if (!db.objectStoreNames.contains("albums")) db.createObjectStore("albums");
            if (!db.objectStoreNames.contains("packs")) db.createObjectStore("packs");
        };
        request.onerror = () => reject(request.error);
        request.onsuccess = () => resolve(request.result);
    });
}

// The album and its pack receipt commit together, including when two tabs open packs.
export async function storedAlbum(owner: string, receipt?: Receipt): Promise<Album> {
    if (!owner) throw new Error("请登录后打开卡册");
    const db = await openDatabase();
    try {
        return await new Promise<Album>((resolve, reject) => {
            const tx = db.transaction(receipt ? ["albums", "packs"] : "albums", receipt ? "readwrite" : "readonly");
            const store = tx.objectStore("albums");
            const get = store.get(owner);
            let result: Album;
            get.onsuccess = () => {
                const previous: Album = get.result ?? emptyAlbum();
                result = receipt ? collect(previous, receipt) : previous;
                if (receipt) {
                    store.put(result, owner);
                    tx.objectStore("packs").add(receipt, [owner, receipt.pack, result.opened[receipt.pack]!]);
                }
            };
            tx.oncomplete = () => resolve(result);
            tx.onabort = () => reject(tx.error ?? new Error("卡册保存中断"));
            tx.onerror = () => reject(tx.error);
        });
    } finally { db.close(); }
}

export async function packReceipts(owner: string, pack: Receipt["pack"], before = Number.MAX_SAFE_INTEGER) {
    const db = await openDatabase();
    try {
        return await new Promise<{ serial: number; receipt: Receipt }[]>((resolve, reject) => {
            const tx = db.transaction("packs", "readonly");
            const rows: { serial: number; receipt: Receipt }[] = [];
            const range = IDBKeyRange.bound([owner, pack, 0], [owner, pack, before], false, true);
            const cursor = tx.objectStore("packs").openCursor(range, "prev");
            cursor.onsuccess = () => {
                const item = cursor.result;
                if (!item) return;
                rows.push({ serial: Number((item.key as IDBValidKey[])[2]), receipt: item.value });
                if (rows.length < 12) item.continue();
            };
            tx.oncomplete = () => resolve(rows);
            tx.onabort = () => reject(tx.error);
            tx.onerror = () => reject(tx.error);
        });
    } finally { db.close(); }
}
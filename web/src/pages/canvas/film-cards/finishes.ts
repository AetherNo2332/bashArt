export const finishNames = {
    holo: "镭射全息", shards: "碎闪", stars: "星闪", dust: "颗粒闪", diagonal: "斜纹闪",
    grid: "网格闪", ripple: "波纹闪", gold: "烫金", silver: "烫银", spectrum: "烫彩",
    duplex: "双闪", whiteink: "逆向镭射 · 白墨", spot: "局部闪", reverse: "反闪",
    brushed: "拉丝闪", catseye: "猫眼闪", uv: "UV 浮雕",
} as const;
export type Finish = keyof typeof finishNames;
export const finishes = Object.keys(finishNames) as Finish[];
const unmasked = finishes.filter(f => f !== "reverse" && f !== "whiteink");
export function rollFinish(masked: boolean, random = Math.random) {
    const available = masked ? finishes : unmasked;
    return available[Math.floor(random() * available.length)];
}
export type CardCount = { total: number; foils: number; finishes?: Partial<Record<Finish, number>> };
export function collectedFinishes(count?: CardCount): Finish[] {
    if (!count?.foils) return [];
    const recorded = count.finishes ?? {};
    const legacy = count.foils > Object.values(recorded).reduce((n, v) => n + v, 0);
    return finishes.filter(f => Boolean(recorded[f]) || (legacy && f === "holo"));
}

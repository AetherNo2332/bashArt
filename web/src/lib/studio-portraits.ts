import type { ArkPortraitOverview } from "@/services/api/ark-portraits";

export function studioPortraits(overview?: ArkPortraitOverview) {
    if (!overview?.enabled) return [];
    return overview.groups
        .filter((group) => group.scope === "platform" && group.kind === "virtual" && group.available && group.expiryStatus !== "expired")
        .flatMap((group) => group.assets
            .filter((asset) => asset.status === "active" && asset.assetType === "Image")
            .map((asset) => ({ asset, groupName: group.name })));
}

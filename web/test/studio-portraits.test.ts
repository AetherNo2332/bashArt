import { expect, test } from "bun:test";
import type { ArkPortraitGroup, ArkPortraitOverview } from "@/services/api/ark-portraits";
import { studioPortraits } from "../src/lib/studio-portraits";

test("official portraits only project available platform virtual groups and active images", () => {
    const assets = [{ id: "visible", status: "active", assetType: "Image" }, { id: "review", status: "pending_review", assetType: "Image" }, { id: "clip", status: "active", assetType: "Video" }];
    const base = { id: "group", name: "角色组", available: true, kind: "virtual", scope: "platform", expiryStatus: "none", assets };
    const groups = [base, { ...base, available: false }, { ...base, scope: "user" }, { ...base, kind: "real" }, { ...base, expiryStatus: "expired" }] as ArkPortraitGroup[];
    expect(studioPortraits({ enabled: true, groups } as ArkPortraitOverview).map(({ asset }) => asset.id)).toEqual(["visible"]);
    expect(studioPortraits({ enabled: false, groups } as ArkPortraitOverview)).toEqual([]);
});

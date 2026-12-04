import { expect, test } from "bun:test";
import { authorAvatarDataUri } from "../src/pages/create/inspiration-author-avatar";

test("作者在不同模板及刷新后保持同一图形头像，忽略署名前缀与大小写", () => {
    expect(authorAvatarDataUri(" @IamZvai ")).toBe(authorAvatarDataUri("iamzvai"));
    expect(authorAvatarDataUri("章鱼8̃爪铺🐙")).toBe(authorAvatarDataUri("章鱼8̃爪铺🐙"));
    expect(authorAvatarDataUri("Anissa")).not.toBe(authorAvatarDataUri("章鱼8̃爪铺🐙"));
});

test("头像在本地生成 SVG 图形，关闭动画且不把作者名写入图片", () => {
    const uri = authorAvatarDataUri("作者隐私标识");
    expect(uri).toStartWith("data:image/svg+xml");
    expect(uri).not.toContain("https://api.dicebear.com");
    const svg = decodeURIComponent(uri.slice(uri.indexOf(",") + 1));
    expect(svg).toContain("<svg");
    expect(svg).not.toContain("作者隐私标识");
    expect(svg).not.toContain("<animate");
});

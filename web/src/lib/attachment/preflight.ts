/** 每条消息最多附带的图片数。 */
export const AGENT_ATTACHMENT_MAX = 9;

const AGENT_IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/webp", "image/gif"]);

/** 同一个文件的去重键：同一次粘贴里 files 和 items 会给出同一张图。 */
export function agentAttachmentFileKey(file: Pick<File, "name" | "size" | "lastModified">) {
    return `${file.name}:${file.size}:${file.lastModified}`;
}

export type AgentAttachmentFileCheck = { accepted: File[]; problems: string[]; hasGif: boolean };

/** 粘贴、拖入、上传共用的校验：只收 PNG / JPG / WebP / GIF，单张大小和每条张数有上限，重复的跳过。 */
export function checkAgentAttachmentFiles(files: readonly File[], options: { existingCount: number; existingKeys: ReadonlySet<string>; maxBytes: number }): AgentAttachmentFileCheck {
    const seen = new Set<string>();
    const accepted: File[] = [];
    const problems: string[] = [];
    let hasGif = false;
    for (const file of files) {
        const key = agentAttachmentFileKey(file);
        if (seen.has(key)) continue;
        seen.add(key);
        if (options.existingKeys.has(key)) {
            problems.push("这张图片已经添加过");
            continue;
        }
        if (/^image\/hei[cf]/u.test(file.type) || /\.(heic|heif)$/iu.test(file.name)) {
            problems.push("暂不支持 HEIC 图片，请导出为 JPG 或 PNG 后再添加");
            continue;
        }
        if (!AGENT_IMAGE_TYPES.has(file.type)) {
            problems.push(`「${file.name || "文件"}」不是 PNG、JPG、WebP 或 GIF 图片`);
            continue;
        }
        if (file.size > options.maxBytes) {
            problems.push(`「${file.name || "图片"}」超过 ${Math.round(options.maxBytes / 1024 / 1024)}MB 上传上限`);
            continue;
        }
        if (options.existingCount + accepted.length >= AGENT_ATTACHMENT_MAX) {
            problems.push(`每条消息最多 ${AGENT_ATTACHMENT_MAX} 张图片`);
            break;
        }
        if (file.type === "image/gif") hasGif = true;
        accepted.push(file);
    }
    return { accepted, problems: [...new Set(problems)], hasGif };
}

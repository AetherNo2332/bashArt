import { describe, expect, test } from "bun:test";

import { buildNodeConfig } from "../src/components/canvas/canvas-node-prompt-config";
import { createModelChannel, defaultConfig, encodeChannelModel } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

/**
 * 面板读点迁移到 generation-contract 门面后的守卫。
 *
 * 平铺键只是迁移期读取源：节点一旦存了 generationSettings，面板读到的必须是合同值，
 * 而不是被陈旧镜像覆盖。config 节点不参与 canonicalGenerationMetadata 的镜像投影
 * （它没有生成模式），所以这里能直接暴露「读平铺键 vs 读合同」的差别。
 */
function configNode(metadata: Record<string, unknown>): CanvasNodeData {
    return {
        id: "config-1",
        type: CanvasNodeType.Config,
        title: "配置",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: metadata as CanvasNodeData["metadata"],
    };
}

function audioSpec(options: Record<string, unknown>) {
    return { version: 1, mode: "audio", prompt: "你好", options, referenceBindings: [], textInputMode: "prompt-only" };
}

describe("面板生成参数经门面读取合同真源", () => {
    test("config 节点：已存合同的音频参数优先于陈旧平铺键", () => {
        const node = configNode({
            generationSettings: audioSpec({ audioVoice: "contract-voice", audioFormat: "wav" }),
            audioVoice: "stale-voice",
            audioFormat: "mp3",
        });
        const config = buildNodeConfig({ ...defaultConfig, audioVoice: "global-voice", audioFormat: "flac" }, node, "audio", { capability: "audio" });
        expect(config.audioVoice).toBe("contract-voice");
        expect(config.audioFormat).toBe("wav");
    });

    test("普通音频节点：合同值同样优先于陈旧平铺键", () => {
        const node: CanvasNodeData = {
            id: "audio-1",
            type: CanvasNodeType.Audio,
            title: "音频",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: { generationSettings: audioSpec({ audioVoice: "contract-voice" }), audioVoice: "stale-voice" },
        };
        expect(buildNodeConfig(defaultConfig, node, "audio", { capability: "audio" }).audioVoice).toBe("contract-voice");
    });

    test("没有合同也没有生成节点选项时回落全局配置，不读平铺键", () => {
        const node = configNode({ audioVoice: "legacy-voice" });
        expect(buildNodeConfig(defaultConfig, node, "audio", { capability: "audio" }).audioVoice).toBe(defaultConfig.audioVoice);
    });

    test("当前模型选择走设定域门面，不读陈旧平铺 model", () => {
        const channel = createModelChannel({
            id: "test",
            interfaceType: "openai",
            models: ["chosen"],
            modelCosts: [{ model: "chosen", capability: "image", protocol: "opaque-plugin", billingMode: "fixed_request", unitPriceMicrocredits: 1 }],
        });
        const chosen = encodeChannelModel(channel.id, "chosen");
        const config = { ...defaultConfig, channels: [channel], model: chosen, imageModel: chosen };
        const node = configNode({
            generationSettings: { version: 1, mode: "image", prompt: "", options: {}, modelSelection: { kind: "channel", channelId: channel.id, modelKey: "chosen" }, referenceBindings: [], textInputMode: "append-sources" },
            model: "stale::model",
        });
        expect(buildNodeConfig(config, node, "image", { capability: "image" }).model).toBe(chosen);
    });
});

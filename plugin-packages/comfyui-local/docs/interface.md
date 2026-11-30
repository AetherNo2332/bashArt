# 接口字段

## 协议身份

- 插件 ID：`comfyui-local`；Provider ID：`comfyui-local`。
- 能力：`video`；场景：后台系统渠道、用户自定义渠道、画布、创作。
- 默认 Base URL：`http://127.0.0.1:8188`（部署时改成 ComfyUI 所在机器的可访问地址，写根地址、不要带子路径）。
- 四个操作都声明 `originPath`：宿主不得给路径补 `/v1` 之类的版本前缀。ComfyUI 的接口在站点根上（`/upload/image`、`/prompt`、`/history`、`/queue`），补前缀会得到 405。
- 鉴权：`none`，不发送 `Authorization`。渠道密钥只用于满足后台表单校验，可以是任意占位值。
- 创建：`POST /prompt`；查询：`GET /history/{{taskId}}`；取消：`POST /queue`。
- 素材：`POST /upload/image`（multipart），`requiresPublicMediaUrls=false`，参考图由宿主读到本地后再上传，不要求公网 URL。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 否 | ComfyUI 未启用鉴权时留空；后台渠道表单强制填写时填 `local`。该值不会出现在任何出站请求里。 |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `prompt` | string | 是 | 节点 `238.value` | 写入 `PrimitiveStringMultiline`，再连线到 `MiniMaxH3ReferenceToVideo.prompt`。 |
| `images` | media[] | 否 | 节点 `199/188/189/190/191/192` → `136.ref_images.ref_image_N` | 按 `order` 排序，最多 6 张；每张先上传到 ComfyUI 的 input 目录，再把返回的文件名填进参考图1~6，不足的槽位保留工作流自带的 `example.png`。 |
| `duration` | integer | 否 | 节点 `227.value` | 秒。工作流内的数学表达式负责换算帧数并对齐 17 帧的模数；`0` 或空值回落到 8 秒。 |
| `resolution` | string | 否 | 节点 `228.aspect_ratio` + `228.megapixels` | 一项承载两个维度：`16:9 · 1.0MP`、`16:9 · 2.0MP`、`9:16 · 1.0MP`、`9:16 · 2.0MP`、`21:9 · 1.0MP`、`21:9 · 2.0MP`。前半段换成 `ResolutionSelector` 的合法画幅标签（`16:9 (Widescreen)` / `9:16 (Portrait Widescreen)` / `21:9 (Ultrawide)`），后半段写入 `megapixels`（1.0 或 2.0）；空值或未命中按 `16:9 · 1.0MP` 处理。 |

## 工作流节点约定

插件把工作流图整体内联在 `create.body.prompt` 里，因此下列节点 ID 是契约的一部分；改动 `dancai14` 工作流结构后必须同步更新插件版本。当前内嵌的是「单采 14 步拟合特效多参生视频（显存优化版）」，与上一版只差 `267` 这个卸载节点和 `126.conditioning` 的接线。

| 节点 | class_type | 作用 |
| --- | --- | --- |
| `199` / `188` / `189` / `190` / `191` / `192` | `LoadImage` | 参考图1~6 的装载节点，`image` 由统一字段 `images` 按序覆盖，缺位保留 `example.png`。 |
| `136` | `MiniMaxH3ReferenceToVideo` | 参考图转视频主节点，`ref_image_N` 指向上面 6 个装载节点，连线保持导出时的原样。 |
| `267` | `UnloadTextEncoder` | 显存优化：采样前卸载文本编码器与 VAE（`mode: all_models`、`empty_cache: true`）。`anything` 接 `136` 透传 conditioning，输出接 `126.conditioning`，因此它是采样链上的必经节点，不能省略。 |
| `227` / `224` | `PrimitiveFloat` / `ComfyMathExpression` | 秒 → 帧数换算。 |
| `228` | `ResolutionSelector` | 输出宽高：`aspect_ratio` 与 `megapixels` 均由统一字段 `resolution` 用 `$switch` 拆开写入，`multiple` 固定 32。 |
| `238` | `PrimitiveStringMultiline` | 提示词文本，由统一字段 `prompt` 覆盖。 |
| `148` | `VHS_VideoCombine` | 输出 h264 mp4，结果出现在 `/history` 的 `outputs.148.gifs`。 |

## 请求与响应

创建请求体形如：

```json
{"prompt": {"121": {"inputs": {}, "class_type": "VAEDecodeAudio"}}, "client_id": "codeart"}
```

`prompt` 是完整的 ComfyUI API 格式图，`LoadImage` 节点与 `ref_images.ref_image_N` 连线按参考图张数生成。ComfyUI 返回 `{"prompt_id": "...", "number": 1, "node_errors": {}}`，插件取 `prompt_id` 作为任务 ID。

- 查询接口的响应是 `{ "<prompt_id>": { "status": {...}, "outputs": {...} } }`，任务未完成时返回空对象。响应映射按以下规则解析：

- 任务 ID：`prompt_id`。
- 状态：`status.status_str == "error"` 判失败；否则 `status.completed == true` 判成功；其余（含空响应）保持排队/处理中。
- 结果：从 `outputs.148.gifs` 逐项取出 `filename`、`subfolder`、`type`，拼成 `{{baseUrl}}/view?filename=...&subfolder=...&type=...` 的绝对地址。
- 结果标记 `resultEphemeral`：ComfyUI 的 output 目录会被后续任务覆盖或清理，宿主必须立即下载并转存为平台资源，不能把该地址写进画布长期数据。
- 插件声明 `detachedPolling`：提交成功后立刻释放执行位，任务调度每 15 秒回查一次 `/history`，ComfyUI 排队再久也不会占住 worker，也不会重复提交。

## 兼容边界

- 只驱动 `MiniMaxH3ReferenceToVideo` 这一条链路。换模型、换采样器或换输出节点都要重新导出一份工作流并更新插件。
- `UnloadTextEncoder`（节点 `267`）在导出文件里没有 `cnr_id`，属于 ComfyUI 侧的自定义节点包：目标机器没装或版本不匹配时，`POST /prompt` 会返回 `node_errors` 而不是静默降级。
- 噪波种子默认每次请求随机生成（`$randomInt`，1 ~ 2^53-1）；需要复现某次结果时，在 `providerOptions.comfyui-local.seed` 传入同一个整数。
- 少图依赖 placeholders：ComfyUI 的 input 目录必须存在工作流自带的 `example.png`，否则缺位槽位会因找不到文件而报错（6 张真图时不依赖它）。
- 像素预算随标签走：按「像素总量 + 32 对齐」推算，`1.0MP` 在 16:9 下约 1344 × 768、`2.0MP` 约 1888 × 1056，显存与耗时约为 1.0MP 的两倍（实际宽高以 ComfyUI 控制台打印的 `width/height` 为准，`0.9MP` 的实测值是 1280 × 736）。`BlockSparseAttention` 的 `min_tokens` 与 `ManualSigmas` 步数没有随像素预算变化，2.0MP 下若出现 OOM 或显存抖动，先在 ComfyUI 侧确认。
- `resolution` 的 6 个标签同时是定价维度：后台模型必须为每个标签配价格档，否则画布上该档位置灰、不可选。
- ComfyUI 重启后 `/history` 清空，正在轮询的任务会按上游丢弃处理直到超时，不会产生伪成功。
- 不做队列位置回查：`/history` 不返回排队信息，任务进度只区分排队/处理中/完成。
- 常见错误：上游地址出现 `/v1/upload/image` 并返回 405，说明渠道 Base URL 带了路径或操作缺少 `originPath`；ComfyUI 根地址下不存在 `/v1` 前缀。

<!-- CODEART_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "codeart.plugin/v2",
  "id": "comfyui-local",
  "name": "本地 ComfyUI 视频",
  "version": "1.3.0",
  "author": "影策社区",
  "description": "把局域网内 ComfyUI 的 MiniMax H3 多参考图生视频工作流（显存优化版，采样前卸载文本编码器/VAE）接入为视频渠道。",
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "访问令牌（可选）",
        "required": false,
        "description": "ComfyUI 未启用鉴权时留空即可；渠道表单要求填写时填 local。"
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "comfyui-local",
        "label": "本地 ComfyUI",
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation"
        ],
        "baseUrl": "http://127.0.0.1:8188",
        "detachedPolling": true,
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "none"
        },
        "parameters": [
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "238.value",
            "description": "视频提示词，写入工作流的 PrimitiveStringMultiline 文本节点。"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "199/188/189/190/191/192 LoadImage → 136.ref_images.ref_image_N",
            "description": "参考图，按 order 顺序上传后填入参考图1~6；不足 6 张的槽位保留工作流自带的 example.png 占位。"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "227.value",
            "description": "视频时长（秒），由工作流内的数学表达式换算成帧数；留空使用工作流默认 8 秒。"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "228.aspect_ratio + 228.megapixels",
            "values": [
              "16:9 · 1.0MP",
              "16:9 · 2.0MP",
              "9:16 · 1.0MP",
              "9:16 · 2.0MP",
              "21:9 · 1.0MP",
              "21:9 · 2.0MP"
            ],
            "description": "画幅 + 像素预算，形如「16:9 · 2.0MP」。前半段决定 ResolutionSelector 的 aspect_ratio，后半段决定 megapixels（1.0 或 2.0）；留空按 16:9 · 1.0MP 处理。"
          }
        ],
        "upload": {
          "kinds": [
            "image"
          ],
          "method": "POST",
          "path": "/upload/image",
          "originPath": true,
          "contentType": "multipart/form-data",
          "body": {
            "type": "input"
          },
          "files": [
            {
              "name": "image",
              "source": {
                "$ref": "media"
              },
              "filename": {
                "$concat": [
                  "ref-",
                  {
                    "$ref": "media.order"
                  },
                  ".",
                  {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$eq": [
                              {
                                "$ref": "media.mimeType"
                              },
                              "image/jpeg"
                            ]
                          },
                          "then": "jpg"
                        },
                        {
                          "when": {
                            "$eq": [
                              {
                                "$ref": "media.mimeType"
                              },
                              "image/webp"
                            ]
                          },
                          "then": "webp"
                        }
                      ],
                      "default": "png"
                    }
                  }
                ]
              }
            }
          ],
          "id": {
            "$ref": "response.name"
          }
        },
        "create": {
          "method": "POST",
          "path": "/prompt",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "prompt": {
              "121": {
                "inputs": {
                  "samples": [
                    "125",
                    0
                  ],
                  "vae": [
                    "235",
                    0
                  ]
                },
                "class_type": "VAEDecodeAudio",
                "_meta": {
                  "title": "VAE解码（音频）",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "122": {
                "inputs": {
                  "samples": [
                    "125",
                    0
                  ],
                  "vae": [
                    "234",
                    0
                  ]
                },
                "class_type": "VAEDecode",
                "_meta": {
                  "title": "VAE解码",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "123": {
                "inputs": {
                  "sampler_name": "er_sde"
                },
                "class_type": "KSamplerSelect",
                "_meta": {
                  "title": "K采样器选择",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "125": {
                "inputs": {
                  "noise": [
                    "129",
                    0
                  ],
                  "guider": [
                    "126",
                    0
                  ],
                  "sampler": [
                    "123",
                    0
                  ],
                  "sigmas": [
                    "255",
                    0
                  ],
                  "latent_image": [
                    "136",
                    1
                  ]
                },
                "class_type": "SamplerCustomAdvanced",
                "_meta": {
                  "title": "自定义采样器（高级）",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "126": {
                "inputs": {
                  "model": [
                    "165",
                    0
                  ],
                  "conditioning": [
                    "267",
                    0
                  ]
                },
                "class_type": "BasicGuider",
                "_meta": {
                  "title": "基本引导器",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "127": {
                "inputs": {
                  "unet_name": "Cobijada_H3_Hybrid_Uncensored_pruned_hybrid_int8_convrot_pruned.safetensors",
                  "weight_dtype": "default"
                },
                "class_type": "UNETLoader",
                "_meta": {
                  "title": "UNet加载器",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "129": {
                "inputs": {
                  "noise_seed": {
                    "$coalesce": [
                      {
                        "$ref": "request.providerOptions.comfyui-local.seed"
                      },
                      {
                        "$randomInt": [
                          1,
                          9007199254740991
                        ]
                      }
                    ]
                  }
                },
                "class_type": "RandomNoise",
                "_meta": {
                  "title": "随机噪波",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "136": {
                "inputs": {
                  "prompt": [
                    "238",
                    0
                  ],
                  "width": [
                    "228",
                    0
                  ],
                  "height": [
                    "228",
                    1
                  ],
                  "length": [
                    "224",
                    1
                  ],
                  "ref_image_size": "match",
                  "clip": [
                    "232",
                    0
                  ],
                  "vae": [
                    "234",
                    0
                  ],
                  "audio_vae": [
                    "235",
                    0
                  ],
                  "ref_images.ref_image_0": [
                    "199",
                    0
                  ],
                  "ref_images.ref_image_1": [
                    "188",
                    0
                  ],
                  "ref_images.ref_image_2": [
                    "189",
                    0
                  ],
                  "ref_images.ref_image_3": [
                    "190",
                    0
                  ],
                  "ref_images.ref_image_4": [
                    "191",
                    0
                  ],
                  "ref_images.ref_image_5": [
                    "192",
                    0
                  ]
                },
                "class_type": "MiniMaxH3ReferenceToVideo",
                "_meta": {
                  "title": "MiniMax H3 参考转视频",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "148": {
                "inputs": {
                  "frame_rate": 24,
                  "loop_count": 0,
                  "filename_prefix": "AnimateDiff",
                  "format": "video/h264-mp4",
                  "pix_fmt": "yuv420p",
                  "crf": 19,
                  "save_metadata": true,
                  "trim_to_audio": false,
                  "pingpong": false,
                  "save_output": true,
                  "images": [
                    "122",
                    0
                  ],
                  "audio": [
                    "121",
                    0
                  ]
                },
                "class_type": "VHS_VideoCombine",
                "_meta": {
                  "title": "Video Combine 🎥🅥🅗🅢",
                  "cnr_id": "comfyui-videohelpersuite",
                  "ver": "4ee72c065db22c9d96c2427954dc69e7b908444b"
                }
              },
              "156": {
                "inputs": {
                  "attention": "comfy kitchen attention",
                  "model": [
                    "127",
                    0
                  ]
                },
                "class_type": "ModelAttentionBackend",
                "_meta": {
                  "title": "模型注意力后端",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "165": {
                "inputs": {
                  "selection": "sol-attn",
                  "selection.tau": 1.3,
                  "start_percent": 0.2,
                  "end_percent": 1,
                  "dense_blocks": "",
                  "min_tokens": 12288,
                  "extra_tokens": 256,
                  "sink_conditioning": "exact_kv_and_rows",
                  "verbose": true,
                  "model": [
                    "156",
                    0
                  ]
                },
                "class_type": "BlockSparseAttention",
                "_meta": {
                  "title": "模型稀疏注意力",
                  "cnr_id": "comfy-core",
                  "ver": "0.37.0"
                }
              },
              "188": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.1.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "189": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.2.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "190": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.3.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "191": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.4.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "192": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.5.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "199": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.0.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "224": {
                "inputs": {
                  "expression": "max(5, round(a * 24)) + (5 - (max(5, round(a * 24)) % 17)) % 17",
                  "values.a": [
                    "227",
                    0
                  ]
                },
                "class_type": "ComfyMathExpression",
                "_meta": {
                  "title": "数学表达式",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "227": {
                "inputs": {
                  "value": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$ref": "request.duration"
                          },
                          0
                        ]
                      },
                      "then": {
                        "$ref": "request.duration"
                      },
                      "else": 8
                    }
                  }
                },
                "class_type": "PrimitiveFloat",
                "_meta": {
                  "title": "视频时长（秒）",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "228": {
                "inputs": {
                  "aspect_ratio": {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "16:9 · 1.0MP",
                                "16:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "16:9 (Widescreen)"
                        },
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "9:16 · 1.0MP",
                                "9:16 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "9:16 (Portrait Widescreen)"
                        },
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "21:9 · 1.0MP",
                                "21:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "21:9 (Ultrawide)"
                        }
                      ],
                      "default": "16:9 (Widescreen)"
                    }
                  },
                  "megapixels": {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "16:9 · 2.0MP",
                                "9:16 · 2.0MP",
                                "21:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": 2
                        }
                      ],
                      "default": 1
                    }
                  },
                  "multiple": 32
                },
                "class_type": "ResolutionSelector",
                "_meta": {
                  "title": "分辨率选择器",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "232": {
                "inputs": {
                  "clip_name": "qwen3vl_32b_minimax_h3_ultra_uncensored_heretic_int8_convrot.safetensors",
                  "type": "minimax",
                  "device": "default"
                },
                "class_type": "CLIPLoader",
                "_meta": {
                  "title": "加载CLIP",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "234": {
                "inputs": {
                  "vae_name": "minimax_h3_video_vae_fp16.safetensors"
                },
                "class_type": "VAELoader",
                "_meta": {
                  "title": "加载VAE",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "235": {
                "inputs": {
                  "vae_name": "minimax_h3_audio_vae_fp32.safetensors"
                },
                "class_type": "VAELoader",
                "_meta": {
                  "title": "加载VAE",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "238": {
                "inputs": {
                  "value": {
                    "$ref": "request.prompt"
                  }
                },
                "class_type": "PrimitiveStringMultiline",
                "_meta": {
                  "title": "Input Text (Prompt)",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "255": {
                "inputs": {
                  "sigmas": "1, 0.99, 0.975, 0.95, 0.915, 0.87, 0.81, 0.735, 0.645, 0.545, 0.435, 0.325, 0.22, 0.13, 0.055, 0"
                },
                "class_type": "ManualSigmas",
                "_meta": {
                  "title": "14步手动拟合增强版·吃猪侠",
                  "cnr_id": "comfy-core",
                  "ver": "0.34.0"
                }
              },
              "267": {
                "inputs": {
                  "mode": "all_models",
                  "empty_cache": true,
                  "verbose": true,
                  "anything": [
                    "136",
                    0
                  ]
                },
                "class_type": "UnloadTextEncoder",
                "_meta": {
                  "title": "卸载文本编码器/VAE（采样前）"
                }
              }
            },
            "client_id": "codeart"
          }
        },
        "poll": {
          "method": "GET",
          "path": "/history/{{taskId}}",
          "originPath": true
        },
        "cancel": {
          "method": "POST",
          "path": "/queue",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "delete": [
              {
                "$ref": "taskId"
              }
            ]
          }
        },
        "response": {
          "taskIdPaths": [
            "prompt_id"
          ],
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$ref": "response.{{taskId}}.status.status_str"
                  },
                  "error"
                ]
              },
              "then": "failed",
              "else": {
                "$if": {
                  "condition": {
                    "$ref": "response.{{taskId}}.status.completed"
                  },
                  "then": "succeeded"
                }
              }
            }
          },
          "messagePaths": [
            "error.message",
            "node_errors"
          ],
          "videos": {
            "$map": {
              "from": {
                "$ref": "response.{{taskId}}.outputs.148.gifs"
              },
              "as": "file",
              "in": {
                "$concat": [
                  {
                    "$ref": "baseUrl"
                  },
                  "/view?filename=",
                  {
                    "$urlEncode": {
                      "$ref": "file.filename"
                    }
                  },
                  "&subfolder=",
                  {
                    "$urlEncode": {
                      "$ref": "file.subfolder"
                    }
                  },
                  "&type=",
                  {
                    "$ref": "file.type"
                  }
                ]
              }
            }
          },
          "resultKind": "video",
          "resultEphemeral": true
        }
      }
    ],
    "workflows": [
      {
        "id": "minimax_h3_dancai14",
        "label": "MiniMax H3 多参考图生视频（显存优化）",
        "providerId": "comfyui-local",
        "capability": "video",
        "parameters": [
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "238.value"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "136.ref_images.ref_image_0..5",
            "description": "1~6 张参考图，按顺序对应参考图1~6；不足的槽位用 example.png 占位"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "227.value",
            "description": "视频时长（秒）"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "228.aspect_ratio + 228.megapixels",
            "values": [
              "16:9 · 1.0MP",
              "16:9 · 2.0MP",
              "9:16 · 1.0MP",
              "9:16 · 2.0MP",
              "21:9 · 1.0MP",
              "21:9 · 2.0MP"
            ],
            "description": "画幅 + 像素预算，形如「16:9 · 2.0MP」。前半段决定 ResolutionSelector 的 aspect_ratio，后半段决定 megapixels（1.0 或 2.0）；留空按 16:9 · 1.0MP 处理。"
          }
        ],
        "defaults": {
          "duration": 8,
          "resolution": "16:9 · 1.0MP"
        }
      }
    ]
  }
}
```
<!-- CODEART_MANIFEST_CONTRACT_END -->

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "comfyui-local",
  "name": "本地 ComfyUI 视频",
  "version": "1.3.0",
  "author": "影策社区",
  "description": "把局域网内 ComfyUI 的 MiniMax H3 多参考图生视频工作流（显存优化版，采样前卸载文本编码器/VAE）接入为视频渠道。",
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "访问令牌（可选）",
        "required": false,
        "description": "ComfyUI 未启用鉴权时留空即可；渠道表单要求填写时填 local。"
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "comfyui-local",
        "label": "本地 ComfyUI",
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation"
        ],
        "baseUrl": "http://127.0.0.1:8188",
        "detachedPolling": true,
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "none"
        },
        "parameters": [
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "238.value",
            "description": "视频提示词，写入工作流的 PrimitiveStringMultiline 文本节点。"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "199/188/189/190/191/192 LoadImage → 136.ref_images.ref_image_N",
            "description": "参考图，按 order 顺序上传后填入参考图1~6；不足 6 张的槽位保留工作流自带的 example.png 占位。"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "227.value",
            "description": "视频时长（秒），由工作流内的数学表达式换算成帧数；留空使用工作流默认 8 秒。"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "228.aspect_ratio + 228.megapixels",
            "values": [
              "16:9 · 1.0MP",
              "16:9 · 2.0MP",
              "9:16 · 1.0MP",
              "9:16 · 2.0MP",
              "21:9 · 1.0MP",
              "21:9 · 2.0MP"
            ],
            "description": "画幅 + 像素预算，形如「16:9 · 2.0MP」。前半段决定 ResolutionSelector 的 aspect_ratio，后半段决定 megapixels（1.0 或 2.0）；留空按 16:9 · 1.0MP 处理。"
          }
        ],
        "upload": {
          "kinds": [
            "image"
          ],
          "method": "POST",
          "path": "/upload/image",
          "originPath": true,
          "contentType": "multipart/form-data",
          "body": {
            "type": "input"
          },
          "files": [
            {
              "name": "image",
              "source": {
                "$ref": "media"
              },
              "filename": {
                "$concat": [
                  "ref-",
                  {
                    "$ref": "media.order"
                  },
                  ".",
                  {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$eq": [
                              {
                                "$ref": "media.mimeType"
                              },
                              "image/jpeg"
                            ]
                          },
                          "then": "jpg"
                        },
                        {
                          "when": {
                            "$eq": [
                              {
                                "$ref": "media.mimeType"
                              },
                              "image/webp"
                            ]
                          },
                          "then": "webp"
                        }
                      ],
                      "default": "png"
                    }
                  }
                ]
              }
            }
          ],
          "id": {
            "$ref": "response.name"
          }
        },
        "create": {
          "method": "POST",
          "path": "/prompt",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "prompt": {
              "121": {
                "inputs": {
                  "samples": [
                    "125",
                    0
                  ],
                  "vae": [
                    "235",
                    0
                  ]
                },
                "class_type": "VAEDecodeAudio",
                "_meta": {
                  "title": "VAE解码（音频）",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "122": {
                "inputs": {
                  "samples": [
                    "125",
                    0
                  ],
                  "vae": [
                    "234",
                    0
                  ]
                },
                "class_type": "VAEDecode",
                "_meta": {
                  "title": "VAE解码",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "123": {
                "inputs": {
                  "sampler_name": "er_sde"
                },
                "class_type": "KSamplerSelect",
                "_meta": {
                  "title": "K采样器选择",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "125": {
                "inputs": {
                  "noise": [
                    "129",
                    0
                  ],
                  "guider": [
                    "126",
                    0
                  ],
                  "sampler": [
                    "123",
                    0
                  ],
                  "sigmas": [
                    "255",
                    0
                  ],
                  "latent_image": [
                    "136",
                    1
                  ]
                },
                "class_type": "SamplerCustomAdvanced",
                "_meta": {
                  "title": "自定义采样器（高级）",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "126": {
                "inputs": {
                  "model": [
                    "165",
                    0
                  ],
                  "conditioning": [
                    "267",
                    0
                  ]
                },
                "class_type": "BasicGuider",
                "_meta": {
                  "title": "基本引导器",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "127": {
                "inputs": {
                  "unet_name": "Cobijada_H3_Hybrid_Uncensored_pruned_hybrid_int8_convrot_pruned.safetensors",
                  "weight_dtype": "default"
                },
                "class_type": "UNETLoader",
                "_meta": {
                  "title": "UNet加载器",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "129": {
                "inputs": {
                  "noise_seed": {
                    "$coalesce": [
                      {
                        "$ref": "request.providerOptions.comfyui-local.seed"
                      },
                      {
                        "$randomInt": [
                          1,
                          9007199254740991
                        ]
                      }
                    ]
                  }
                },
                "class_type": "RandomNoise",
                "_meta": {
                  "title": "随机噪波",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "136": {
                "inputs": {
                  "prompt": [
                    "238",
                    0
                  ],
                  "width": [
                    "228",
                    0
                  ],
                  "height": [
                    "228",
                    1
                  ],
                  "length": [
                    "224",
                    1
                  ],
                  "ref_image_size": "match",
                  "clip": [
                    "232",
                    0
                  ],
                  "vae": [
                    "234",
                    0
                  ],
                  "audio_vae": [
                    "235",
                    0
                  ],
                  "ref_images.ref_image_0": [
                    "199",
                    0
                  ],
                  "ref_images.ref_image_1": [
                    "188",
                    0
                  ],
                  "ref_images.ref_image_2": [
                    "189",
                    0
                  ],
                  "ref_images.ref_image_3": [
                    "190",
                    0
                  ],
                  "ref_images.ref_image_4": [
                    "191",
                    0
                  ],
                  "ref_images.ref_image_5": [
                    "192",
                    0
                  ]
                },
                "class_type": "MiniMaxH3ReferenceToVideo",
                "_meta": {
                  "title": "MiniMax H3 参考转视频",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "148": {
                "inputs": {
                  "frame_rate": 24,
                  "loop_count": 0,
                  "filename_prefix": "AnimateDiff",
                  "format": "video/h264-mp4",
                  "pix_fmt": "yuv420p",
                  "crf": 19,
                  "save_metadata": true,
                  "trim_to_audio": false,
                  "pingpong": false,
                  "save_output": true,
                  "images": [
                    "122",
                    0
                  ],
                  "audio": [
                    "121",
                    0
                  ]
                },
                "class_type": "VHS_VideoCombine",
                "_meta": {
                  "title": "Video Combine 🎥🅥🅗🅢",
                  "cnr_id": "comfyui-videohelpersuite",
                  "ver": "4ee72c065db22c9d96c2427954dc69e7b908444b"
                }
              },
              "156": {
                "inputs": {
                  "attention": "comfy kitchen attention",
                  "model": [
                    "127",
                    0
                  ]
                },
                "class_type": "ModelAttentionBackend",
                "_meta": {
                  "title": "模型注意力后端",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "165": {
                "inputs": {
                  "selection": "sol-attn",
                  "selection.tau": 1.3,
                  "start_percent": 0.2,
                  "end_percent": 1,
                  "dense_blocks": "",
                  "min_tokens": 12288,
                  "extra_tokens": 256,
                  "sink_conditioning": "exact_kv_and_rows",
                  "verbose": true,
                  "model": [
                    "156",
                    0
                  ]
                },
                "class_type": "BlockSparseAttention",
                "_meta": {
                  "title": "模型稀疏注意力",
                  "cnr_id": "comfy-core",
                  "ver": "0.37.0"
                }
              },
              "188": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.1.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "189": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.2.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "190": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.3.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "191": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.4.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "192": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.5.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "199": {
                "inputs": {
                  "image": {
                    "$coalesce": [
                      {
                        "$ref": "request.images.0.uploadId"
                      },
                      "example.png"
                    ]
                  }
                },
                "class_type": "LoadImage",
                "_meta": {
                  "title": "加载图像",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "224": {
                "inputs": {
                  "expression": "max(5, round(a * 24)) + (5 - (max(5, round(a * 24)) % 17)) % 17",
                  "values.a": [
                    "227",
                    0
                  ]
                },
                "class_type": "ComfyMathExpression",
                "_meta": {
                  "title": "数学表达式",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "227": {
                "inputs": {
                  "value": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$ref": "request.duration"
                          },
                          0
                        ]
                      },
                      "then": {
                        "$ref": "request.duration"
                      },
                      "else": 8
                    }
                  }
                },
                "class_type": "PrimitiveFloat",
                "_meta": {
                  "title": "视频时长（秒）",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "228": {
                "inputs": {
                  "aspect_ratio": {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "16:9 · 1.0MP",
                                "16:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "16:9 (Widescreen)"
                        },
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "9:16 · 1.0MP",
                                "9:16 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "9:16 (Portrait Widescreen)"
                        },
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "21:9 · 1.0MP",
                                "21:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": "21:9 (Ultrawide)"
                        }
                      ],
                      "default": "16:9 (Widescreen)"
                    }
                  },
                  "megapixels": {
                    "$switch": {
                      "cases": [
                        {
                          "when": {
                            "$in": [
                              {
                                "$ref": "request.resolution"
                              },
                              [
                                "16:9 · 2.0MP",
                                "9:16 · 2.0MP",
                                "21:9 · 2.0MP"
                              ]
                            ]
                          },
                          "then": 2
                        }
                      ],
                      "default": 1
                    }
                  },
                  "multiple": 32
                },
                "class_type": "ResolutionSelector",
                "_meta": {
                  "title": "分辨率选择器",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "232": {
                "inputs": {
                  "clip_name": "qwen3vl_32b_minimax_h3_ultra_uncensored_heretic_int8_convrot.safetensors",
                  "type": "minimax",
                  "device": "default"
                },
                "class_type": "CLIPLoader",
                "_meta": {
                  "title": "加载CLIP",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "234": {
                "inputs": {
                  "vae_name": "minimax_h3_video_vae_fp16.safetensors"
                },
                "class_type": "VAELoader",
                "_meta": {
                  "title": "加载VAE",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "235": {
                "inputs": {
                  "vae_name": "minimax_h3_audio_vae_fp32.safetensors"
                },
                "class_type": "VAELoader",
                "_meta": {
                  "title": "加载VAE",
                  "cnr_id": "comfy-core",
                  "ver": "0.30.1"
                }
              },
              "238": {
                "inputs": {
                  "value": {
                    "$ref": "request.prompt"
                  }
                },
                "class_type": "PrimitiveStringMultiline",
                "_meta": {
                  "title": "Input Text (Prompt)",
                  "cnr_id": "comfy-core",
                  "ver": "0.33.0"
                }
              },
              "255": {
                "inputs": {
                  "sigmas": "1, 0.99, 0.975, 0.95, 0.915, 0.87, 0.81, 0.735, 0.645, 0.545, 0.435, 0.325, 0.22, 0.13, 0.055, 0"
                },
                "class_type": "ManualSigmas",
                "_meta": {
                  "title": "14步手动拟合增强版·吃猪侠",
                  "cnr_id": "comfy-core",
                  "ver": "0.34.0"
                }
              },
              "267": {
                "inputs": {
                  "mode": "all_models",
                  "empty_cache": true,
                  "verbose": true,
                  "anything": [
                    "136",
                    0
                  ]
                },
                "class_type": "UnloadTextEncoder",
                "_meta": {
                  "title": "卸载文本编码器/VAE（采样前）"
                }
              }
            },
            "client_id": "codeart"
          }
        },
        "poll": {
          "method": "GET",
          "path": "/history/{{taskId}}",
          "originPath": true
        },
        "cancel": {
          "method": "POST",
          "path": "/queue",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "delete": [
              {
                "$ref": "taskId"
              }
            ]
          }
        },
        "response": {
          "taskIdPaths": [
            "prompt_id"
          ],
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$ref": "response.{{taskId}}.status.status_str"
                  },
                  "error"
                ]
              },
              "then": "failed",
              "else": {
                "$if": {
                  "condition": {
                    "$ref": "response.{{taskId}}.status.completed"
                  },
                  "then": "succeeded"
                }
              }
            }
          },
          "messagePaths": [
            "error.message",
            "node_errors"
          ],
          "videos": {
            "$map": {
              "from": {
                "$ref": "response.{{taskId}}.outputs.148.gifs"
              },
              "as": "file",
              "in": {
                "$concat": [
                  {
                    "$ref": "baseUrl"
                  },
                  "/view?filename=",
                  {
                    "$urlEncode": {
                      "$ref": "file.filename"
                    }
                  },
                  "&subfolder=",
                  {
                    "$urlEncode": {
                      "$ref": "file.subfolder"
                    }
                  },
                  "&type=",
                  {
                    "$ref": "file.type"
                  }
                ]
              }
            }
          },
          "resultKind": "video",
          "resultEphemeral": true
        }
      }
    ],
    "workflows": [
      {
        "id": "minimax_h3_dancai14",
        "label": "MiniMax H3 多参考图生视频（显存优化）",
        "providerId": "comfyui-local",
        "capability": "video",
        "parameters": [
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "238.value"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "136.ref_images.ref_image_0..5",
            "description": "1~6 张参考图，按顺序对应参考图1~6；不足的槽位用 example.png 占位"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "227.value",
            "description": "视频时长（秒）"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "228.aspect_ratio + 228.megapixels",
            "values": [
              "16:9 · 1.0MP",
              "16:9 · 2.0MP",
              "9:16 · 1.0MP",
              "9:16 · 2.0MP",
              "21:9 · 1.0MP",
              "21:9 · 2.0MP"
            ],
            "description": "画幅 + 像素预算，形如「16:9 · 2.0MP」。前半段决定 ResolutionSelector 的 aspect_ratio，后半段决定 megapixels（1.0 或 2.0）；留空按 16:9 · 1.0MP 处理。"
          }
        ],
        "defaults": {
          "duration": 8,
          "resolution": "16:9 · 1.0MP"
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->

# 第三方来源与许可规则

OneSub 自有源码采用仓库根目录的 MIT 许可；下述第三方软件、运行时、图标、字体与模型权重各自保留其原始许可，不归入 OneSub 的 MIT 声明。

人声分离使用 [Stem Fission](https://github.com/facebookresearch/stem-fission/tree/68b464ecb92f6d6b60747e52a46279b77e401db5) 的本地推理接口和 [Meta 发布的权重](https://huggingface.co/facebook/stem-fission/tree/42d524af9997186360cc6a5dcc227c6100ac178a)。代码与权重采用 MIT 许可，编码器还适用 PupuM2D 的 MIT 许可。运行环境保留上游的 `LICENSE`、`LICENSE_PupuM2D` 及各依赖自带的许可文件。安装器不包含上游源码、权重、Python 或 PyTorch 运行包。OneSub 按需下载 Windows x64 嵌入式 Python 3.12.10、PyTorch 与 torchaudio 2.11.0（CPU 或 CUDA 12.8）及其依赖。固定来源、大小和 SHA-256 见[运行环境清单](../apps/desktop/internal/models/stem_runtime.json)与[模型清单](../apps/desktop/internal/models/catalog_stem.json)。

OneBot 复用 [FreeFolio](https://github.com/OUBIGFA/FreeFolio/tree/febfeaa5f8dcd59e80e5e71f236b2336f40fe908) 的对话搜索、上下文估算、请求恢复、Responses、交互追问、助手和停靠逻辑。移植自 `internal/agent`、`internal/app` 与 `internal/prefs`，沿用 OneSub 的 weft 循环、原生界面与工作区工具。[MIT 许可](licenses/freefolio-onebot.txt) 随包提供。

本机配音通过独立进程调用 FreeFolio 的 MOSS 工作进程、Apache-2.0 的 audio.cpp v0.9.8 命令行（声音克隆默认使用 Apache-2.0 的 dots.tts SOAR 权重），或使用 ComfyUI 的本机 API。OneSub 不分发这些程序、插件、Python 依赖或权重；audio.cpp 运行时与 dots.tts 权重由用户按固定版本和 SHA-256 下载。来源、许可与验证版本见 [本机配音清单](manifests/studio-speech.json)。

OneSub 内置 [Soundbox v0.11.1](https://github.com/mirli-ai/soundbox/releases/tag/v0.11.1) 的 Windows 音频服务和随附的 Node.js 22.23.3。上游产品已更名为 Mirli，仓库仍名为 Soundbox。构建时校验官方 Windows 安装文件，提取服务、依赖和运行环境，排除网页界面与独立桌面程序。首次使用时在本机解包，沿用原声音库。模型权重、采样乐器和推理运行环境按需下载。原生界面通过本机回环地址调用服务，保留上游 MCP 工具名称及旧工程标识。

[构建脚本](../tools/prepare_soundbox.py) 从内置服务生成 MCP 工具清单，并适配音量和有声书生成。时间线混音、MIDI 和已处理的声音保留原有音量，普通导入使用默认响度设置。有声书生成前检查每个角色和旁白实际使用的模型，仅允许已安装的本地非计费语音模型。来源、体积、许可和 SHA-256 见[运行时清单](manifests/runtimes.json)。Soundbox 的 MIT 许可见 [mirli.txt](licenses/mirli.txt)，Node.js 及其第三方声明随程序放在 `soundbox/node-LICENSE.txt`。

Cohere Transcribe 2.0 与 Nano 使用 MIT 的 transcribe.cpp v0.6.0 原生 C API，提供 CPU、Vulkan 与 CUDA；模型权重按 Apache-2.0 固定修订下载，不随包分发。原生时间戳与默认关闭的可选 CTC 重新对齐分开，CJK 字节词时间修复、Windows 运行库及 CUDA 再分发登记见 [集成说明](patches/transcribe-cpp/README.md)。

工作台组件与主题使用 MIT 的 [Lobe MyGo](patches/lobe-mygo/README.md)，底层窗口、布局、虚拟表格与媒体承载使用 MyGo。旧版 Fluent UI 设计参考记录保留用于追溯，不再作为当前界面的主题实现；已删除的旧版 WinOne 浅色主题代码及历史残留许可文件已移除。

当前已引入 MyGo、官方 MCP Go SDK、libse worker、纯 Go 移植的 SmartSub 样式模块、本地语音识别运行时（`onesub-cli.exe`）、完整字幕技能快照、Lucide 图标以及 MyGo 原生播放器与 DirectWrite `libass` 字幕渲染。所有识别模型及自动语言检测共用 FireRedVAD `v1.1.0` 的 VAD 候选与 AED 说话确认，使用同一已打包二进制和默认模型参数，见 [集成登记](ports/onesub-cli/README.md)。SenseVoice、Paraformer 与 Parakeet-TDT 由 Apache-2.0 的 sherpa-onnx `v2.0.3` 官方 CPU 运行时执行，模型由用户按固定修订下载，不随安装器分发，见 [集成登记](ports/sherpa-onnx/README.md)。精确记录位于 `manifests/`，移植边界位于 `ports/`。

发行需保留传递许可、对应源码、构建材料、SBOM、摘要及真实签名状态。Windows 桌面、Windows 10、干净机器、安装、升级、失败回滚和卸载验收不作为构建或发布门槛，未实测的范围如实标注。

对应源码与构建材料登记在 [材料清单](manifests/distribution-materials.json)，原始许可来源与摘要登记在 [通知来源](manifests/material-notices.json)。发行随包保留通知正文；源码材料留在本地，并在公开二进制前通过经确认的合规渠道提供，不自动作为 Release 附件上传。恢复固定输入和重建说明见 [分发源码说明](../build/DISTRIBUTION-SOURCES.md)。源码集合含保守的开发／非 Windows 依赖超集，不冒充完整静态链接符号清单。

播放器使用 MIT 的 MyGo `ui/video` 与 `audio`，字幕直接调用本地以 `-Dfontconfig=disabled -Ddirectwrite=enabled` 编译的 ISC 许可 `libass 0.17.5`（仅动态依赖 LGPL-2.1 的 `fribidi-0.dll` 及系统 DLL），媒体工具采用 FFmpeg 9.1 LGPL-3.0 共享构建，见 [媒体运行时清单](manifests/media-runtime.json)。SmartSub 样式与字体解析已全部迁移至 `apps/desktop/internal/styles/` 纯 Go 实现，移除 Bun/WebKit 工作进程；技能检查脚本已迁移至 `apps/desktop/internal/translator/skillcheck.go`，移除 PyInstaller 工作进程。

TXT 文稿导出直接调用固定 libse 的 `HtmlUtil.RemoveHtmlTags`、`HtmlUtil.RemoveOpenCloseTags`、`Utilities.RemoveSsaTags` 与 `AdvancedSubStationAlpha.RemoveDrawingTag`；没有复制上游导出界面或引入新的运行时。字幕 worker 的定时写入与格式保护保持不变。

文件名分级关联直接调用 MIT 的 `agnivade/levenshtein v1.2.1` 计算 Unicode 编辑距离，规范化与语言代码解析复用既有 `golang.org/x/text`。精确修订、模块／下载校验、许可与测试专用依赖见 [文件名匹配清单](manifests/filename-matching.json)。不复制上游算法，不采用 Subtitle Edit 按首个文件返回或任意截短名称的匹配实现。

字幕阅读负荷与智能拆分的算法边界见 `ports/subtitle-splitting/README.md`。没有复制 Subtitle Edit、stable-ts 或 VideoCaptioner 的拆分代码。中文直接筛选 MIT 的 jieba 固定词频／词类词典并编译为嵌入式双数组 Trie，结合 Apache-2.0 BudouX 0.10.3 简繁中文模型的边界评分；日文／泰文保留既有 BudouX 模型。英文直接引用 MIT 的 prose 3.2.3 分词与词性模型，上游明确授权模型按 MIT 分发。见[集成登记](ports/subtitle-splitting/README.md)、[调研记录](ports/subtitle-splitting/RESEARCH.md)及[固定清单](manifests/subtitle-splitting.json)。没有新增 CGO、Python 或网络运行时；中文字典和模型以可复现 UTF-8 文本嵌入，英文模型通过 Go 模块嵌入，不扩大仓库二进制例外。Unicode 字素／词界直接调用现有 `Unlicense OR BSD-3-Clause` 的 `go-text/typesetting v0.3.5`，字符宽度使用既有 `golang.org/x/text v0.44.0`。字幕技能的阅读负荷阈值由轻量本地检测使用，许可沿用完整技能快照登记。

实际翻译协议与分段流程参考的固定上游修订、源码位置和适配边界见各组件的 `ports/` 登记。它们不是新增运行时依赖；完整字幕技能快照仍为质量规则来源。

翻译模型连接测试参考 [Cherry Studio 的模型检查](https://github.com/CherryHQ/cherry-studio/blob/563c1e8a8e4a1f5fc6f51fa4abbad5f9399e51d3/src/main/ai/AiService.ts)与[逐模型结果处理](https://github.com/CherryHQ/cherry-studio/blob/563c1e8a8e4a1f5fc6f51fa4abbad5f9399e51d3/src/renderer/pages/settings/ProviderSettings/ModelList/checkModelsHealth.ts)。实现直接复用 OneSub 既有 `translator.service.send`、Chat Completions／Responses 解析与凭据读取，不复制 Cherry Studio 代码或增加运行时依赖。测试只发送固定短句，等待完整非空文本，总时限 15 秒，不重试或重定向，不创建字幕或对话历史；结果与响应时间显示在原生 Lobe MyGo 模型表格中。

2027-01-02 锁定 MyGo 主分支开发版 `v1.0.0-beta.20.0.20270102013335-c4017a62169e`，原生界面使用 MyGo 1.0 接口。Lobe MyGo 更新至 `v0.0.0-20261231173702-2efac322abfd`。2026-12-31 媒体运行时切换为 FFmpeg-Builds 定时发布 `autobuild-2026-12-31-12-43` 的 `ffmpeg-n9.1-70-g8012bd6348-win64-lgpl-shared-9.1.zip`（LGPL-3.0，无 GPL/nonfree 编码器）搭配本地 Windows DirectWrite 编译的 `libass-9.dll` 0.17.5 与 `fribidi-0.dll`。源码 ZIP 与许可校验见 [运行时清单](manifests/runtimes.json)，有限补丁与行为边界见 [补丁登记](patches/mygo/README.md)。

MyGo 的签名更新直接复用 `mygo.Updater.Check`／`Update.Install`，包括 HTTPS／系统代理、Ed25519 校验、解包与替换／回滚。签名清单返回 404 时，应用通过 MyGo 同一系统代理读取 GitHub 最新正式发布，按产品版本识别安装器，并提供浏览器下载入口；安装器须手动安装，不进入自动安装路径。没有引入另一套下载器或安装器。设置“关于”与任务协调由应用原生 UI 承担，产品版本以 `apps/desktop/mygo.json` 为准，用数值第四段区分内部构建。归档与签名由 MyGo 构建器生成，只调整清单中的内部构建号与不可变 Release URL，见 [构建与更新说明](../build/README.md)。新增 GitHub 和“关于”图标继续直接复用同一固定 Lucide 修订，原字节、大小和哈希见 [图标清单](manifests/lucide.json)。

2026-12-16 核查：MyGo 最新正式版 v0.11.1，主分支 e75b8973ead1；v1.0.0-beta.13 不是正式版。Lobe MyGo 无单独正式发布，主分支仍为 301314e86855。FFmpeg 稳定版仍为 9.1，更新至 MSYS2 UCRT64 包 9.1-3，并按其 `.BUILDINFO` 和 `avcodec-63.dll` 的实际导入更新 x265 至 4.4-1（`libx265-224.dll`）。两个包的构建配方均与 `.BUILDINFO` 一致，许可正文未变。已验证 HEVC 编码、探测与完整解码。

配音的逐句参数调整、分块混音与峰值保护，以及剪辑时间线的波纹编辑，均为 OneSub 使用 Go、MyGo 和 FFmpeg 独立编写的干净实现，仅参考公开交互行为与通用音视频工程实践（审阅过 VoiceStudio 文档、Concat 波纹行为说明与 Premiere 修剪操作），不复制任何外部源码、提示词、界面或媒体资产，也不引入新运行时。

2026-12-06 核查 MyGo 最新正式版 v0.11.1、主分支 e577a4d76f94，Lobe MyGo 主分支 301314e86855，FFmpeg 9.1 / MSYS2 UCRT64 9.1-2，均与当前锁定版本一致。Windows 视频通过 Media Foundation 播放，格式支持取决于系统解码器；纯音频通过现有 FFmpeg 流式解码后交给 MyGo audio 播放。应用不再创建 WebView 或修改 Chromium 启动参数。

实际引入组件时，先建立 `manifests/`，逐项记录：名称、用途、项目 URL、精确 SHA、下载 URL、文件 SHA-256/字节数、许可证文件、SPDX、版权、全部传递依赖、构建选项及修改范围。未解决项阻止该组件分发，不用空清单冒充已冻结。

- 大型上游源码下载到忽略的 `sources/`，按清单校验；不嵌套完整上游 Git 历史。
- 移植代码放真实消费者源码目录，在 `ports/<组件>/` 记录原路径、符号、SHA、修改、许可副本和验证；搬动路径同步映射。
- `onesub-cli.exe` 的本地集成补丁放 `patches/onesub-cli/`，含批片段机器入口及基于 BSD-3-Clause / MIT TinySegmenter 权重的纯 Rust 日语分词兼容层（替换原无许可声明的日语分词依赖）。
- 字幕技能权利人 `OUBIGFA` 于 2026-12-29 重新确认并授权锁定快照（42 文件）以 MIT 许可随 OneSub 源码及安装器分发。引入时保存完整快照与授权说明，并核查第三方材料；不将该授权扩展到第三方内容。
- 模型区分基础模型、转换版本和镜像；字体核查嵌入/再分发权。代码仓库许可证不能自动覆盖权重和字体。
- 第三方许可放 `licenses/`，对应源码与构建配方随未来发行可取得。二进制与大资源放发布资产或下载缓存，不进入 main。

主界面文案统一使用“软字幕（封装）”“硬字幕（烧录）”“背景框”等通行术语，不以自创名称替代；质量参数按真实编码设置展示。维护者提供的应用图标单独登记于 [品牌资源](../apps/desktop/branding/README.md)，不属于 Lucide 操作图标库。

字幕工具栏的设计检查参考 [Impeccable](https://github.com/pbakaus/impeccable)（pbakaus，Apache-2.0）与 [unslop](https://github.com/heydamir/unslop)（Damir Sokolovsky / @heydamir，CC-BY-4.0）的操作分组、间距、文案与克制表达方法；本次仅阅读其公开设计指南，没有复制脚本、组件、图标或其他分发资产，也没有将其加入运行时依赖

硬字幕烧录与独立视频压缩默认使用 CPU `libsvtav1`（抽样感知寻优思路参考 MIT 许可的 [ab-av1](https://github.com/alexheretic/ab-av1)，由 OneSub 在 `apps/desktop/internal/media/compress.go` 以 Go 原生实现，使用 [media-runtime.json](manifests/media-runtime.json) 锁定的 `FFmpeg 9.1` 与 `SVT-AV1 4.3.0`）。可选的 GPU 方案使用同一份 FFmpeg 内置的硬件编码器（`av1_nvenc`、`av1_qsv`、`av1_amf`，不支持时为对应的 `hevc_*`），与 CPU 共用同一条滤镜和流映射管线，不另外分发编码程序；ab-av1 同样通过 FFmpeg 调用这些编码器。FFmpeg 9.1 是 2026-11-27 核查时的最新稳定版；同包更新 ffprobe、依赖、许可和对应源码，没有复制 ab-av1 Rust 代码或引入未登记运行时。

H.264 与 HEVC 导出优先探测本机硬件编码器（`h264_nvenc` / `h264_qsv` / `h264_amf` / `h264_mf` 与对应 `hevc_*`），在 LGPL 共享构建中软件回退使用 `libopenh264`（H.264）与 `libkvazaar`（HEVC），若用户自行提供含 `libx264` / `libx265` 的外部 FFmpeg 则保持兼容探测。

2026-11-27 核查 MSYS2 UCRT64 的 FFmpeg 包仍为 `9.1-1`，SVT-AV1 包仍为 `4.3.0-1`，沿用已校验的二进制与对应源码。SVT-AV1 上游已发布 4.3.1；本次不单独替换发行包内的 DLL，待 UCRT64 对应包更新后同步复核。

编码使用 [SVT 官方速度预设说明](https://github.com/AOMediaCodec/SVT-AV1/blob/v4.3.0/Docs/CommonQuestions.md)中的 preset 8；样本和最终编码使用相同参数，保留原有画质目标。XPSNR 按[官方文档](https://ffmpeg.org/ffmpeg-filters.html#xpsnr)将原片置于第一输入。FFmpeg 9.1 的 `libavfilter/vf_xpsnr.c` 在高位深路径中将第二输入步长假定为画面宽度，部分 AV1 解码缓冲带行填充，会产生错误负分；评分统一转为 8 位 YCbCr，使用该滤镜正确处理步长的复制路径，实际编码保持 10 位。此兼容项应在升级 FFmpeg 后复核，不能只删除格式转换。新增 HTTP 库依赖按实际 DLL 导入和符号校验；ngtcp2 的对应源码包后来删除了一个构建依赖，清单单独登记与二进制 BUILDINFO 校验值一致的原始构建配方。

音频导出的 M4A/AAC 保持 192 kb/s，显式使用 FFmpeg 原生 AAC 的 `fast` coder。[官方编码器说明](https://ffmpeg.org/ffmpeg-codecs.html#aac)说明该方法适合高码率；FFmpeg 9.1 的默认 `twoloop` 在先静音后有声的 PCM 输入上可持续计算不结束，2 秒与 30 秒样本均复现。使用 `fast` 后通过真实时长和全音轨解码校验。该项只影响独立音频编码，视频合成继续保留已有兼容音轨。

具体许可风险与产品发行门禁由 `manifests/` 和各 `ports/` 登记记录。

本地语音识别 CLI（`onesub-cli.exe`）的默认对齐器为 Qwen3-ForcedAligner-Ultra；Qwen 中英文热词使用单独下载的 SenseVoiceSmall。随包提供的 Windows DXC 原始二进制与许可登记见 [DXC 集成](ports/dxc/README.md)。

按大小导出参考 [halfsize](https://github.com/YKLovePython/halfsize/tree/166d3039b6a47172a1995ef01ab73f2a4ec41696)（MIT）的目标码率预算与成品超限修正思路，在现有 Go / FFmpeg 路径独立实现，没有复制其源码或引入 Node、CLI、网页与 MCP 依赖。H.264 / H.265 使用已登记的 libx264 / libx265，XPSNR 沿用现有抽样评估；严格按实际字节数检查上限，轨道、分辨率与画质下限由用户明确选择。音轨转 AAC 沿用已验证的 fast coder，保持全部所选音轨与声道数。2026-11-29 核查 FFmpeg 最新稳定版为 9.1，UCRT64 对应包为 9.1-1，版本及包 SHA-256 与当前锁定一致，复用已有二进制、依赖、许可与源码材料。

2026-12-03 核查 FFmpeg 最新稳定版仍为 9.1，UCRT64 包更新为 9.1-2。同步 ffmpeg、ffprobe 与同包 DLL；普通导入符号无新增，复用现有依赖。新版构建配方与二进制 BUILDINFO 一致，FFmpeg 对应源码及许可证内容未变；包、文件和来源摘要已同步登记。

字幕列表简繁转换采用纯 Go 实现（`apps/desktop/internal/styles/chinese.go`）并嵌入来自 OpenCC（Apache-2.0）的字词典表 `opencc_dict.json`，不再依赖 Node/Bun 工作进程。转换先规范香港／台湾字形，再选择简体或标准繁体，保留地区词汇、字幕标签、时间与未选文本；不把“軟體”改写为“软件”。版本、完整性、许可和对应源码见 [OpenCC 登记](manifests/opencc.json)。

字幕自动空格直接引用 [Pangu Go v4.0.0](https://github.com/vinta/pangu/tree/5de35da5ee1dc03bdcd0f18337ed3a0b8d3b0fff)（MIT），复用中日韩文字与字母、数字及符号之间的社区排版规则。适配层仅将新增空格映射回字幕正文，保留原标点、已有空白、标签、实体与换行，不复制或修改上游算法。列表按钮支持当前文本层和勾选范围；翻译选项默认开启，在本地处理已接受的译文，不改变模型请求、时间轴或人工锁定。关闭新增选项时，意群翻译原有语言排版规则照常运行。版本、校验值与许可见 [自动空格登记](manifests/subtitle-spacing.json)。

2026-12-03 升级并锁定 MyGo v0.11.1，逐项适配现有补丁；菜单 DPI 改用上游修复，提示框与控件引用适配新版内部接口，安装器保留新版目录保护与卸载回调，并继续提供许可页。冲突原因与保留行为见 [补丁登记](patches/mygo/README.md)。Lobe MyGo 主分支仍为当前锁定修订。

OneBot 直接使用 [weft v0.29.2](https://github.com/weftbase/weft/releases/tag/v0.29.2)（MIT）的代理循环与 OpenAI 兼容适配器，模型请求经 Apache-2.0 的官方 openai-go v1.12.0 发出；随之链接的 OpenTelemetry API v1.47.0、tidwall JSON 工具、go-logr 与 xxhash 按 Go 模块原样引用，没有修改上游源码。2026-12-29 核查 weft 最新正式版为 v0.29.2。AI 生图的五种协议参照各厂商公开 API 与 FreeFolio 的同类实现独立编写，没有复制第三方源码。版本、校验值与许可见 [分发材料](manifests/distribution-materials.json)、[许可原文登记](manifests/material-notices.json) 与 [Go 许可汇编](licenses/materials/go-01.txt)。

# onesub-cli 任务内模型复用与本地分词补丁

固定本地语音识别内核，增加批片段机器入口、锁定依赖安全更新，并通过 `vendor/nagisa-shim`（零 `unsafe`、零外部依赖的纯 Rust TinySegmenter 权重实现，BSD-3-Clause AND MIT）替换原缺少许可声明的日语分词依赖。源码修订、Rust 工具链、导入文件、补丁与产物校验分别见 [onesub-cli.json](../../manifests/onesub-cli.json) 和 [runtimes.json](../../manifests/runtimes.json)。原始 MIT 许可文本保留于 `third_party/licenses/asr-engine.txt`。

构建时先校验 GitHub 源码归档，再从归档根目录读取上游项目名。导入时统一 Rust 模块、环境变量、路径和命令名，保留原始许可证。清单的 `sourceHashes` 对应导入后的文件，`patchedHashes` 对应应用补丁后的文件。Cargo 直接从 `onesub-core` 构建 `onesub-cli.exe`。材料清单保留仓库编号、提交号、原始归档和锁文件的 SHA-256。

2026-11-17 的 `Cargo.lock` 补丁固定 rustls-webpki 0.103.16、webpki-roots 1.0.10、
Tokio 1.53.3、zstd 0.13.4、zstd-safe 7.4.0、zstd-sys 2.1.2，修复证书信任、
压缩上下文与内存边界相关公告。原始锁文件保持不变，合并后的锁文件及源码归档
校验见清单。ZIP 2.4.2 的解包公告与停止维护公告仍需按实际调用路径评估，不能
把兼容更新描述成全部传递依赖已无风险。

## 行为边界

- OneSub 的 VAD/AED 过滤、250 ms 上下文及片段提取保持不变。
- 一个进程先识别全部片段，再对齐全部片段。ASR 释放后才加载对齐器，两套模型不同时常驻显存。
- 片段音频不拼接。分块、识别、对齐、标点恢复和每段导出仍调用原函数。
- 引擎返回每段的局部时间。OneSub 继续通过原有区域裁切与偏移恢复原视频时间，只有一次偏移。
- 失败和取消停止整项任务，不发布半成品，不回退到整段未过滤音频。
- 可选 HTDemucs 人声分离仍逐片段执行；不增加后台服务或跨文件缓存。

## 机器接口

命令为 `transcribe-regions`，共用原来的模型、语言、GPU/CPU、分块及最大 Token 参数。`--input` 指向第一个已过滤片段，`--regions-json` 指向以下结构：

```json
{"version":1,"regions":[{"input":"<片段 WAV 绝对路径>","output":"<片段 SRT 绝对路径>","words_json":"<词级 JSON 绝对路径>"}]}
```

清单与产物只在任务缓存中。清单为空、版本不符、输入缺失或重名时停止。使用独立子命令，旧二进制会明确拒绝，不会忽略新参数后识别未过滤的整段音频。

阶段日志之前增加 `[region] i/N`；0 表示共享模型加载，1 至 N 表示实际片段。阶段本身仍来自原 StageUpdate。

## 验证

补丁内的 core 测试检查加载/释放顺序、逐片段独立输出、局部词时间和失败释放。桌面真实模型回归检查两段语音之间的 40 秒静音，要求 ASR 和对齐器各加载一次，字幕与词均不进入静音。源码准备测试检查原始文件不变、缓存命中、损坏缓存重建及篡改拒绝；补丁从仓库根目录应用，新增文件在重建前清除，合并后的 Rust 文件统一为 LF，不受上游 CRLF 属性和本机 Git 配置影响。

## Ultra 与热词

默认对齐器为 Qwen3-ForcedAligner-Ultra。七个固定资产含 local_head 子目录，由上游清单生成并逐文件校验。旧对齐配置重置为 Ultra，不将旧目录伪装为新模型。Qwen 中文/英文可输入逗号分隔热词，需下载 SenseVoiceSmall 辅助模型；不支持的引擎和语言明确报错。

批片段入口在热词解析、显式模型目录设置及 can_start 检查之后分发。热词粗识别模型按批加载一次并在 Qwen 加载前释放；随后 ASR 与对齐模型各加载一次，继承上游退化救回和可见的 GPU 设备丢失 CPU 重试。DXC 原始 DLL 和许可随安装器提供，见 ../dxc/README.md。默认构建只运行源码、许可及基础单元检查；真实模型和桌面回归需另行请求。

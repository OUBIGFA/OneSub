<p align="center"><img src="apps/desktop/branding/logo.png" width="104" alt="OneSub"></p>

<h1 align="center">OneSub</h1>

<p align="center">本地转写，翻译字幕，按台词剪辑和配音</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11%20x64-555555" alt="Windows 10/11 x64">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2563eb" alt="MIT"></a>
</p>

<p align="center">
  <a href="https://github.com/OUBIGFA/OneSub/releases/latest"><strong>下载 Windows 版</strong></a> ·
  <a href="https://www.bilibili.com/video/BV19asP6PE1c/">观看 33 秒演示</a> ·
  <a href="README.en.md">English</a>
</p>

## 界面预览

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>翻译 · 语音识别</strong><br>
      <a href="assets/readme/workbench-original.webp"><img src="assets/readme/workbench-original.webp" alt="对照视频逐句核对识别出的原始字幕" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>翻译 · AI 翻译</strong><br>
      <a href="assets/readme/workbench-translated.webp"><img src="assets/readme/workbench-translated.webp" alt="对照原文和译文，预览双语字幕" width="100%"></a>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>剪辑</strong><br>
      <a href="assets/readme/workspace-edit.webp"><img src="assets/readme/workspace-edit.webp" alt="在时间线上编排视频、字幕、标题和配乐" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>配音</strong><br>
      <a href="assets/readme/workspace-dubbing.webp"><img src="assets/readme/workspace-dubbing.webp" alt="试听单句台词，调整语速、音高和音量" width="100%"></a>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>节点</strong><br>
      <a href="assets/readme/workspace-nodes.webp"><img src="assets/readme/workspace-nodes.webp" alt="连接视频和字幕配音，替换原片音轨" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>交付</strong><br>
      <a href="assets/readme/workspace-deliver.webp"><img src="assets/readme/workspace-deliver.webp" alt="选择剪辑成片和配音音轨，查看导出顺序" width="100%"></a>
    </td>
  </tr>
</table>

## 项目说明

OneSub 是一款免费的开源字幕工具。拖入视频或录音，就能在本机生成带时间轴的字幕。已有字幕时，可以单独打开字幕文件，直接校对和翻译。

剪访谈时，读着字幕就能找到要删的片段。剪完后，还可以用这份字幕按新的时间轴生成配音。

## 可以用来做什么

| 想做什么 | 在 OneSub 中怎么做 |
| --- | --- |
| 给课程加双语字幕 | 在**翻译**中对照原文校对译文。分别设置两种语言的字号和位置。 |
| 剪掉访谈里的重复内容 | 在**剪辑**的**字幕**页找到**按文字剪辑**。勾选重复的台词，点击**剪掉所选句子**。对应的画面和声音会一起删除。 |
| 给不同角色配音 | 在**配音**中为角色选择音色。点击**试听本句**，单独调整这句话的语速、音高和音量。 |
| 给视频换一条音轨 | 在**节点**中，把时间线和字幕配音连到**替换音轨**。也可以从模板开始。 |
| 同时导出视频和配音 | 在**交付**中选中**时间线**和**字幕配音**。选择保存位置，点击**导出所选成品**。 |

## 下载与上手

在[下载页](https://github.com/OUBIGFA/OneSub/releases/latest)下载文件名以 `-Setup.exe` 结尾的安装包。安装后打开 OneSub。

### 导出第一份字幕

1. 将视频或录音拖进窗口。顶部会显示文件名和时长。
2. 打开**设置 → 模型管理 → 翻译**，下载一个识别模型。初次使用可选 **Cohere Transcribe 2.0 Nano**。
3. 回到**语音识别**，将**识别方式**设为**指定模型**。选择刚下载的模型，再选择录音中的语言。
4. 点击**开始识别字幕**。识别完成后，点击字幕行，核对对应的声音和文字。
5. 按 `Ctrl+E` 打开**导出字幕**。选择 SRT，点击**导出**，再选择保存位置。

> **已有字幕？** 拖入 SRT、VTT、ASS 或 SSA 文件，直接校对和导出。只需文字时，可导出 TXT 文稿。

## 按需使用

### 翻译字幕和调整分段

打开**设置 → 供应商服务**。添加供应商，填写密钥并选择模型。返回后选择目标语言。[免费服务获取指南](https://blog.bigfa.cc.cd/posts/2026053112195521/)

点击**开始翻译字幕**前，先选择分段方式。

- **合并零散短句**　**按意群重建时间轴**默认开启。比如，句尾的单词单独闪过时，OneSub 可以把它并回前一句。有逐词时间时，OneSub 还会把分段对齐到词语的起止时间。结果存入**优化字幕**，可随时切回**原始字幕**。[查看分段前后对比](assets/readme/sense-group-comparison.webp)
- **保留原有时间**　如果已经校准时间，关闭**按意群重建时间轴**。译文会沿用原来的分段和时间。

翻译中断后，点击**继续处理**补齐缺项。要从原文重译，点击**重新翻译字幕**。锁定的人工修改会保留。

### 处理多段录音

在**语音识别 → 文件队列**中添加文件。配置好翻译服务后，点击**识别并翻译队列**。第一个文件识别完成后就开始翻译，同时继续识别后面的文件。

多人访谈可开启**标注说话人**，这项功能默认关闭。核对每句的说话人后，开启**导出时显示说话人**，将姓名加入成品。

### 选择成品格式

| 需要的成品 | 操作 |
| --- | --- |
| 独立字幕文件 | 打开**导出字幕**，选择原文、译文或双语字幕。 |
| 可关闭字幕的视频 | 打开**合成视频**，选择**软字幕（封装）**。 |
| 字幕始终可见的视频 | 选择**硬字幕（烧录）**。点击**导出 5 秒预览**，检查字幕的位置和大小。 |
| 限制大小的视频 | 在视频导出窗口开启**按大小导出**。设置大小上限、分辨率和要保留的音轨。成品通过大小和画质检查后才会保存。 |

只需要压缩视频或提取音频时，打开**音视频处理**即可。

### 分离人声和伴奏

打开**音视频处理**，选择 **Stem Fission 分轨**。选择仅人声、人声与伴奏或四轨，点击**导出分轨**。每条音轨会保存为单独的 WAV 文件。开启**人声去混响**后，多轨导出还会单独保存混响。

如果只想让识别模型听到人声，打开**设置 → 语音识别**，在人声分离下选择 **Stem Fission Small** 或 **Large**，再打开**启用人声分离**。此选项默认关闭，也适用于文件队列。首次处理时，OneSub 按需下载模型和运行环境，之后可在本机离线使用。

### 查找命令和校对译文

- 按 `Ctrl+K` 搜索命令。例如，搜索“智能拆分”可找到拆分长字幕的工具。
- 按 `Ctrl+J` 打开 **OneBot**。让它找出人名译法不一致的字幕，再逐条审阅修改建议。
- 要从其他助手调用 OneSub，在**设置 → MCP 服务**中复制客户端配置。[连接与使用说明](apps/desktop/MCP.md)

## 注意

- **系统要求**　适用于 64 位 Windows 10 和 11。Windows 10 能播放哪些视频取决于系统媒体组件。安装器未签名，Windows 可能显示安全提示。
- **本机识别**　首次下载模型需要联网。下载完成后，可离线识别、校对和导出。Cohere 默认保留口语和重复词。要去掉这些内容，打开**设置 → 语音识别**，展开 **Cohere Transcribe 2.0**，将**转写模式**设为**净化转写**。[Cohere 模型说明](https://docs.cohere.com/docs/transcribe)
- **发送给模型的内容**　普通翻译发送当前批次的原文。开启时间轴重建后，翻译服务还会读取整份字幕的上下文。服务商可能按用量收费。
- **声音克隆**　请先取得说话人授权。在**设置 → 模型管理 → 配音与节点**中下载声音克隆模型。
- **保存修改**　校对后，点击**保存**写回字幕文件。要保留原文件，请用**另存为**。要下次继续剪辑和配音，选择**项目 → 保存项目**。

## 来源与许可

OneSub 自有源码采用 [MIT](LICENSE) 许可。感谢 SmartSub、MyGo 等开源项目。第三方软件、图标、字体和模型各自遵循其许可。[第三方来源与许可](third_party/README.md)

<p align="center"><img src="apps/desktop/branding/logo.png" width="160" alt="OneSub logo"></p>

<h1 align="center">OneSub</h1>

<p align="center">Local-first subtitle workbench: transcribe, split, translate, proofread, process media, and export</p>

<p align="center"><a href="README.md">简体中文</a> | English</p>

<p align="center"><img src="https://img.shields.io/badge/platform-Windows%2010%2F11%20x64-555555" alt="Platform"></p>

## What OneSub is

OneSub imports media, transcribes speech, translates, edits, previews, and exports subtitles in one workbench. Standard translation keeps the original cue boundaries and times. If a sentence spans several short cues, enable "Rebuild timing by sense groups". OneSub saves the result in a separate optimized track.

Local recognition, editing, and export need no cloud account. Translation uses the AI service that you configure.

**Cohere Transcribe 2.0 is recommended in this release**. Local recognition includes word-level timestamps without a separate alignment model by default. Choose the lighter Nano for speed, or 2B for difficult audio and higher recognition quality. Both support automatic detection across 14 languages, including Chinese, English, Japanese, Korean, and Arabic. See [Cohere's model guide](https://docs.cohere.com/docs/transcribe). Actual speed depends on hardware, model variant, and audio content.

## Interface and video preview

### OneSub workbench

![OneSub workbench: original subtitles](assets/readme/workbench-original.webp)

![OneSub workbench: optimized subtitles with translation](assets/readme/workbench-translated.webp)

### Rebuild timing by sense groups: before and after

Enable "Rebuild timing by sense groups" to merge isolated words and short fragments into complete sense groups. OneSub then adjusts cue boundaries from the source word timing. Complete thoughts help the model translate more accurately.

![Sense-group timing comparison: disabled on the left, enabled on the right](assets/readme/sense-group-comparison.webp)

**Left: disabled. Right: enabled.** On the left, `equally.` stands alone for only 660 milliseconds. On the right, it joins the previous sentence. The complete cue runs from `00:00:27,880` to `00:00:31,820`. OneSub also joins `Next,` to the instruction that follows.

OneSub saves the result in "Optimized subtitles" and keeps "Original subtitles" separate. When word timing exists, OneSub aligns boundaries to real words. Without word timing, it only merges existing cues. This option is on by default. Turn it off to keep the original cue boundaries and times.

### Video demo

[![OneSub video demo (click to watch on Bilibili)](https://i2.hdslb.com/bfs/archive/e50ca264c459deb0932d1c443c78c625263f9ecd.jpg)](https://www.bilibili.com/video/BV19asP6PE1c/)

[Watch the 33-second video demo on Bilibili](https://www.bilibili.com/video/BV19asP6PE1c/)

## Key features

Workflow: **Import → Transcribe → Rebuild timing → Translate and review → Preview and deliver**.

### Subtitle structure and timing

- **Rebuild timing by sense groups**: Merge isolated words and short fragments before translation. Align boundaries to real words when timing exists. Merge existing cues when word timing is missing.
- **Smart split**: Split long cues by language reading load with one click or per cue. Estimate missing word cuts and mark them "Check timing". Keep compact sentences unchanged. Undo a batch in one step.
- **Punctuation handling**: Clean translated punctuation locally without extra API requests. Remove or keep final punctuation, or change sentence periods to commas. Keep email addresses, URLs, numbers, abbreviations, file names, and ellipses unchanged.
- **Spacing and Chinese conversion**: Add spaces between CJK text and letters, numbers, or symbols, or convert between Simplified and Traditional Chinese. Apply changes to all or selected cues in the current text layer, preserving timing and formatting, with undo support. Automatic spacing after translation is on by default; turn it off in batch and typography settings.
- **Short cue selection**: Select cues with one character, two characters, or either length. Delete the selection and undo it in one step.
- **Separate tracks**: Keep original, optimized, and translated tracks independent. Edit, save, export, and undo each track. AI never overwrites locked manual edits.

### Translation and review

- **Controlled translation**: Use custom glossaries and per-cue checks. Never fill missing translations with source text. Protect negation, numbers, units, and literal strings.
- **Styles and credentials**: When rebuilding timing, choose from 8 built-in domain styles or add custom `SKILL.md` styles. Save API keys in Windows Credential Manager.
- **Resumable translation**: Keep completed batches after an interruption. Retry, locate, or skip remaining untranslated cues.
- **Retranslate subtitles**: Start again from the source with the current provider and model, without reusing old translations or task progress. Keep locked edits; "Continue processing" still fills only the gaps.
- **Retranslation and proofreading**: Select the cues to retranslate. Compare the new translations with the originals before replacing them. Use literal find and replace, issue locator, proofreading mode, and a draggable length guide.
- **Format protection**: Import SRT, VTT, ASS, and SSA while keeping ASS layout. Export original, optimized, translated, or bilingual subtitles, or plain TXT without timestamps.

### Recognition and batch processing

- **Multi-engine local recognition**: Run Cohere Transcribe 2.0 (2B/Nano, CPU, Vulkan, or CUDA), or Qwen3-ASR (0.6B/1.7B, FP16/INT8, GPU or CPU). SenseVoiceSmall, Paraformer-zh, and Parakeet-TDT v3 run on CPU.
- **Cohere transcript modes**: The default "Verbatim" mode keeps fillers and repetitions. Choose "Clean" to remove them. Both modes work with single files, file queues, and agent workflows.
- **Word timing and hotwords**: Cohere uses native word timestamps by default. "Realign timestamps" is off by default; enabling it uses an additional omniASR CTC model and keeps the transcript unchanged. Qwen3-ASR defaults to Qwen3-ForcedAligner-Ultra. Qwen Chinese and English recognition supports hotwords with the optional SenseVoiceSmall helper model.
- **Smart routing and vocal separation**: Detect spoken language automatically and pick a matching model. Separate vocals with HTDemucs before Qwen3-ASR recognition when needed.
- **Local speaker labels**: Analyze speakers in the same media file, then edit cue assignments and display names. Automatic labeling is off by default. Names appear in exports only when you select "Show speaker names in output".
- **Silence protection**: Detect speech before recognition and filter silence and pure music to reduce false cues. Recognition results still need review.
- **Model management and queue**: Download models on demand with resume and SHA-256 checks. Batch transcribe multiple audio or video files and retry failed items alone.
- **Auto link**: Drop a video to load its same-name subtitle. Drop a subtitle to link its same-name video. Match language suffixes and small name differences by score.

### Media and delivery

- **Subtitles alone**: Import subtitles without a video to edit, translate, check, and export.
- **Media tools**: Compress video to MP4 or MKV without subtitles. Choose CPU (SVT-AV1), CPU (H.264), or GPU. Keep audio tracks and chapters without overwriting source files. Extract the first audio track to MP3, M4A, AAC, WAV, FLAC, OGG, or Opus.
- **Export to size**: Set a file size limit and choose how to handle resolution, audio tracks, and embedded subtitles. Sizes use decimal units. Output is saved only when it meets the size limit and sampled quality floor.
- **Consistent preview and output**: Preview ASS subtitle styles in real time, with 9 presets, custom presets, bilingual styles, and glyph checks. Export soft subtitles (muxed) or hard subtitles (burn-in with any of the three encoding options), test a 5-second sample, or run in background.
- **Bilingual interface**: Switch between Chinese and English interfaces, light and dark themes, and tray mode.
- **Command palette and feedback**: Press `Ctrl+K` or `Ctrl+Shift+P` to find and run common actions. Unavailable actions explain what is needed, and failed tasks keep their specific error messages visible.
- **Storage cleanup**: Use Settings → Storage to inspect and clear caches, logs, partial downloads and past projects. Current and pending projects, source files, exports and complete models are kept.

## Differences from traditional subtitle translators

| Item | Traditional tools | OneSub |
| --- | --- | --- |
| Segmentation | Keeps source cuts | Keeps source cuts or regroups cues by sense |
| Timeline | Inherits lines; translation drifts from speech | Aligns new cuts to words when rebuilding with word timings |
| Original subtitle | Overwritten by translation | Keeps original, optimized, and translated tracks separate |
| Failed translation | Often fills source text | Never fills source text; retries and flags missing items |
| Manual edits | Lost on re-translation | AI never overwrites locked edits |
| Speech recognition | Cloud service or one model | Local multi-engine with auto language detection and GPU/CPU support |
| Silence | May produce hallucinated cues | Filters silence and pure music before recognition to reduce false cues |
| Punctuation | Inconsistent in translation | Applies local rules; keeps protected items unchanged |
| Preview vs. output | Styles differ | Uses one shared style, font, and subtitle configuration |
| Workflow | Create a project, then switch pages | Drop media and play; transcribe, translate, and export on one workbench |
| Privacy | Often uploads media | Runs recognition locally; sends only subtitle text to your chosen AI service |

## Download

Download the installer from the [latest stable release](https://github.com/OUBIGFA/OneSub/releases/latest). The file name follows the pattern `OneSub-<version>-Setup.exe`.

- The installer supports Windows x64. Windows may show a security prompt because the installer has no Windows Authenticode signature.
- Check the Release page for the installer size. Download recognition models on demand (several hundred MB to several GB). You can change the model folder.

Selection requests send only the selected source cues. Standard translation sends only the current batch of cues. Rebuilding timing uses context from the full subtitle file.

## System requirements

- Windows x64 (Windows 10 compatibility depends on system media components and bundled dependencies)
- Audio and video use a native player without WebView2. If an HEVC, AV1, or VP9 decoder is missing, download its extension from the player, install it, then select **Retry after installation**
- HEVC offers Microsoft's free device-manufacturer version first, subject to device or account eligibility; the other Store version may require payment
- Cohere Transcribe 2.0 supports CPU and Vulkan. CUDA requires a compatible NVIDIA GPU and CUDA 12 libraries. Selecting CUDA checks reusable local files first; you can also choose libraries manually. Downloads are offered only when files are missing. The installer excludes CUDA libraries and recognition models
- Qwen3-ASR supports GPU (auto-detected) and CPU; SenseVoiceSmall, Paraformer-zh, and Parakeet-TDT v3 run on the CPU

## Quick start

1. Drop a video into the window. If a decoder is missing, follow the player instructions to install it and retry.
2. Click "One-click transcribe & translate". Follow the prompts to choose a recognition model and add an AI service.
3. Edit and review cues in the subtitle list and editor panel.
4. Click "Export subtitles", or click "Export video".

Subtitles only: drop a subtitle file to edit and translate. Media only: click "Media tools" to compress video or extract audio. To limit the output file size, enable "Export to size" inside "Export video" (or "Export selected" in Deliver).

### Use Cohere Transcribe 2.0

1. In Settings → Transcription and models, download a Cohere Transcribe 2.0 model from "Recognition and alignment".
2. In "Recognition settings", set "Recognition mode" to "Choose model", then select your downloaded Cohere model.
3. Choose the source language or keep automatic detection. Select "Verbatim" or "Clean" as needed.
4. Keep "Realign timestamps" off to use the model's native word timestamps directly.

Cohere does not support hotwords or vocal separation before recognition. Choose Qwen3-ASR if you need these features. Once models are downloaded, recognition works locally and offline. Translation still uses your configured AI service.

## Recommended settings

| Item | Value | Reason |
| --- | --- | --- |
| Cohere model | Nano for speed; 2B for difficult audio | Nano is lighter; 2B favors recognition quality; actual speed depends on hardware and audio |
| Cohere transcript mode | Verbatim by default | Choose Clean to remove fillers and repetitions |
| Cohere realignment | Off by default | Uses native word timestamps; enabling it requires another model and adds a processing step |
| CPU (SVT-AV1) | High quality for everyday work; Near-lossless when needed for archives | Favors quality and small files; analyzes samples before encoding and takes longer |
| CPU (H.264) | CRF 20 by default for subtitle exports; CRF 23 for compression | Starts encoding without sample analysis; choose CRF 18, 20, or 23; lower values preserve more detail and produce larger files |
| GPU | Choose Near-lossless, High quality, or Compact as needed | Uses supported graphics hardware; selects AV1 when available or HEVC otherwise; files may be larger at similar quality |
| Translation concurrent batches | Default: 2 | Adjust to service rate limits; higher values may cause request failures |
| Cues per batch | Default: 20 | Adjust to the model's output limit; use smaller batches for long cues |
| Rebuild timing by sense groups | On by default | Turn off to keep original cue boundaries and times |

Video compression and hard subtitle exports offer two CPU options and one GPU option, with saved choices. CPU (SVT-AV1) and GPU analyze samples and stop if the estimated reduction is too small. CPU (H.264) encodes directly without estimating size savings. Re-encoding does not guarantee smaller files. Export a five-second preview to check the result. Quality choices across encoders are not directly equivalent.

Check segmentation and translation on a short sample first. Turn off "Rebuild timing by sense groups" if the model fails to return stable segments.

## Get free API access

<https://blog.bigfa.cc.cd/posts/2026053112195521/>

## Agent workflows

Copy the client configuration from Settings → MCP server. Agents can then transcribe, translate, read, edit, check, and convert subtitles, and export videos.

The MCP server uses your saved models, translation service, and styles, and writes new files. See the [MCP guide](apps/desktop/MCP.md) for parameters and workflow examples.

## License and credits

OneSub uses the **AGPL-3.0-or-later** license. See [LICENSE](LICENSE). Third-party code, fonts, and models follow their own licenses. See [third-party rules](third_party/README.md) for registered components.

<p align="center"><img src="apps/desktop/branding/logo.png" width="104" alt="OneSub"></p>

<h1 align="center">OneSub</h1>

<p align="center">Transcribe speech on your PC. Translate subtitles, edit video, and dub each line.</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11%20x64-555555" alt="Windows 10/11 x64">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2563eb" alt="MIT"></a>
</p>

<p align="center">
  <a href="https://github.com/OUBIGFA/OneSub/releases/latest"><strong>Download</strong></a> ·
  <a href="https://www.bilibili.com/video/BV19asP6PE1c/">33-second demo</a> ·
  <a href="README.md">简体中文</a>
</p>

## Interface preview

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>Subtitles · Speech to text</strong><br>
      <a href="assets/readme/workbench-original.en.webp"><img src="assets/readme/workbench-original.en.webp" alt="Preview a video and check each subtitle against the audio" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>Subtitles · AI translation</strong><br>
      <a href="assets/readme/workbench-translated.en.webp"><img src="assets/readme/workbench-translated.en.webp" alt="Compare the original text and the translation with a bilingual video preview" width="100%"></a>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>Edit</strong><br>
      <a href="assets/readme/workspace-edit.en.webp"><img src="assets/readme/workspace-edit.en.webp" alt="Arrange clips, subtitles, titles, and music on the timeline" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>Dubbing</strong><br>
      <a href="assets/readme/workspace-dubbing.en.webp"><img src="assets/readme/workspace-dubbing.en.webp" alt="Preview one line and adjust its speed, pitch, and volume" width="100%"></a>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>Nodes</strong><br>
      <a href="assets/readme/workspace-nodes.en.webp"><img src="assets/readme/workspace-nodes.en.webp" alt="Connect a video and a dubbed track to replace the original audio" width="100%"></a>
    </td>
    <td width="50%" align="center" valign="top">
      <strong>Deliver</strong><br>
      <a href="assets/readme/workspace-deliver.en.webp"><img src="assets/readme/workspace-deliver.en.webp" alt="Select the edited video and the dubbed track for export" width="100%"></a>
    </td>
  </tr>
</table>

## About OneSub

OneSub is a free, open-source subtitle editor. Drop a video or audio recording into the window to create timed subtitles on your PC. You can also open a subtitle file on its own to edit or translate it.

Use the same subtitles to edit and dub an interview. Find the passages to cut by reading the transcript. Then generate a voice track that follows the edited timeline.

## What you can do

| Task | How to do it |
| --- | --- |
| Add bilingual subtitles to a course | In **Subtitles**, compare the translation with the original. Set the size and position of each language separately. |
| Cut repeated lines from an interview | In **Edit**, open **Subtitles** and find **Edit by text**. Select the repeated lines and click **Cut checked lines**. This removes the corresponding video and audio together. |
| Give each character a voice | In **Dubbing**, choose a voice for each character. Click **Preview line** to hear one line. Adjust its speed, pitch, and volume. |
| Replace the audio in a video | In **Nodes**, connect **Timeline** and **Dub subtitles** to **Replace soundtrack**. You can also start from a template. |
| Export a video and a voice track together | In **Deliver**, select **Timeline** and **Dub subtitles**. Choose a folder and click **Export selected**. |

## Download and get started

Download the file that ends in `-Setup.exe` from the [download page](https://github.com/OUBIGFA/OneSub/releases/latest). Run the installer and open OneSub.

### Export your first subtitles

1. Drop a video or audio recording into the window. The file name and duration appear at the top.
2. Open **Settings → Transcription and models**. Download a speech recognition model, such as **Cohere Transcribe 2.0 Nano**.
3. Go to **Speech to text**. Set **Recognition mode** to **Choose model**. Select the model you downloaded and the spoken language.
4. Click **Transcribe subtitles**. When transcription finishes, click a line to check the text against the audio.
5. Press `Ctrl+E` to open **Export subtitles**. Select SRT, click **Export**, and choose where to save the file.

> **Already have subtitles?** Drop an SRT, VTT, ASS, or SSA file into the window. Go straight to proofreading and export. Choose TXT for a plain transcript.

## Optional features

### Translate subtitles and adjust timing

Open **AI translation** and click the settings button next to **AI service**. Add your provider, enter your key, and select a model. Return to **AI translation** and select the target language. [Free service options (in Chinese)](https://blog.bigfa.cc.cd/posts/2026053112195521/)

Choose how to handle timing before you click **Translate subtitles**.

- **Join sentence fragments**　**Rebuild timing by sense groups** is on by default. If one word flashes on its own, OneSub can join it to the preceding line. With word timestamps, OneSub can also align each subtitle to the spoken words. You can switch between **Optimized subtitles** and **Original subtitles**. [Compare the timing](assets/readme/sense-group-comparison.webp)
- **Keep your timing**　If you have already timed the subtitles, turn off **Rebuild timing by sense groups**. The translation keeps the original subtitle boundaries and times.

After an interruption, click **Continue processing** to fill in missing translations. To translate again from the original, click **Retranslate subtitles**. OneSub preserves your locked edits.

### Process several recordings

Add files to **Speech to text → File queue**. After you configure a translation service, click **Transcribe & translate queue**. Each file enters the translation queue as soon as transcription finishes. OneSub continues to transcribe the remaining files.

For interviews, turn on **Annotate speakers**. This option is off by default. Check the speaker for each line. Turn on **Show speaker names in output** to include the names in the exported file.

### Choose an output format

| What you need | What to select |
| --- | --- |
| A separate subtitle file | Open **Export subtitles**. Choose the original, the translation, or **Bilingual subtitles**. |
| Subtitles that viewers can turn off | Open **Export video** and choose **Soft subtitles (muxed)**. |
| Subtitles that always stay visible | Choose **Hard subtitles (burn-in)**. Click **Export 5-second sample** to check the size and position of the subtitles. |
| A video under a file size limit | Turn on **Export to size**. Set the limit and resolution, then choose the audio tracks. OneSub saves the video after it passes the size and quality checks. |

Open **Media tools** to compress a video or extract its audio.

### Separate vocals and backing

Open **Media tools** and select **Stem Fission**. Choose vocals only, vocals and backing, or four tracks. Click **Export stems** to save each track as a WAV file. For multi-track exports, **Remove vocal reverb** also saves the reverb as a separate track.

To transcribe only the vocals, open **Settings → Transcription and models**. Under **Vocal separation**, select **Stem Fission Small** or **Large**. Turn on **Separate vocals**. This option is off by default and also applies to the file queue. OneSub downloads the required files on first use. You can then use them offline.

### Find commands and review changes

- Press `Ctrl+K` to find a command. For example, search for **Smart split** to divide long subtitles.
- Press `Ctrl+J` to open **OneBot**. Ask it to find inconsistent translations of names, then review each proposed edit.
- To use OneSub with another assistant, copy the client configuration from **Settings → MCP server**. [Setup and examples (in Chinese)](apps/desktop/MCP.md)

## Before you start

- **Windows compatibility**　Use 64-bit Windows 10 or 11. Playback on Windows 10 depends on the installed media components. Windows may show a security prompt because the installer is unsigned.
- **Offline use**　Connect to the internet to download a model. You can then transcribe, edit, and export offline. Cohere keeps filler words and repetitions by default. To remove them, open **Settings → Transcription and models**. Expand **Cohere Transcribe 2.0** and set **Transcript mode** to **Clean**. [Cohere model guide](https://docs.cohere.com/docs/transcribe)
- **Data and fees**　Standard translation sends the current batch of source text to your provider. When you rebuild timing, the service also uses context from the entire subtitle file. Your provider may charge for usage.
- **Voice cloning**　Get the speaker’s permission first. Follow the prompts to download the voice model.
- **Saving edits**　Click **Save** to update the subtitle file. Choose **Save as** to keep the original file. To resume editing or dubbing later, select **Project → Save project**.

## Credits and license

OneSub's own source code is available under the [MIT License](LICENSE). Thanks to SmartSub, MyGo, and the other open-source projects that make OneSub possible. Third-party software, icons, fonts, and models retain their own licenses. [Third-party credits and licenses](third_party/README.md)

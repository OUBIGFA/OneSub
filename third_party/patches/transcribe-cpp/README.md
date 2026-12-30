# transcribe.cpp v0.6.0 integration

Upstream: https://github.com/handy-computer/transcribe.cpp/tree/fcdf11ce393741db1bf7a84c9d3b6d74c6684866

Code: MIT; Cohere 2B and Nano weights: Apache-2.0. Models are downloaded separately from pinned Handy GGUF revisions. File sizes, SHA-256, native packages and NVIDIA redistribution archives are registered in `../../manifests/transcribe-cpp.json` and the model catalog.

`cjk-byte-timestamps.patch` groups complete UTF-8 byte-fallback characters before native CTC text normalization. The original v0.6.0 groups each byte separately for Chinese/Japanese, decodes each as U+FFFD, and omits its timing labels. Official Chinese and Japanese demonstration clips reproduce missing timestamps for characters such as 昆、虫、飞. The patch retains the model, acoustic heads, CTC algorithm and boundary placement; it does not substitute external alignment or estimate word times.

For automatic language, the patch also applies the runtime's existing script-majority test to the decoded piece before grouping its alignment tokens. This follows [the Transformers reference](https://github.com/huggingface/transformers/blob/v5.27.0/src/transformers/models/cohere_asr_v2/processing_cohere_asr_v2.py#L699). Chinese or Japanese text uses token timings. Spaced scripts including English and Korean keep word timings. Decoder language, emitted text and model weights are unchanged. The patch hash identifies the local source and compilation caches.

The pinned MSVC build maps source paths and links the inference DLL deterministically. The preceding v0.6.0 CUDA cache can supply verified, unchanged GPU files alongside the new bundled DLL. Both cache directories remain usable by the respective app versions.

Only `transcribe.dll` is rebuilt with `build/build-transcribe.ps1`; the official ggml CPU/Vulkan/CUDA backends remain unchanged. `tools/prepare_transcribe.py` verifies archives and payloads and installs the registered DLL. CUDA 12.8 cudart/cuBLAS DLLs are provided under the NVIDIA CUDA Toolkit EULA redistribution list, with their original licenses in the runtime's `licenses` folder. GPU driver libraries come from the operating system, not the package.

OneSub loads the C API in an isolated child process per recognition task and reuses a model/session across speech regions. The parent owns cancellation and validates result order, exact text coverage and timestamps. Native verbatim/clean, automatic or explicit language, long-form processing and word timing feed the same subtitle segmentation and output path as existing engines. Optional CTC realignment is off by default and uses the existing `onesub-cli align` command without changing recognized text.

Source archives, model weights, build directories and test logs stay outside Git. Windows desktop or installation acceptance is not implied by model inference tests.

The default installer includes only CPU/Vulkan. CUDA is an explicit optional
download from the pinned upstream and NVIDIA URLs. The application checks the
archive and extracted file hashes, preserves the upstream licenses, and stores
the runtime in versioned user data. It reuses the bundled patched inference DLL
and VC runtime; it does not download a compiler or full CUDA Toolkit. The unused
second Vulkan backend and nvBLAS DLL are not extracted. The generated downloader
catalog comes from the same manifest through `tools/generate_transcribe_runtime.py`.

Before offering a download, the app checks local CUDA 12 libraries against the
pinned redistributables, official NVIDIA Windows wheel hashes, or an NVIDIA
Authenticode signature. `tools/import_cuda_wheel_hashes.py` refreshes the offline
catalog from the Windows wheel RECORDs for `nvidia-cuda-runtime-cu12` and
`nvidia-cublas-cu12` on PyPI. Each entry identifies its source wheel and archive
SHA-256. A worker loads the selected paths and checks GPU availability. Split
cuBLAS and cuBLAS Lt files must match a pair from the same published build.

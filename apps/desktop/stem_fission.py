"""OneSub's offline bridge to the pinned Stem Fission Python API."""

import sys
from contextlib import ExitStack
from pathlib import Path

import numpy as np
import torch
from stem_fission import StemSeparator


def offline(*args, **kwargs):
    raise RuntimeError("Missing verified Stem Fission weights")


# Go owns network access, the app proxy, resumption and full-file verification.
torch.hub.download_url_to_file = offline
folder, model, weights, device, quality, mode = sys.argv[1:]
folder = Path(folder)
if device == "cuda" and not torch.cuda.is_available():
    raise RuntimeError("CUDA 12.8 is unavailable")
if device == "cpu":
    # Avoid launching a thread per logical processor for every small FFT.
    torch.set_num_threads(min(8, torch.get_num_threads()))

names = {
    "vocals": ["vocals"],
    "pair": ["vocals", "accompaniment"],
    "four": ["vocals", "bass", "drums", "other"],
    "dry": ["dry", "reverb"],
    "clean": ["dry"],
}[mode]
requested = {"dry": ["vocals", "reverb"], "four": names}.get(mode, ["vocals"])
separator = StemSeparator.from_pretrained(
    model, weights_dir=weights, stems=requested, device=device,
    quality=None if quality == "default" else quality,
)

# Process a bounded number of whole network windows at a time. Keep one
# extra 8-second window on both sides, aligned with all quality hop sizes.
rate = 44100
margin = 8 * rate
block = 8 * margin
source = folder / ("vocals.f32" if mode in ("clean", "dry") else "mix.f32")
audio = np.memmap(source, dtype="<f4", mode="r").reshape(-1, 2)
print(0, len(audio), flush=True)
with ExitStack() as stack:
    outputs = {n: stack.enter_context((folder / (n + ".f32")).open("xb")) for n in names}
    for start in range(0, len(audio), block):
        end = min(start + block, len(audio))
        left, right = max(0, start - margin), min(len(audio), end + margin)
        mix = torch.from_numpy(audio[left:right].copy()).T
        # Short clips need enough samples for the encoder's reflection padding.
        data = torch.nn.functional.pad(mix, (0, max(0, rate - mix.shape[1])))
        parts = separator.separate(data, rate)
        if mode == "pair":
            parts["accompaniment"] = data - parts["vocals"]
        if "dry" in names:
            parts["dry"] = parts["vocals"]
        for name, stream in outputs.items():
            samples = parts[name][:, start - left:end - left].T.contiguous().numpy()
            if not np.isfinite(samples).all():
                raise ValueError("Non-finite samples in " + name)
            samples.tofile(stream)
        print(end, len(audio), flush=True)

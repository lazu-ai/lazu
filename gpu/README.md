# Single-GPU Video Acceleration & Benchmarks

Standalone, pure-PyTorch inference scripts and side-by-side visual benchmarking tools for open-weight video generation models. Licensed under [Apache-2.0](./LICENSE) and completely decoupled from the Go/TypeScript gateway build.

## Why this exists

Open-weight video models frequently require 100+ GB of VRAM out of the box, suffer 2–3 minute `torch.compile` recompilation stalls when switching aspect ratios, or lose visual fidelity under naive quantization and few-step Turbo LoRAs.

This folder keeps our verified, lossless single-GPU optimization scripts and a reproducible side-by-side comparison harness (`bench.py`).

## Verified single-GPU baseline: MiniMax-H3 (`gpu/minimax-h3/`)

Measured on a single **B200 (180 GB)** using base weights (zero face-drifting Turbo LoRA):

| Mode & Resolution | Duration | Warm Infer | Peak VRAM | Key Optimizations |
| :--- | :---: | :---: | :---: | :--- |
| **768p 16:9 T2V** (`1344×768`) | `5.17s` (124f) | **`31.7s`** | `88.8 GB` | 50-layer FP8 Qwen3-VL (`lm.norm = nn.Identity()`, BF16 visual tower) + Protected FP8 DiT + QKV fusion + DBCache (`Fn=8, warmup=4, rdt=0.12, max_cont=1`) + `compile_repeated_blocks(dynamic=True)` |
| **768p 9:16 T2V** (`768×1344`) | `5.17s` (124f) | **`31.7s`** *(0 recompile)* | `88.8 GB` | Same container, dynamic shapes warmed up |
| **540p 16:9 T2V** (`960×544`) | `5.17s` (124f) | **`19.1s`** | `85.7 GB` | Same container |
| **480p 16:9 T2V** (`864×480`) | `5.17s` (124f) | **`10.4s`** | `85.0 GB` | Same container |
| **768p 16:9 10s** (`1344×768`) | `10.12s` (243f) | **`115.1s`** | `94.8 GB` | Same container |

### Critical fidelity guardrails (learned the hard way)

1. **Preserve pre-norm embeddings when truncating Qwen3-VL to 50 layers**: set `lm.norm = nn.Identity()` after layer truncation, otherwise `hidden_states[50]` becomes post-norm and degrades complex Chinese/English prompts.
2. **Keep `lm.visual` in BF16**: quantizing the vision tower to INT4/FP8 breaks first-frame fidelity in I2V.
3. **Protect sensitive DiT modules**: keep `adaln`, `norm`, `embed`, `proj_out`, `head`, `time`, `refiner`, `mod`, `scale`, `shift` in BF16/FP32 while quantizing linear blocks to FP8.
4. **Use `compile_repeated_blocks(dynamic=True)`**: eliminates multi-minute recompilation stalls when switching between `16:9` / `9:16` or `480p` / `540p` / `768p`.

## Quick start

```bash
cd gpu/minimax-h3
pip install -r requirements.txt

python run.py \
  --prompt "A cinematic tracking shot of a rain-soaked neon street in Tokyo at dusk, shallow depth of field" \
  --resolution 768p \
  --aspect-ratio 16:9 \
  --seconds 5 \
  --output out.mp4
```

## Side-by-side visual benchmark (`bench.py`)

Compare multiple videos (for example, BF16 baseline vs. Protected FP8 + DBCache) by generating a labeled side-by-side comparison MP4 and a Markdown timing table:

```bash
python gpu/bench.py \
  --inputs "BF16 Baseline (70s / 115GB)=bf16.mp4" "Protected FP8 + DBCache (31.7s / 88.8GB)=fp8.mp4" \
  --output comparison.mp4
```

## Prefer not to manage GPUs?

The same `/v1/videos` asynchronous contract is available through [lazu.ai](https://lazu.ai) with per-second billing and automatic refunds on failure.

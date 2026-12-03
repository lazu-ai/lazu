#!/usr/bin/env python3
"""Standalone single-GPU MiniMax-H3 accelerated inference script (Apache-2.0).

Verified recipe (base weights, zero face-drifting Turbo LoRA):
- 50-layer FP8 Qwen3-VL-32B with `lm.norm = nn.Identity()` (preserves exact
  pre-norm hidden_states[50]) and vision tower kept in BF16.
- Protected FP8 MiniMax-H3 DiT (AdaLN, norms, embeddings, time MLP, refiner,
  output heads kept BF16/FP32) + native `fuse_qkv_projections()`.
- Training-free DBCache / First-Block Cache (Fn=8, warmup=4, rdt=0.12, max_cont=1).
- `compile_repeated_blocks(mode="default", dynamic=True)` for zero recompilation
  across 480p/540p/768p and 16:9 / 9:16 aspect ratios.
"""

from __future__ import annotations

import argparse
import gc
import subprocess
import tempfile
import time
import types
from pathlib import Path
from typing import Any

import numpy as np
import soundfile as sf
import torch
import torch.nn as nn
from PIL import Image

CANVAS_PRESETS: dict[tuple[str, str], tuple[int, int]] = {
    ("480p", "16:9"): (864, 480),
    ("480p", "9:16"): (480, 864),
    ("540p", "16:9"): (960, 544),
    ("540p", "9:16"): (544, 960),
    ("768p", "16:9"): (1344, 768),
    ("768p", "9:16"): (768, 1344),
}

PROTECTED_DIT_SUBSTRINGS = (
    "adaln",
    "norm",
    "embed",
    "proj_out",
    "head",
    "time",
    "refiner",
    "mod",
    "scale",
    "shift",
)


class DBCacheController:
    def __init__(self, fn_blocks: int = 8, warmup_steps: int = 4, rdt: float = 0.12, max_cont: int = 1) -> None:
        self.fn_blocks = fn_blocks
        self.warmup_steps = warmup_steps
        self.rdt = rdt
        self.max_cont = max_cont
        self.reset(19)

    def reset(self, total_nfe: int) -> None:
        self.total_nfe = total_nfe
        self.step_idx = 0
        self.prev_fn_res: Any = None
        self.prev_tail_res: Any = None
        self.cont = 0
        self.cached = 0


def attach_dbcache(transformer: Any, ctrl: DBCacheController) -> None:
    from diffusers.models.modeling_utils import get_parameter_dtype
    from diffusers.models.transformers.transformer_minimax_h3 import (
        MINIMAX_H3_MODALITY_NUM,
        MiniMaxH3TransformerOutput,
    )

    def forward_db(
        self: Any,
        hidden_states: Any,
        audio_hidden_states: Any,
        encoder_hidden_states: Any,
        timestep: Any,
        timestep_indices: Any,
        token_tags: Any,
        position_ids: Any,
        video_indices: Any,
        audio_indices: Any,
        text_indices: Any,
        attention_kwargs: dict[str, Any] | None = None,
        return_dict: bool = True,
    ) -> Any:
        seq_len = position_ids.shape[0]
        rotary_emb = self.rope(position_ids)
        v_emb = self.proj_in(hidden_states.to(get_parameter_dtype(self.proj_in)))
        a_emb = self.audio_proj_in(audio_hidden_states.to(get_parameter_dtype(self.audio_proj_in)))
        t_emb = self.context_embedder(encoder_hidden_states.to(get_parameter_dtype(self.context_embedder)))
        t_emb = self.token_refiner(t_emb)

        h = t_emb.new_zeros((t_emb.shape[0], seq_len, t_emb.shape[-1]))
        h = h.index_copy(1, text_indices, t_emb)
        h = h.index_copy(1, video_indices, v_emb.to(t_emb.dtype))
        h = h.index_copy(1, audio_indices, a_emb.to(t_emb.dtype))

        temb = self.time_embedder(self.time_proj(timestep).to(get_parameter_dtype(self.time_embedder)))
        adaln_idx = timestep_indices * MINIMAX_H3_MODALITY_NUM + token_tags

        h_in = h
        fn = ctrl.fn_blocks
        for blk in self.transformer_blocks[:fn]:
            h = blk(h, temb, adaln_idx, rotary_emb)
        h_fn = h
        curr_fn = h_fn - h_in

        use_cache = False
        if (
            ctrl.rdt > 0.0
            and ctrl.step_idx >= ctrl.warmup_steps
            and ctrl.step_idx < ctrl.total_nfe - 1
            and ctrl.prev_fn_res is not None
            and ctrl.prev_tail_res is not None
            and ctrl.cont < ctrl.max_cont
        ):
            diff = float(
                ((curr_fn - ctrl.prev_fn_res).abs().mean() / ctrl.prev_fn_res.abs().mean().clamp(min=1e-6)).item()
            )
            if diff < ctrl.rdt:
                use_cache = True

        if use_cache:
            h = h_fn + ctrl.prev_tail_res
            ctrl.cont += 1
            ctrl.cached += 1
        else:
            for blk in self.transformer_blocks[fn:]:
                h = blk(h, temb, adaln_idx, rotary_emb)
            ctrl.prev_tail_res = h - h_fn
            ctrl.cont = 0

        ctrl.prev_fn_res = curr_fn
        ctrl.step_idx += 1

        v_out = self.norm_out(h[:, video_indices], temb[:, 0])
        v_out = self.proj_out(v_out)
        a_out = self.audio_norm_out(h[:, audio_indices], temb[:, 1])
        a_out = self.audio_proj_out(a_out)
        if not return_dict:
            return (v_out, a_out)
        return MiniMaxH3TransformerOutput(sample=v_out, audio_sample=a_out)

    transformer.forward = types.MethodType(forward_db, transformer)


def align_frames(seconds: float, fps: int = 24) -> int:
    # MiniMax-H3 requires 17n + 5 frames at 24fps (e.g. 5s -> 124f, 10s -> 243f).
    raw = max(5.0, min(10.0, seconds)) * fps
    n = max(1, round((raw - 5) / 17))
    return 17 * n + 5


def encode_mp4(frames: np.ndarray, audio: np.ndarray | None, sample_rate: int, fps: int, output: Path) -> None:
    h, w = frames.shape[1], frames.shape[2]
    with tempfile.TemporaryDirectory() as tmp:
        raw_v = Path(tmp) / "video.raw"
        raw_v.write_bytes(np.ascontiguousarray(frames, dtype=np.uint8).tobytes())
        cmd = [
            "ffmpeg",
            "-y",
            "-f",
            "rawvideo",
            "-pix_fmt",
            "rgb24",
            "-s",
            f"{w}x{h}",
            "-r",
            str(fps),
            "-i",
            str(raw_v),
        ]
        if audio is not None and audio.size > 0:
            wav_p = Path(tmp) / "audio.wav"
            sf.write(str(wav_p), audio, sample_rate)
            cmd.extend(["-i", str(wav_p), "-c:a", "aac", "-b:a", "192k"])
        cmd.extend(
            [
                "-c:v",
                "libx264",
                "-crf",
                "18",
                "-pix_fmt",
                "yuv420p",
                "-movflags",
                "+faststart",
                str(output),
            ]
        )
        subprocess.run(cmd, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def load_optimized_pipeline(
    model_id: str,
    attention_backend: str,
    compile_blocks: bool,
) -> tuple[Any, DBCacheController]:
    from diffusers import MiniMaxH3Pipeline
    from torchao.quantization import Float8DynamicActivationFloat8WeightConfig, quantize_

    torch.backends.cuda.matmul.allow_tf32 = True
    torch.backends.cudnn.allow_tf32 = True

    pipe = MiniMaxH3Pipeline.from_pretrained(model_id, torch_dtype=torch.bfloat16)

    # 1. Truncate Qwen3-VL to 50 layers, preserve pre-norm with Identity, keep visual tower BF16.
    lm = pipe.text_encoder.model.language_model
    if hasattr(lm, "layers") and len(lm.layers) > 50:
        lm.layers = lm.layers[:50]
    lm.norm = nn.Identity()

    fp8_cfg = Float8DynamicActivationFloat8WeightConfig()
    quantize_(lm, fp8_cfg)

    # 2. Protected FP8 on DiT (leave sensitive layers in BF16/FP32) + QKV fusion.
    def dit_filter(mod: nn.Module, fqn: str) -> bool:
        if not isinstance(mod, nn.Linear):
            return False
        low = fqn.lower()
        return not any(tok in low for tok in PROTECTED_DIT_SUBSTRINGS)

    pipe.transformer.fuse_qkv_projections()
    quantize_(pipe.transformer, fp8_cfg, filter_fn=dit_filter)

    if attention_backend and attention_backend != "native":
        pipe.transformer.set_attention_backend(attention_backend)

    # 3. Training-free DBCache.
    ctrl = DBCacheController(fn_blocks=8, warmup_steps=4, rdt=0.12, max_cont=1)
    attach_dbcache(pipe.transformer, ctrl)

    pipe.to("cuda")
    if compile_blocks:
        pipe.transformer.compile_repeated_blocks(mode="default", dynamic=True)

    gc.collect()
    torch.cuda.empty_cache()
    return pipe, ctrl


def main() -> int:
    parser = argparse.ArgumentParser(description="Single-GPU accelerated MiniMax-H3 runner.")
    parser.add_argument("--model-id", default="MiniMaxAI/MiniMax-H3")
    parser.add_argument("--prompt", required=True)
    parser.add_argument("--first-frame", type=Path, default=None, help="Optional first-frame image for I2V.")
    parser.add_argument("--resolution", choices=["480p", "540p", "768p"], default="768p")
    parser.add_argument("--aspect-ratio", choices=["16:9", "9:16"], default="16:9")
    parser.add_argument("--seconds", type=float, default=5.0)
    parser.add_argument("--steps", type=int, default=20)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--attention-backend", default="native", help="native (B200) | _flash_3_hub | sage_hub (H100/H200)")
    parser.add_argument("--no-compile", action="store_true")
    parser.add_argument("--output", type=Path, default=Path("out.mp4"))
    args = parser.parse_args()

    width, height = CANVAS_PRESETS[(args.resolution, args.aspect_ratio)]
    num_frames = align_frames(args.seconds)

    t0 = time.perf_counter()
    pipe, ctrl = load_optimized_pipeline(args.model_id, args.attention_backend, compile_blocks=not args.no_compile)
    load_s = time.perf_counter() - t0
    print(f"Loaded optimized MiniMax-H3 in {load_s:.1f}s (VRAM: {torch.cuda.memory_allocated() / 1e9:.2f} GB)")

    kwargs: dict[str, Any] = {
        "prompt": args.prompt,
        "height": height,
        "width": width,
        "num_frames": num_frames,
        "num_inference_steps": args.steps,
        "generator": torch.Generator(device="cuda").manual_seed(args.seed),
    }
    if args.first_frame is not None:
        kwargs["image"] = Image.open(args.first_frame).convert("RGB")

    ctrl.reset(max(1, args.steps - 1))
    torch.cuda.reset_peak_memory_stats()
    t1 = time.perf_counter()
    with torch.inference_mode():
        result = pipe(**kwargs)
    infer_s = time.perf_counter() - t1
    peak_gb = torch.cuda.max_memory_allocated() / 1e9

    frames = np.asarray(result.frames[0])
    if frames.dtype != np.uint8:
        frames = (np.clip(frames, 0.0, 1.0) * 255).astype(np.uint8)
    audio = getattr(result, "audio", None)
    audio_np = np.asarray(audio[0]) if audio is not None else None
    encode_mp4(frames, audio_np, sample_rate=24000, fps=24, output=args.output)

    print(
        f"Done: {args.output} ({width}x{height}, {num_frames}f) | "
        f"infer={infer_s:.2f}s | dbcache_hits={ctrl.cached} | peak_vram={peak_gb:.2f} GB"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""Side-by-side visual benchmark and Markdown report generator for video models.

Takes labeled MP4 outputs produced from the same prompt/seed across different
quantization, cache, or backend configurations and:
1. Probes resolution, duration, fps, and file size via ffprobe.
2. Renders a synchronized side-by-side (1xN or 2x2) comparison MP4 with
   top-left configuration badges via ffmpeg.
3. Emits a Markdown summary table ready for PRs, issues, or technical posts.
"""

from __future__ import annotations

import argparse
import json
import math
import subprocess
import sys
from pathlib import Path


def probe_video(path: Path) -> dict[str, object]:
    cmd = [
        "ffprobe",
        "-v",
        "error",
        "-select_streams",
        "v:0",
        "-show_entries",
        "stream=width,height,r_frame_rate,duration",
        "-show_entries",
        "format=duration,size",
        "-of",
        "json",
        str(path),
    ]
    out = subprocess.check_output(cmd, text=True)
    info = json.loads(out)
    stream = (info.get("streams") or [{}])[0]
    fmt = info.get("format") or {}
    duration = float(stream.get("duration") or fmt.get("duration") or 0.0)
    size_mb = float(fmt.get("size") or 0) / (1024 * 1024)
    return {
        "width": int(stream.get("width") or 0),
        "height": int(stream.get("height") or 0),
        "fps": stream.get("r_frame_rate") or "unknown",
        "duration_s": round(duration, 2),
        "size_mb": round(size_mb, 2),
    }


def escape_drawtext(text: str) -> str:
    return (
        text.replace("\\", "\\\\")
        .replace(":", "\\:")
        .replace("'", "\\'")
        .replace("%", "\\%")
    )


def build_grid(items: list[tuple[str, Path]], output: Path, tile_width: int) -> None:
    n = len(items)
    if n < 2:
        raise ValueError("Provide at least 2 labeled videos via --inputs 'Label=path.mp4'")

    cols = 2 if n >= 3 else n
    rows = math.ceil(n / cols)

    cmd = ["ffmpeg", "-y"]
    for _, path in items:
        cmd.extend(["-i", str(path)])

    filter_parts: list[str] = []
    scaled_tags: list[str] = []
    for idx, (label, _) in enumerate(items):
        safe_label = escape_drawtext(label)
        tag = f"v{idx}"
        filter_parts.append(
            f"[{idx}:v]scale={tile_width}:-2:flags=lanczos,"
            f"drawbox=x=12:y=12:w=iw-24:h=34:color=black@0.65:t=fill,"
            f"drawtext=text='{safe_label}':x=22:y=21:fontsize=18:fontcolor=white[{tag}]"
        )
        scaled_tags.append(f"[{tag}]")

    if rows == 1:
        layout = "".join(scaled_tags) + f"hstack=inputs={n}[outv]"
    else:
        row_tags: list[str] = []
        for r in range(rows):
            row_slice = scaled_tags[r * cols : (r + 1) * cols]
            if len(row_slice) == 1:
                row_tags.append(row_slice[0])
            else:
                rtag = f"row{r}"
                filter_parts.append(f"{''.join(row_slice)}hstack=inputs={len(row_slice)}[{rtag}]")
                row_tags.append(f"[{rtag}]")
        layout = f"{''.join(row_tags)}vstack=inputs={len(row_tags)}[outv]"

    filter_complex = ";".join(filter_parts + [layout])
    cmd.extend(
        [
            "-filter_complex",
            filter_complex,
            "-map",
            "[outv]",
            "-map",
            "0:a?",
            "-c:v",
            "libx264",
            "-crf",
            "18",
            "-pix_fmt",
            "yuv420p",
            "-movflags",
            "+faststart",
            "-shortest",
            str(output),
        ]
    )
    subprocess.run(cmd, check=True)


def parse_input_spec(raw: str) -> tuple[str, Path]:
    if "=" not in raw:
        path = Path(raw)
        return path.stem, path
    label, path_str = raw.split("=", 1)
    return label.strip(), Path(path_str.strip())


def main() -> int:
    parser = argparse.ArgumentParser(description="Build side-by-side comparison video and Markdown summary.")
    parser.add_argument(
        "--inputs",
        nargs="+",
        required=True,
        help="Two or more inputs formatted as 'Label=path/to/video.mp4'",
    )
    parser.add_argument("--output", type=Path, default=Path("comparison.mp4"), help="Output comparison MP4 path.")
    parser.add_argument("--tile-width", type=int, default=640, help="Per-tile width in pixels (default: 640).")
    args = parser.parse_args()

    items = [parse_input_spec(raw) for raw in args.inputs]
    for label, path in items:
        if not path.is_file():
            print(f"error: input file not found for {label!r}: {path}", file=sys.stderr)
            return 1

    print("| Configuration | Resolution | Duration | FPS | File Size |")
    print("| :--- | :---: | :---: | :---: | :---: |")
    for label, path in items:
        meta = probe_video(path)
        print(
            f"| {label} | `{meta['width']}x{meta['height']}` | "
            f"`{meta['duration_s']}s` | `{meta['fps']}` | `{meta['size_mb']} MB` |"
        )

    build_grid(items, args.output, args.tile_width)
    print(f"\nWrote comparison video to {args.output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

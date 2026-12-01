/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

For commercial licensing, please contact support@quantumnous.com
*/

import { Volume2, VolumeX } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';

type ResponsivePhoto = {
  avif: string;
  src: string;
  webp: string;
};

type LiveLayer = 'droplets' | 'none';

type AmbientBackdropProps = {
  alt: string;
  audioSrc?: string;
  labelOff: string;
  labelOn: string;
  liveLayer?: LiveLayer;
  photo: ResponsivePhoto;
  videoMp4: string;
  videoWebm: string;
};

type ActivePlayer = {
  id: symbol;
  stop: () => void;
};

type NetworkInformationLike = {
  saveData?: boolean;
};

type NavigatorWithConnection = Navigator & {
  connection?: NetworkInformationLike;
};

type WindowWithWebkitAudio = Window & {
  webkitAudioContext?: typeof AudioContext;
};

const AUDIO_TRIM_S = 0.35;
const AUDIO_XFADE_S = 2.6;
const CURVE_POINTS = 32;

let sharedCtx: AudioContext | null = null;
const decodedBuffers = new Map<string, Promise<AudioBuffer>>();
let activePlayer: ActivePlayer | null = null;

function buildEqualPowerCurves() {
  const fadeIn = new Float32Array(CURVE_POINTS);
  const fadeOut = new Float32Array(CURVE_POINTS);
  for (let i = 0; i < CURVE_POINTS; i += 1) {
    const progress = i / (CURVE_POINTS - 1);
    fadeIn[i] = Math.sin(progress * Math.PI * 0.5);
    fadeOut[i] = Math.cos(progress * Math.PI * 0.5);
  }
  return { fadeIn, fadeOut };
}

function getAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') return null;
  if (!sharedCtx) {
    const Ctor =
      window.AudioContext ||
      (window as WindowWithWebkitAudio).webkitAudioContext;
    if (!Ctor) return null;
    sharedCtx = new Ctor();
  }
  return sharedCtx;
}

function loadAudioBuffer(ctx: AudioContext, url: string): Promise<AudioBuffer> {
  const cached = decodedBuffers.get(url);
  if (cached) return cached;
  const pending = fetch(url)
    .then((response) => {
      if (!response.ok) {
        throw new Error(`Audio fetch failed (${response.status})`);
      }
      return response.arrayBuffer();
    })
    .then((bytes) => ctx.decodeAudioData(bytes))
    .catch((err) => {
      decodedBuffers.delete(url);
      throw err;
    });
  decodedBuffers.set(url, pending);
  return pending;
}

function shouldSkipAutoVideo(): boolean {
  if (typeof window === 'undefined') return true;
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    return true;
  }
  const nav = navigator as NavigatorWithConnection;
  return Boolean(nav.connection?.saveData);
}

/* Dual-voice equal-power Web Audio looper. Skipping the cyclic 0.35s lead-in
   and run-out avoids AAC encoder priming silence at the loop seam, while the
   optional live droplet layer keeps quiet water scenes non-periodic. */
function startGaplessAmbient(
  ctx: AudioContext,
  buffer: AudioBuffer,
  liveLayer: LiveLayer,
  onEnded?: () => void,
) {
  const usableDur = Math.max(4, buffer.duration - AUDIO_TRIM_S * 2);
  const xfade = Math.min(AUDIO_XFADE_S, usableDur * 0.25);
  const step = usableDur - xfade;
  const { fadeIn, fadeOut } = buildEqualPowerCurves();

  const master = ctx.createGain();
  master.gain.setValueAtTime(0.0001, ctx.currentTime);
  master.gain.linearRampToValueAtTime(0.9, ctx.currentTime + 0.35);
  master.connect(ctx.destination);

  let stopped = false;
  const timers = new Set<number>();
  const sources = new Set<AudioBufferSourceNode>();

  const scheduleTimer = (fn: () => void, delayMs: number) => {
    const id = window.setTimeout(() => {
      timers.delete(id);
      fn();
    }, delayMs);
    timers.add(id);
  };

  const scheduleVoice = (startTime: number, firstVoice: boolean) => {
    if (stopped) return;
    const source = ctx.createBufferSource();
    source.buffer = buffer;
    const gain = ctx.createGain();
    gain.gain.setValueAtTime(firstVoice ? 1 : 0, startTime);
    if (!firstVoice) {
      gain.gain.setValueCurveAtTime(fadeIn, startTime, xfade);
    }
    gain.gain.setValueCurveAtTime(fadeOut, startTime + step, xfade);

    source.connect(gain);
    gain.connect(master);
    source.start(startTime, AUDIO_TRIM_S, usableDur);
    sources.add(source);
    source.onended = () => {
      sources.delete(source);
    };

    const nextStart = startTime + step;
    const scheduleDelay = Math.max(
      50,
      (nextStart - ctx.currentTime - 1.2) * 1000,
    );
    scheduleTimer(() => scheduleVoice(nextStart, false), scheduleDelay);
  };

  scheduleVoice(ctx.currentTime + 0.03, true);

  if (liveLayer === 'droplets') {
    const triggerDroplet = () => {
      if (stopped) return;
      const now = ctx.currentTime;
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      const baseHz = 950 + Math.random() * 1100;
      osc.type = 'sine';
      osc.frequency.setValueAtTime(baseHz, now);
      osc.frequency.exponentialRampToValueAtTime(
        baseHz * (1.6 + Math.random() * 0.5),
        now + 0.075,
      );
      const peak = 0.016 + Math.random() * 0.02;
      gain.gain.setValueAtTime(0.0001, now);
      gain.gain.linearRampToValueAtTime(peak, now + 0.003);
      gain.gain.exponentialRampToValueAtTime(0.0001, now + 0.085);
      osc.connect(gain);
      if (typeof ctx.createStereoPanner === 'function') {
        const pan = ctx.createStereoPanner();
        pan.pan.value = (Math.random() - 0.5) * 1.3;
        gain.connect(pan);
        pan.connect(master);
      } else {
        gain.connect(master);
      }
      osc.start(now);
      osc.stop(now + 0.1);
      scheduleTimer(triggerDroplet, 2400 + Math.random() * 5200);
    };
    scheduleTimer(triggerDroplet, 1900);
  }

  return () => {
    if (stopped) return;
    stopped = true;
    timers.forEach((id) => window.clearTimeout(id));
    timers.clear();
    const now = ctx.currentTime;
    master.gain.cancelScheduledValues(now);
    master.gain.setValueAtTime(Math.max(0.0001, master.gain.value), now);
    master.gain.linearRampToValueAtTime(0.0001, now + 0.3);
    window.setTimeout(() => {
      sources.forEach((source) => {
        try {
          source.stop();
        } catch {
          // Source already ended.
        }
      });
      sources.clear();
      master.disconnect();
    }, 340);
    onEnded?.();
  };
}

export function AmbientBackdrop({
  alt,
  audioSrc,
  labelOff,
  labelOn,
  liveLayer = 'none',
  photo,
  videoMp4,
  videoWebm,
}: AmbientBackdropProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const playerIdRef = useRef<symbol>(Symbol('ambient-player'));
  const requestSeqRef = useRef(0);

  const [loadVideo, setLoadVideo] = useState(false);
  const [videoReady, setVideoReady] = useState(false);
  const [inView, setInView] = useState(false);
  const [playingAudio, setPlayingAudio] = useState(false);
  const [loadingAudio, setLoadingAudio] = useState(false);

  /* Defer fetching the video until the visitor scrolls near this band, and
     pause playback while off-screen so background sections never burn GPU. */
  useEffect(() => {
    if (shouldSkipAutoVideo()) return undefined;
    const node = containerRef.current;
    if (!node || typeof IntersectionObserver === 'undefined') {
      setLoadVideo(true);
      setInView(true);
      return undefined;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries.some((entry) => entry.isIntersecting);
        setInView(visible);
        if (visible) setLoadVideo(true);
      },
      { rootMargin: '240px 0px' },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || !loadVideo) return undefined;

    // React 18 does not serialize the `muted` attribute onto video elements,
    // which causes Safari and stricter autoplay policies to block playback.
    video.defaultMuted = true;
    video.muted = true;
    video.setAttribute('muted', '');
    if (video.readyState >= 2) {
      setVideoReady(true);
    }

    const syncPlayback = () => {
      if (inView && !document.hidden) {
        video.muted = true;
        void video.play().catch(() => {
          // Autoplay may be deferred by browser power-saving mode; poster stays visible.
        });
      } else {
        video.pause();
      }
    };

    syncPlayback();
    document.addEventListener('visibilitychange', syncPlayback);
    return () => document.removeEventListener('visibilitychange', syncPlayback);
  }, [inView, loadVideo]);

  /* Stop ambient sound cleanly if the page unmounts or the tab hides. */
  useEffect(() => {
    const id = playerIdRef.current;
    const onVisibility = () => {
      if (document.hidden && activePlayer?.id === id) {
        activePlayer.stop();
        activePlayer = null;
      }
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      document.removeEventListener('visibilitychange', onVisibility);
      requestSeqRef.current += 1;
      if (activePlayer?.id === id) {
        activePlayer.stop();
        activePlayer = null;
      }
    };
  }, []);

  const handleToggleAudio = () => {
    if (!audioSrc) return;
    const id = playerIdRef.current;

    if (activePlayer?.id === id) {
      requestSeqRef.current += 1;
      activePlayer.stop();
      activePlayer = null;
      setLoadingAudio(false);
      setPlayingAudio(false);
      return;
    }

    if (activePlayer) {
      activePlayer.stop();
      activePlayer = null;
    }

    // Create and unlock AudioContext synchronously inside the user gesture for iOS Safari.
    const ctx = getAudioContext();
    if (!ctx) return;
    if (ctx.state === 'suspended') {
      void ctx.resume();
    }

    const seq = requestSeqRef.current + 1;
    requestSeqRef.current = seq;
    setLoadingAudio(true);

    void loadAudioBuffer(ctx, audioSrc)
      .then((buffer) => {
        if (requestSeqRef.current !== seq) return;
        const stop = startGaplessAmbient(ctx, buffer, liveLayer, () => {
          setPlayingAudio(false);
        });
        activePlayer = { id, stop };
        setLoadingAudio(false);
        setPlayingAudio(true);
      })
      .catch(() => {
        if (requestSeqRef.current === seq) {
          setLoadingAudio(false);
          setPlayingAudio(false);
        }
      });
  };

  const handleCanPlay = () => {
    setVideoReady(true);
    const video = videoRef.current;
    if (video && inView && !document.hidden && video.paused) {
      video.muted = true;
      void video.play().catch(() => {});
    }
  };

  const handleEnded = () => {
    const video = videoRef.current;
    if (video && inView && !document.hidden) {
      video.currentTime = 0;
      void video.play().catch(() => {});
    }
  };

  return (
    <div className='lazu-home__ambient' ref={containerRef}>
      <picture>
        <source sizes='100vw' srcSet={photo.avif} type='image/avif' />
        <source sizes='100vw' srcSet={photo.webp} type='image/webp' />
        <img
          alt={alt}
          className='lazu-home__photo'
          decoding='async'
          loading='lazy'
          src={photo.src}
        />
      </picture>

      {loadVideo ? (
        <video
          aria-hidden='true'
          autoPlay
          className={`lazu-home__photo lazu-home__video${
            videoReady ? ' is-ready' : ''
          }`}
          loop
          muted
          onCanPlay={handleCanPlay}
          onEnded={handleEnded}
          onLoadedData={handleCanPlay}
          onPlaying={handleCanPlay}
          playsInline
          preload='auto'
          ref={videoRef}
          tabIndex={-1}
        >
          <source src={videoWebm} type='video/webm' />
          <source src={videoMp4} type='video/mp4' />
        </video>
      ) : null}

      {audioSrc ? (
        <button
          aria-busy={loadingAudio || undefined}
          aria-label={playingAudio ? labelOn : labelOff}
          aria-pressed={playingAudio}
          className={`lazu-home__mono lazu-home__sound${
            playingAudio ? ' is-playing' : ''
          }`}
          data-owns-chrome=''
          onClick={handleToggleAudio}
          type='button'
        >
          {playingAudio ? (
            <Volume2 aria-hidden='true' size={13} strokeWidth={1.75} />
          ) : (
            <VolumeX aria-hidden='true' size={13} strokeWidth={1.75} />
          )}
          <span>{playingAudio ? labelOn : labelOff}</span>
        </button>
      ) : null}
    </div>
  );
}

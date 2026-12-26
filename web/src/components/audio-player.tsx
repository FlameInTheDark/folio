import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent as ReactPointerEvent,
} from 'react';
import {
  LoaderCircle,
  Pause,
  Play,
  RotateCcw,
  RotateCw,
  Volume1,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { extension, humanSize, type Item } from '@/lib/files';
import { cn } from '@/utils/cn';
import './audio-player.css';

const WAVEFORM_BARS = 72;
const SKIP_SECONDS = 10;
const PLAYBACK_RATES = [0.75, 1, 1.25, 1.5, 2];
const EQUALIZER_BARS = [
  { height: 42, duration: 0.72, delay: -0.32 },
  { height: 72, duration: 0.96, delay: -0.18 },
  { height: 100, duration: 0.82, delay: -0.52 },
  { height: 66, duration: 1.08, delay: -0.28 },
  { height: 36, duration: 0.68, delay: -0.44 },
];

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value));
}

function formatTime(value: number) {
  if (!Number.isFinite(value) || value < 0) return '0:00';
  const total = Math.floor(value);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  if (hours > 0) {
    return `${hours}:${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
  }
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function formatRate(rate: number) {
  return `${rate}\u00d7`;
}

function trackTitle(name: string) {
  const ext = extension(name);
  if (!ext) return name;
  const stem = name.slice(0, -(ext.length + 1));
  return stem || name;
}

function audioFormat(name: string, mime?: string) {
  const ext = extension(name);
  if (ext) return ext.toUpperCase();
  const subtype = (mime ?? '').split('/')[1]?.split(';')[0];
  return subtype ? subtype.toUpperCase() : 'AUDIO';
}

/** Stable waveform silhouette derived from the track, so each file has its own shape. */
function createWaveform(seed: string, count = WAVEFORM_BARS) {
  let hash = 2166136261;
  for (let index = 0; index < seed.length; index++) {
    hash ^= seed.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  let state = hash >>> 0 || 1;
  const random = () => {
    state = (state + 0x6d2b79f5) | 0;
    let value = Math.imul(state ^ (state >>> 15), 1 | state);
    value ^= value + Math.imul(value ^ (value >>> 7), 61 | value);
    return ((value ^ (value >>> 14)) >>> 0) / 4294967296;
  };
  const phase = random() * Math.PI * 2;
  const bars: number[] = [];
  for (let index = 0; index < count; index++) {
    const position = index / (count - 1);
    const envelope = 0.68 + 0.32 * Math.sin(Math.PI * position);
    const swell = Math.abs(Math.sin(index * 0.27 + phase)) * 0.34;
    const echo = Math.abs(Math.sin(index * 0.11 + phase * 0.6)) * 0.24;
    const grain = random() * 0.34;
    bars.push(Math.round(clamp((0.16 + swell + echo + grain) * envelope, 0.14, 1) * 100));
  }
  return bars;
}

export function AudioPreview({
  item,
  url,
  startAt,
  onError,
  className,
}: {
  item: Item;
  url: string;
  startAt?: number;
  onError?: () => void;
  className?: string;
}) {
  const audioRef = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [buffering, setBuffering] = useState(false);
  const [duration, setDuration] = useState(0);
  const [currentTime, setCurrentTime] = useState(0);
  const [buffered, setBuffered] = useState(0);
  const [volume, setVolume] = useState(1);
  const [muted, setMuted] = useState(false);
  const [rate, setRate] = useState(1);
  const [sliderHover, setSliderHover] = useState<number | null>(null);
  const [scrubbing, setScrubbing] = useState(false);

  const waveform = useMemo(
    () => createWaveform(`${item.id}:${item.name}:${item.size}`),
    [item.id, item.name, item.size],
  );
  const title = trackTitle(item.name);
  const format = audioFormat(item.name, item.mime);
  const effectiveVolume = muted ? 0 : volume;
  const progress = duration > 0 ? clamp(currentTime / duration, 0, 1) : 0;
  const marker = scrubbing ? progress : sliderHover;
  const showMarker = duration > 0 && marker !== null;
  const seekValue = duration > 0 ? Math.round(progress * 1000) : 0;
  const VolumeIcon = effectiveVolume === 0 ? VolumeX : effectiveVolume < 0.5 ? Volume1 : Volume2;

  useEffect(() => {
    const audio = audioRef.current;
    return () => {
      audio?.pause();
    };
  }, []);

  useEffect(() => {
    const audio = audioRef.current;
    if (!audio) return;
    audio.volume = clamp(volume, 0, 1);
    audio.muted = muted;
  }, [volume, muted]);

  useEffect(() => {
    const audio = audioRef.current;
    if (!audio) return;
    audio.playbackRate = rate;
    audio.defaultPlaybackRate = rate;
  }, [rate]);

  function safePlay(audio: HTMLAudioElement) {
    void audio.play().catch(() => {
      setPlaying(false);
      setBuffering(false);
    });
  }

  function syncBuffered(audio: HTMLAudioElement) {
    const total = Number.isFinite(audio.duration) ? audio.duration : 0;
    if (total <= 0 || audio.buffered.length === 0) {
      setBuffered(0);
      return;
    }
    setBuffered(clamp(audio.buffered.end(audio.buffered.length - 1) / total, 0, 1));
  }

  function handleLoadedMetadata() {
    const audio = audioRef.current;
    if (!audio) return;
    const nextDuration = Number.isFinite(audio.duration) ? audio.duration : 0;
    setDuration(nextDuration);
    syncBuffered(audio);
    if (startAt !== undefined && startAt > 0) {
      const target = nextDuration > 0 ? Math.min(startAt, Math.max(0, nextDuration - 0.1)) : startAt;
      audio.currentTime = target;
      setCurrentTime(target);
      safePlay(audio);
    }
  }

  function seekTo(nextTime: number) {
    const audio = audioRef.current;
    const total = Number.isFinite(audio?.duration) ? (audio?.duration ?? 0) : duration;
    if (total <= 0) return;
    const target = clamp(nextTime, 0, total);
    if (audio) audio.currentTime = target;
    setCurrentTime(target);
  }

  function handleSeek(value: number) {
    if (duration <= 0) return;
    seekTo((value / 1000) * duration);
  }

  function skip(delta: number) {
    const audio = audioRef.current;
    if (!audio) return;
    const total = Number.isFinite(audio.duration) ? audio.duration : duration;
    if (total <= 0) return;
    seekTo(clamp(audio.currentTime + delta, 0, total));
  }

  function togglePlay() {
    const audio = audioRef.current;
    if (!audio) return;
    if (!audio.paused) {
      audio.pause();
      return;
    }
    if (audio.ended || (duration > 0 && audio.currentTime >= duration - 0.05)) {
      audio.currentTime = 0;
      setCurrentTime(0);
    }
    safePlay(audio);
  }

  function cycleRate() {
    const index = PLAYBACK_RATES.indexOf(rate);
    setRate(PLAYBACK_RATES[(index + 1) % PLAYBACK_RATES.length]);
  }

  function toggleMute() {
    if (muted || volume === 0) {
      setMuted(false);
      if (volume === 0) setVolume(0.7);
      return;
    }
    setMuted(true);
  }

  function changeVolume(next: number) {
    setVolume(clamp(next, 0, 1));
    setMuted(next === 0);
  }

  function handleWavePointerMove(event: ReactPointerEvent<HTMLDivElement>) {
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0) return;
    setSliderHover(clamp((event.clientX - rect.left) / rect.width, 0, 1));
  }

  function handleSeekPointerUp(event: ReactPointerEvent<HTMLInputElement>) {
    setScrubbing(false);
    if (event.pointerType !== 'mouse') setSliderHover(null);
  }

  const waveStyle = {
    '--progress': `${progress * 100}%`,
    '--buffered': `${buffered * 100}%`,
    '--marker': `${(marker ?? 0) * 100}%`,
  } as CSSProperties;
  const volumeStyle = { '--volume': `${effectiveVolume * 100}%` } as CSSProperties;

  return (
    <section className={cn('audio-preview', className)} aria-label={`Audio player for ${item.name}`}>
      <audio
        ref={audioRef}
        src={url}
        preload="metadata"
        className="audio-element"
        onLoadedMetadata={handleLoadedMetadata}
        onDurationChange={(event) => {
          const audio = event.currentTarget;
          if (Number.isFinite(audio.duration)) setDuration(audio.duration);
        }}
        onTimeUpdate={(event) => {
          if (!scrubbing) setCurrentTime(event.currentTarget.currentTime);
        }}
        onSeeked={(event) => setCurrentTime(event.currentTarget.currentTime)}
        onProgress={(event) => syncBuffered(event.currentTarget)}
        onPlay={() => setPlaying(true)}
        onPlaying={() => {
          setBuffering(false);
          setPlaying(true);
        }}
        onWaiting={() => setBuffering(true)}
        onCanPlay={() => setBuffering(false)}
        onPause={() => {
          setPlaying(false);
          setBuffering(false);
        }}
        onEnded={() => {
          setPlaying(false);
          setBuffering(false);
        }}
        onError={() => onError?.()}
      />

      <div className="audio-player">
        <div className="audio-player-head">
          <div className={cn('audio-art', playing && 'is-playing')} aria-hidden="true">
            <span className="audio-art-bars">
              {EQUALIZER_BARS.map((bar, index) => (
                <i
                  key={index}
                  style={
                    {
                      '--height': `${bar.height}%`,
                      '--duration': `${bar.duration}s`,
                      '--delay': `${bar.delay}s`,
                    } as CSSProperties
                  }
                />
              ))}
            </span>
          </div>
          <div className="audio-player-info">
            <div className="audio-meta">
              <span className="audio-format-badge">{format}</span>
              {item.size > 0 && (
                <>
                  <span className="audio-meta-dot" aria-hidden="true" />
                  <span>{humanSize(item.size)}</span>
                </>
              )}
            </div>
            <div className="audio-title" title={item.name}>
              {title}
            </div>
          </div>
        </div>

        <div className="audio-wave-shell">
          <div
            className="audio-wave"
            data-marking={showMarker ? 'true' : 'false'}
            data-scrubbing={scrubbing ? 'true' : 'false'}
            style={waveStyle}
            onPointerMove={handleWavePointerMove}
            onPointerLeave={() => setSliderHover(null)}
          >
            <div className="audio-wave-tip" aria-hidden="true">
              {formatTime((marker ?? 0) * duration)}
            </div>
            <div className="audio-wave-cursor" aria-hidden="true" />
            <div className="audio-wave-bars audio-wave-base" aria-hidden="true">
              {waveform.map((height, index) => (
                <i key={index} style={{ '--h': height } as CSSProperties} />
              ))}
            </div>
            <div className="audio-wave-bars audio-wave-buffered" aria-hidden="true">
              {waveform.map((height, index) => (
                <i key={index} style={{ '--h': height } as CSSProperties} />
              ))}
            </div>
            <div className="audio-wave-bars audio-wave-played" aria-hidden="true">
              {waveform.map((height, index) => (
                <i key={index} style={{ '--h': height } as CSSProperties} />
              ))}
            </div>
            <input
              type="range"
              min={0}
              max={1000}
              step={1}
              value={seekValue}
              disabled={duration <= 0}
              className="audio-wave-input"
              aria-label={`Seek audio for ${item.name}`}
              aria-valuetext={`${formatTime(currentTime)} of ${duration > 0 ? formatTime(duration) : 'unknown length'}`}
              onChange={(event) => handleSeek(Number(event.currentTarget.value))}
              onPointerDown={() => setScrubbing(true)}
              onPointerUp={handleSeekPointerUp}
              onPointerCancel={handleSeekPointerUp}
              onBlur={() => setScrubbing(false)}
            />
          </div>
          <div className="audio-times" aria-hidden="true">
            <span className="audio-time-current">{formatTime(currentTime)}</span>
            <span className="audio-time-total">{duration > 0 ? formatTime(duration) : '--:--'}</span>
          </div>
        </div>

        <div className="audio-controls">
          <div className="audio-volume">
            <button
              type="button"
              className="audio-icon-btn"
              aria-label={effectiveVolume === 0 ? 'Unmute' : 'Mute'}
              title={effectiveVolume === 0 ? 'Unmute' : 'Mute'}
              onClick={toggleMute}
            >
              <VolumeIcon size={18} />
            </button>
            <input
              type="range"
              min={0}
              max={1}
              step={0.01}
              value={effectiveVolume}
              className="audio-volume-slider"
              style={volumeStyle}
              aria-label="Volume"
              aria-valuetext={`${Math.round(effectiveVolume * 100)}%`}
              onChange={(event) => changeVolume(Number(event.currentTarget.value))}
            />
          </div>

          <div className="audio-transport">
            <button
              type="button"
              className="audio-skip-btn"
              aria-label={`Back ${SKIP_SECONDS} seconds`}
              title={`Back ${SKIP_SECONDS} seconds`}
              disabled={duration <= 0}
              onClick={() => skip(-SKIP_SECONDS)}
            >
              <RotateCcw size={20} />
              <span className="audio-skip-label" aria-hidden="true">
                {SKIP_SECONDS}
              </span>
            </button>
            <button
              type="button"
              className="audio-play-btn"
              aria-label={playing ? 'Pause' : 'Play'}
              aria-busy={buffering}
              title={playing ? 'Pause' : 'Play'}
              onClick={togglePlay}
            >
              {buffering ? (
                <LoaderCircle size={22} className="audio-spin" />
              ) : playing ? (
                <Pause size={21} fill="currentColor" strokeWidth={1.5} />
              ) : (
                <Play size={22} fill="currentColor" strokeWidth={1.5} className="audio-play-icon" />
              )}
            </button>
            <button
              type="button"
              className="audio-skip-btn"
              aria-label={`Forward ${SKIP_SECONDS} seconds`}
              title={`Forward ${SKIP_SECONDS} seconds`}
              disabled={duration <= 0}
              onClick={() => skip(SKIP_SECONDS)}
            >
              <RotateCw size={20} />
              <span className="audio-skip-label" aria-hidden="true">
                {SKIP_SECONDS}
              </span>
            </button>
          </div>

          <div className="audio-side">
            <button
              type="button"
              className="audio-rate-btn"
              data-active={rate !== 1 ? 'true' : 'false'}
              aria-label={`Playback speed ${rate} times`}
              title="Change playback speed"
              onClick={cycleRate}
            >
              {formatRate(rate)}
            </button>
          </div>
        </div>

        <span className="sr-only" role="status" aria-live="polite">
          {buffering && playing ? 'Buffering audio' : playing ? 'Playing' : 'Paused'}
        </span>
      </div>
    </section>
  );
}

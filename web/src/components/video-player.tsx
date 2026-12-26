import {
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type FocusEvent as ReactFocusEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react';
import {
  LoaderCircle,
  Maximize2,
  Minimize2,
  Pause,
  PictureInPicture2,
  Play,
  RotateCcw,
  RotateCw,
  Volume1,
  Volume2,
  VolumeX,
} from 'lucide-react';
import type { Item } from '@/lib/files';
import { cn } from '@/utils/cn';
import './video-player.css';

const SKIP_SECONDS = 10;
const ARROW_SKIP_SECONDS = 5;
const PLAYBACK_RATES = [0.75, 1, 1.25, 1.5, 2];
const CONTROLS_HIDE_DELAY = 2800;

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

export function VideoPreview({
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
  const rootRef = useRef<HTMLElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const hideTimerRef = useRef<number | null>(null);
  const keyboardModeRef = useRef(false);
  const [playing, setPlaying] = useState(false);
  const [buffering, setBuffering] = useState(true);
  const [ended, setEnded] = useState(false);
  const [duration, setDuration] = useState(0);
  const [currentTime, setCurrentTime] = useState(0);
  const [buffered, setBuffered] = useState(0);
  const [volume, setVolume] = useState(1);
  const [muted, setMuted] = useState(true);
  const [rate, setRate] = useState(1);
  const [fullscreen, setFullscreen] = useState(false);
  const [pictureInPicture, setPictureInPicture] = useState(false);
  const [pipSupported] = useState(
    () => typeof document !== 'undefined' && Boolean(document.pictureInPictureEnabled),
  );
  const [controlsVisible, setControlsVisible] = useState(true);
  const [controlsHovered, setControlsHovered] = useState(false);
  const [controlsFocused, setControlsFocused] = useState(false);
  const [scrubbing, setScrubbing] = useState(false);
  const [timelineHover, setTimelineHover] = useState<number | null>(null);

  const effectiveVolume = muted ? 0 : volume;
  const progress = duration > 0 ? clamp(currentTime / duration, 0, 1) : 0;
  const marker = scrubbing ? progress : timelineHover;
  const showMarker = duration > 0 && marker !== null;
  const seekValue = duration > 0 ? Math.round(progress * 1000) : 0;
  const VolumeIcon = effectiveVolume === 0 ? VolumeX : effectiveVolume < 0.5 ? Volume1 : Volume2;

  function clearHideTimer() {
    if (hideTimerRef.current !== null) {
      window.clearTimeout(hideTimerRef.current);
      hideTimerRef.current = null;
    }
  }

  function scheduleHide() {
    clearHideTimer();
    if (!playing || controlsHovered || controlsFocused || scrubbing || buffering) return;
    hideTimerRef.current = window.setTimeout(() => {
      hideTimerRef.current = null;
      setControlsVisible(false);
    }, CONTROLS_HIDE_DELAY);
  }

  function revealControls() {
    setControlsVisible(true);
    scheduleHide();
  }

  function safePlay(video: HTMLVideoElement) {
    const playback = video.play();
    if (!playback) return;
    void playback.catch((error: unknown) => {
      if (error instanceof DOMException && error.name === 'AbortError') return;
      setPlaying(false);
      setBuffering(false);
    });
  }

  function syncBuffered(video: HTMLVideoElement) {
    const total = Number.isFinite(video.duration) ? video.duration : 0;
    if (total <= 0 || video.buffered.length === 0) {
      setBuffered(0);
      return;
    }
    setBuffered(clamp(video.buffered.end(video.buffered.length - 1) / total, 0, 1));
  }

  useEffect(() => {
    const video = videoRef.current;
    return () => {
      if (hideTimerRef.current !== null) window.clearTimeout(hideTimerRef.current);
      video?.pause();
    };
  }, []);

  useEffect(() => {
    const handleFullscreenChange = () => {
      setFullscreen(document.fullscreenElement === rootRef.current);
    };
    document.addEventListener('fullscreenchange', handleFullscreenChange);
    return () => document.removeEventListener('fullscreenchange', handleFullscreenChange);
  }, []);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const enter = () => setPictureInPicture(true);
    const leave = () => setPictureInPicture(false);
    video.addEventListener('enterpictureinpicture', enter);
    video.addEventListener('leavepictureinpicture', leave);
    return () => {
      video.removeEventListener('enterpictureinpicture', enter);
      video.removeEventListener('leavepictureinpicture', leave);
    };
  }, []);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    video.volume = clamp(volume, 0, 1);
    video.muted = muted;
  }, [volume, muted]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    video.playbackRate = rate;
    video.defaultPlaybackRate = rate;
  }, [rate]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    video.muted = true;
    safePlay(video);
  }, []);

  useEffect(() => {
    if (!playing || controlsHovered || controlsFocused || scrubbing || buffering) {
      clearHideTimer();
      setControlsVisible(true);
      return;
    }
    scheduleHide();
    return clearHideTimer;
  }, [playing, controlsHovered, controlsFocused, scrubbing, buffering]);

  function handleLoadedMetadata() {
    const video = videoRef.current;
    if (!video) return;
    const nextDuration = Number.isFinite(video.duration) ? video.duration : 0;
    setDuration(nextDuration);
    syncBuffered(video);
    if (startAt !== undefined && startAt > 0) {
      const target = nextDuration > 0 ? Math.min(startAt, Math.max(0, nextDuration - 0.1)) : startAt;
      video.currentTime = target;
      setCurrentTime(target);
    }
  }

  function seekTo(nextTime: number) {
    const video = videoRef.current;
    const total = Number.isFinite(video?.duration) ? (video?.duration ?? 0) : duration;
    if (total <= 0) return;
    const target = clamp(nextTime, 0, total);
    if (video) video.currentTime = target;
    setCurrentTime(target);
    setEnded(false);
  }

  function handleSeek(value: number) {
    if (duration <= 0) return;
    seekTo((value / 1000) * duration);
  }

  function skip(delta: number) {
    const video = videoRef.current;
    if (!video) return;
    const total = Number.isFinite(video.duration) ? video.duration : duration;
    if (total <= 0) return;
    seekTo(clamp(video.currentTime + delta, 0, total));
  }

  function togglePlay() {
    const video = videoRef.current;
    if (!video) return;
    if (!video.paused) {
      video.pause();
      return;
    }
    if (video.ended || ended || (duration > 0 && video.currentTime >= duration - 0.05)) {
      video.currentTime = 0;
      setCurrentTime(0);
      setEnded(false);
    }
    safePlay(video);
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

  function toggleFullscreen() {
    const root = rootRef.current;
    if (!root) return;
    if (document.fullscreenElement === root) {
      void document.exitFullscreen().catch(() => {});
      return;
    }
    if (typeof root.requestFullscreen === 'function') {
      void root.requestFullscreen().catch(() => {});
      return;
    }
    const video = videoRef.current as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null;
    video?.webkitEnterFullscreen?.();
  }

  function togglePictureInPicture() {
    const video = videoRef.current;
    if (!video || !pipSupported || typeof video.requestPictureInPicture !== 'function') return;
    if (document.pictureInPictureElement === video) {
      void document.exitPictureInPicture().catch(() => {});
      return;
    }
    void video.requestPictureInPicture().catch(() => {});
  }

  function handleTimelinePointerMove(event: ReactPointerEvent<HTMLDivElement>) {
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0) return;
    setTimelineHover(clamp((event.clientX - rect.left) / rect.width, 0, 1));
  }

  function handleTimelinePointerUp(event: ReactPointerEvent<HTMLInputElement>) {
    setScrubbing(false);
    if (event.pointerType !== 'mouse') setTimelineHover(null);
  }

  function handleStageClick(event: React.MouseEvent<HTMLElement>) {
    if (event.target !== event.currentTarget) return;
    rootRef.current?.focus({ preventScroll: true });
    togglePlay();
  }

  function handleSurfaceClick() {
    rootRef.current?.focus({ preventScroll: true });
    togglePlay();
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLElement>) {
    if (event.target !== event.currentTarget) return;
    const key = event.key.toLowerCase();
    if (key === ' ' || key === 'k') {
      event.preventDefault();
      revealControls();
      togglePlay();
      return;
    }
    if (key === 'arrowleft' || key === 'j') {
      event.preventDefault();
      revealControls();
      skip(key === 'j' ? -SKIP_SECONDS : -ARROW_SKIP_SECONDS);
      return;
    }
    if (key === 'arrowright' || key === 'l') {
      event.preventDefault();
      revealControls();
      skip(key === 'l' ? SKIP_SECONDS : ARROW_SKIP_SECONDS);
      return;
    }
    if (key === 'm') {
      event.preventDefault();
      revealControls();
      toggleMute();
      return;
    }
    if (key === 'f') {
      event.preventDefault();
      revealControls();
      toggleFullscreen();
    }
  }

  const timelineStyle = {
    '--progress': `${progress * 100}%`,
    '--buffered': `${buffered * 100}%`,
    '--marker': `${(marker ?? 0) * 100}%`,
  } as CSSProperties;
  const volumeStyle = { '--volume': `${effectiveVolume * 100}%` } as CSSProperties;

  return (
    <section
      ref={rootRef}
      className={cn('video-preview', className)}
      data-controls={controlsVisible ? 'visible' : 'hidden'}
      tabIndex={0}
      aria-label={`Video player for ${item.name}`}
      aria-busy={buffering}
      onClick={handleStageClick}
      onKeyDown={handleKeyDown}
      onKeyDownCapture={() => {
        keyboardModeRef.current = true;
      }}
      onFocus={() => setControlsVisible(true)}
      onPointerMove={revealControls}
      onPointerDown={revealControls}
      onPointerDownCapture={() => {
        keyboardModeRef.current = false;
        setControlsFocused(false);
      }}
    >
      <video
        ref={videoRef}
        src={url}
        poster={item.cover}
        muted={muted}
        playsInline
        preload="metadata"
        className="video-element"
        onLoadedMetadata={handleLoadedMetadata}
        onDurationChange={(event) => {
          const video = event.currentTarget;
          if (Number.isFinite(video.duration)) setDuration(video.duration);
          syncBuffered(video);
        }}
        onTimeUpdate={(event) => {
          if (!scrubbing) setCurrentTime(event.currentTarget.currentTime);
        }}
        onSeeked={(event) => setCurrentTime(event.currentTarget.currentTime)}
        onProgress={(event) => syncBuffered(event.currentTarget)}
        onPlay={() => {
          setPlaying(true);
          setEnded(false);
        }}
        onPlaying={() => {
          setPlaying(true);
          setBuffering(false);
          setEnded(false);
        }}
        onWaiting={() => setBuffering(true)}
        onCanPlay={(event) => {
          const video = event.currentTarget;
          if (!video.paused) setBuffering(false);
        }}
        onPause={() => {
          setPlaying(false);
          setBuffering(false);
        }}
        onEnded={() => {
          setPlaying(false);
          setBuffering(false);
          setEnded(true);
        }}
        onError={() => onError?.()}
        onClick={(event) => {
          event.stopPropagation();
          handleSurfaceClick();
        }}
        onDoubleClick={(event) => {
          event.preventDefault();
          toggleFullscreen();
        }}
      />

      <div className="video-center">
        {buffering ? (
          <button
            type="button"
            className="video-center-button is-loading"
            aria-label={playing ? 'Pause' : 'Play'}
            title={playing ? 'Pause' : 'Play'}
            onClick={(event) => {
              event.stopPropagation();
              rootRef.current?.focus({ preventScroll: true });
              togglePlay();
            }}
          >
            <LoaderCircle size={24} className="video-spin" aria-hidden="true" />
          </button>
        ) : !playing ? (
          <button
            type="button"
            className="video-center-button"
            aria-label={ended ? 'Replay' : 'Play'}
            title={ended ? 'Replay' : 'Play'}
            onClick={(event) => {
              event.stopPropagation();
              rootRef.current?.focus({ preventScroll: true });
              togglePlay();
            }}
          >
            <Play size={27} fill="currentColor" strokeWidth={1.5} className="video-play-icon" aria-hidden="true" />
          </button>
        ) : null}
      </div>

      {muted && (
        <button
          type="button"
          className="video-unmute"
          aria-label="Unmute video"
          title="Unmute video"
          onClick={(event) => {
            event.stopPropagation();
            toggleMute();
          }}
        >
          <VolumeX size={15} aria-hidden="true" />
          Unmute
        </button>
      )}

      <div
        className="video-controls"
        onPointerEnter={() => {
          setControlsHovered(true);
          setControlsVisible(true);
        }}
        onPointerLeave={() => setControlsHovered(false)}
        onFocusCapture={() => {
          setControlsVisible(true);
          if (keyboardModeRef.current) setControlsFocused(true);
        }}
        onBlurCapture={(event: ReactFocusEvent<HTMLDivElement>) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setControlsFocused(false);
          }
        }}
      >
        <div
          className="video-timeline"
          data-marking={showMarker ? 'true' : 'false'}
          data-scrubbing={scrubbing ? 'true' : 'false'}
          style={timelineStyle}
          onPointerMove={handleTimelinePointerMove}
          onPointerLeave={() => setTimelineHover(null)}
        >
          <div className="video-timeline-tip" aria-hidden="true">
            {formatTime((marker ?? 0) * duration)}
          </div>
          <div className="video-timeline-track" aria-hidden="true">
            <div className="video-timeline-buffered" />
            <div className="video-timeline-played" />
            <div className="video-timeline-thumb" />
          </div>
          <input
            type="range"
            min={0}
            max={1000}
            step={1}
            value={seekValue}
            disabled={duration <= 0}
            className="video-timeline-input"
            aria-label={`Seek video ${item.name}`}
            aria-valuetext={`${formatTime(currentTime)} of ${duration > 0 ? formatTime(duration) : 'unknown length'}`}
            onChange={(event) => handleSeek(Number(event.currentTarget.value))}
            onKeyDown={(event) => {
              if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') {
                event.preventDefault();
                skip(-ARROW_SKIP_SECONDS);
              } else if (event.key === 'ArrowRight' || event.key === 'ArrowUp') {
                event.preventDefault();
                skip(ARROW_SKIP_SECONDS);
              } else if (event.key === 'Home') {
                event.preventDefault();
                seekTo(0);
              } else if (event.key === 'End') {
                event.preventDefault();
                seekTo(duration);
              }
            }}
            onPointerDown={() => setScrubbing(true)}
            onPointerUp={handleTimelinePointerUp}
            onPointerCancel={handleTimelinePointerUp}
            onBlur={() => setScrubbing(false)}
          />
        </div>

        <div className="video-control-row">
          <div className="video-control-group">
            <button
              type="button"
              className="video-play-toggle"
              aria-label={playing ? 'Pause' : ended ? 'Replay' : 'Play'}
              title={playing ? 'Pause' : ended ? 'Replay' : 'Play'}
              onClick={togglePlay}
            >
              {playing ? (
                <Pause size={16} fill="currentColor" strokeWidth={1.5} aria-hidden="true" />
              ) : (
                <Play size={16} fill="currentColor" strokeWidth={1.5} className="video-play-icon" aria-hidden="true" />
              )}
            </button>
            <button
              type="button"
              className="video-skip-btn"
              aria-label={`Back ${SKIP_SECONDS} seconds`}
              title={`Back ${SKIP_SECONDS} seconds`}
              disabled={duration <= 0}
              onClick={() => skip(-SKIP_SECONDS)}
            >
              <RotateCcw size={20} aria-hidden="true" />
              <span className="video-skip-label" aria-hidden="true">
                {SKIP_SECONDS}
              </span>
            </button>
            <button
              type="button"
              className="video-skip-btn"
              aria-label={`Forward ${SKIP_SECONDS} seconds`}
              title={`Forward ${SKIP_SECONDS} seconds`}
              disabled={duration <= 0}
              onClick={() => skip(SKIP_SECONDS)}
            >
              <RotateCw size={20} aria-hidden="true" />
              <span className="video-skip-label" aria-hidden="true">
                {SKIP_SECONDS}
              </span>
            </button>
            <div className="video-volume">
              <button
                type="button"
                className="video-icon-btn"
                aria-label={effectiveVolume === 0 ? 'Unmute' : 'Mute'}
                title={effectiveVolume === 0 ? 'Unmute' : 'Mute'}
                onClick={toggleMute}
              >
                <VolumeIcon size={18} aria-hidden="true" />
              </button>
              <input
                type="range"
                min={0}
                max={1}
                step={0.01}
                value={effectiveVolume}
                className="video-volume-slider"
                style={volumeStyle}
                aria-label="Volume"
                aria-valuetext={`${Math.round(effectiveVolume * 100)}%`}
                onChange={(event) => changeVolume(Number(event.currentTarget.value))}
              />
            </div>
            <span className="video-time" aria-hidden="true">
              <span className="video-time-current">{formatTime(currentTime)}</span>
              <span className="video-time-sep"> / </span>
              <span className="video-time-total">{duration > 0 ? formatTime(duration) : '--:--'}</span>
            </span>
          </div>

          <div className="video-control-group video-control-group-end">
            <button
              type="button"
              className="video-rate-btn"
              data-active={rate !== 1 ? 'true' : 'false'}
              aria-label={`Playback speed ${rate} times`}
              title="Change playback speed"
              onClick={cycleRate}
            >
              {formatRate(rate)}
            </button>
            {pipSupported && (
              <button
                type="button"
                className={cn('video-icon-btn', 'video-pip-btn', pictureInPicture && 'is-active')}
                aria-label={pictureInPicture ? 'Exit picture in picture' : 'Picture in picture'}
                aria-pressed={pictureInPicture}
                title={pictureInPicture ? 'Exit picture in picture' : 'Picture in picture'}
                onClick={togglePictureInPicture}
              >
                <PictureInPicture2 size={18} aria-hidden="true" />
              </button>
            )}
            <button
              type="button"
              className="video-icon-btn"
              aria-label={fullscreen ? 'Exit full screen' : 'Enter full screen'}
              aria-pressed={fullscreen}
              title={fullscreen ? 'Exit full screen' : 'Full screen'}
              onClick={toggleFullscreen}
            >
              {fullscreen ? (
                <Minimize2 size={18} aria-hidden="true" />
              ) : (
                <Maximize2 size={18} aria-hidden="true" />
              )}
            </button>
          </div>
        </div>
      </div>

      <span className="sr-only" role="status" aria-live="polite">
        {buffering ? 'Buffering video' : playing ? 'Playing' : ended ? 'Playback ended' : 'Paused'}
      </span>
    </section>
  );
}

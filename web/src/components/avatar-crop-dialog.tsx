import { useEffect, useRef, useState, type PointerEvent } from 'react';
import { RotateCcw, ZoomIn, ZoomOut } from 'lucide-react';
import {
  AVATAR_MAX_ZOOM,
  avatarDimensions,
  clampAvatarCrop,
  renderAvatarCrop,
  zoomAvatarCrop,
  type AvatarCrop,
  type AvatarCropResult,
} from '@/lib/avatar';
import { Button } from './ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';

const initialCrop: AvatarCrop = { zoom: 1, offsetX: 0, offsetY: 0 };

function AvatarCropper({
  file,
  busy,
  onConfirm,
}: {
  file: File;
  busy: boolean;
  onConfirm: (image: HTMLImageElement, crop: AvatarCrop) => void;
}) {
  const [sourceUrl, setSourceUrl] = useState<string | null>(null);
  const [dimensions, setDimensions] = useState<{ width: number; height: number } | null>(null);
  const [crop, setCrop] = useState<AvatarCrop>(initialCrop);
  const [dragging, setDragging] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const imageRef = useRef<HTMLImageElement | null>(null);
  const viewportRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    size: number;
    crop: AvatarCrop;
  } | null>(null);

  useEffect(() => {
    const url = URL.createObjectURL(file);
    setSourceUrl(url);
    setDimensions(null);
    setCrop(initialCrop);
    setError(null);

    const image = new Image();
    image.onload = () => {
      if (!image.naturalWidth || !image.naturalHeight) {
        setError('Select a valid image file.');
        return;
      }
      imageRef.current = image;
      setDimensions({ width: image.naturalWidth, height: image.naturalHeight });
    };
    image.onerror = () => {
      imageRef.current = null;
      setError('Select a valid image file.');
    };
    image.src = url;

    return () => {
      image.onload = null;
      image.onerror = null;
      if (imageRef.current === image) imageRef.current = null;
      URL.revokeObjectURL(url);
    };
  }, [file]);

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || !dimensions) return;
    function onWheel(event: WheelEvent) {
      event.preventDefault();
      if (busy) return;
      const rect = viewport!.getBoundingClientRect();
      const direction = event.deltaY < 0 ? 0.12 : -0.12;
      const anchorX = (event.clientX - rect.left) / rect.width;
      const anchorY = (event.clientY - rect.top) / rect.height;
      setCrop((prev) =>
        zoomAvatarCrop(prev, dimensions!.width, dimensions!.height, prev.zoom + direction, anchorX, anchorY),
      );
    }
    viewport.addEventListener('wheel', onWheel, { passive: false });
    return () => viewport.removeEventListener('wheel', onWheel);
  }, [dimensions, busy]);

  function startDrag(event: PointerEvent<HTMLDivElement>) {
    if (!dimensions || busy) return;
    const rect = event.currentTarget.getBoundingClientRect();
    event.currentTarget.setPointerCapture(event.pointerId);
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      size: rect.width,
      crop,
    };
    setDragging(true);
  }

  function moveDrag(event: PointerEvent<HTMLDivElement>) {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId || !dimensions) return;
    const deltaX = (event.clientX - drag.startX) / drag.size;
    const deltaY = (event.clientY - drag.startY) / drag.size;
    setCrop(
      clampAvatarCrop(
        {
          zoom: drag.crop.zoom,
          offsetX: drag.crop.offsetX + deltaX,
          offsetY: drag.crop.offsetY + deltaY,
        },
        dimensions.width,
        dimensions.height,
      ),
    );
  }

  function endDrag(event: PointerEvent<HTMLDivElement>) {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    dragRef.current = null;
    setDragging(false);
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  }

  function changeZoom(nextZoom: number) {
    if (!dimensions) return;
    setCrop((prev) => zoomAvatarCrop(prev, dimensions.width, dimensions.height, nextZoom));
  }

  const display = dimensions ? avatarDimensions(dimensions.width, dimensions.height, crop.zoom) : null;

  return (
    <div className="grid min-w-0 gap-4">
      <div className="flex justify-center">
        <div
          ref={viewportRef}
          role="application"
          aria-label="Crop area. Drag to reposition, scroll or use the zoom slider to zoom."
          className="relative aspect-square w-full max-w-[320px] touch-none overflow-hidden rounded-xl border bg-muted select-none"
          style={{ cursor: !dimensions || busy ? 'default' : dragging ? 'grabbing' : 'grab' }}
          onPointerDown={startDrag}
          onPointerMove={moveDrag}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
        >
          {sourceUrl && display && (
            <img
              src={sourceUrl}
              alt=""
              draggable={false}
              className="pointer-events-none absolute max-w-none select-none"
              style={{
                left: `${(0.5 + crop.offsetX - display.width / 2) * 100}%`,
                top: `${(0.5 + crop.offsetY - display.height / 2) * 100}%`,
                width: `${display.width * 100}%`,
                height: `${display.height * 100}%`,
              }}
            />
          )}
          {!dimensions && !error && (
            <span className="absolute inset-0 flex items-center justify-center text-[13px] text-muted-foreground">
              Loading image…
            </span>
          )}
          <div className="pointer-events-none absolute inset-0 ring-1 ring-black/10 ring-inset">
            <span className="absolute inset-y-0 left-1/3 w-px bg-white/35" />
            <span className="absolute inset-y-0 left-2/3 w-px bg-white/35" />
            <span className="absolute inset-x-0 top-1/3 h-px bg-white/35" />
            <span className="absolute inset-x-0 top-2/3 h-px bg-white/35" />
          </div>
        </div>
      </div>

      <div className="flex items-center gap-2.5">
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          aria-label="Zoom out"
          disabled={!dimensions || busy || crop.zoom <= 1}
          onClick={() => changeZoom(crop.zoom - 0.25)}
        >
          <ZoomOut />
        </Button>
        <input
          type="range"
          aria-label="Zoom"
          className="w-full min-w-0 accent-primary"
          min={1}
          max={AVATAR_MAX_ZOOM}
          step={0.01}
          value={crop.zoom}
          disabled={!dimensions || busy}
          onChange={(event) => changeZoom(Number(event.target.value))}
        />
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          aria-label="Zoom in"
          disabled={!dimensions || busy || crop.zoom >= AVATAR_MAX_ZOOM}
          onClick={() => changeZoom(crop.zoom + 0.25)}
        >
          <ZoomIn />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label="Reset crop"
          disabled={!dimensions || busy || (crop.zoom === 1 && !crop.offsetX && !crop.offsetY)}
          onClick={() => setCrop(initialCrop)}
        >
          <RotateCcw />
        </Button>
      </div>

      {error && (
        <p
          role="alert"
          className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
        >
          {error}
        </p>
      )}

      <DialogFooter className="mt-1 flex-row justify-end gap-2">
        <DialogClose asChild>
          <Button type="button" variant="outline" disabled={busy}>
            Cancel
          </Button>
        </DialogClose>
        <Button
          type="button"
          disabled={!dimensions || busy}
          onClick={() => {
            if (imageRef.current) onConfirm(imageRef.current, crop);
          }}
        >
          {busy ? 'Cropping…' : 'Use photo'}
        </Button>
      </DialogFooter>
    </div>
  );
}

export function AvatarCropDialog({
  file,
  onOpenChange,
  onConfirm,
}: {
  file: File | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (result: AvatarCropResult) => void | Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function crop(image: HTMLImageElement, cropState: AvatarCrop) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const result = await renderAvatarCrop(image, cropState);
      await onConfirm(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not crop the image.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={Boolean(file)}
      onOpenChange={(open) => {
        if (busy) return;
        setError(null);
        onOpenChange(open);
      }}
    >
      <DialogContent className="sm:max-w-[440px]" showCloseButton={!busy} aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>Crop profile photo</DialogTitle>
        </DialogHeader>
        {file && <AvatarCropper file={file} busy={busy} onConfirm={(image, state) => void crop(image, state)} />}
        {error && (
          <p
            role="alert"
            className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
          >
            {error}
          </p>
        )}
      </DialogContent>
    </Dialog>
  );
}

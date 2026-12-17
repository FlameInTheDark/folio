export const AVATAR_SIZE = 512;
export const AVATAR_MAX_BYTES = 256 * 1024;
export const AVATAR_MIME = 'image/webp';
export const AVATAR_ACCEPT = 'image/png,image/jpeg,image/webp';
export const AVATAR_MAX_ZOOM = 5;

const supportedTypes = AVATAR_ACCEPT.split(',');

export interface AvatarCrop {
  /** Zoom multiplier, 1 = image covers the square crop area. */
  zoom: number;
  /** Image center offset from viewport center, in viewport-width units. */
  offsetX: number;
  offsetY: number;
}

export interface AvatarCropResult {
  /** WebP data URL suitable for an <img src>. */
  dataUrl: string;
  /** Raw base64 payload (without the data: prefix) for an upload route. */
  base64: string;
  mimeType: typeof AVATAR_MIME;
  width: number;
  height: number;
  bytes: number;
}

function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

/** Converts a backend avatar value (raw WebP base64, URL, or data URL) to an <img> source. */
export function avatarImageSrc(avatar?: string | null): string | undefined {
  const value = avatar?.trim();
  if (!value) return undefined;
  if (/^(?:data:|https?:|blob:|\/)/i.test(value)) return value;
  return `data:${AVATAR_MIME};base64,${value}`;
}

export function avatarFileFromResult(result: AvatarCropResult): File {
  const binary = atob(result.base64);
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new File([bytes], 'avatar.webp', { type: result.mimeType });
}

export function validateAvatarFile(file: File): string | null {
  if (!supportedTypes.includes(file.type)) {
    return 'Choose a PNG, JPEG, or WebP image.';
  }
  if (file.size > AVATAR_MAX_BYTES) {
    return 'That image is larger than 256 KB. Choose a smaller file.';
  }
  return null;
}

export function avatarDimensions(imageWidth: number, imageHeight: number, zoom: number) {
  const shortest = Math.min(imageWidth, imageHeight);
  return {
    width: (imageWidth / shortest) * zoom,
    height: (imageHeight / shortest) * zoom,
  };
}

export function clampAvatarCrop(crop: AvatarCrop, imageWidth: number, imageHeight: number): AvatarCrop {
  const zoom = clamp(crop.zoom, 1, AVATAR_MAX_ZOOM);
  const dimensions = avatarDimensions(imageWidth, imageHeight, zoom);
  const maxX = Math.max(0, (dimensions.width - 1) / 2);
  const maxY = Math.max(0, (dimensions.height - 1) / 2);
  return {
    zoom,
    offsetX: clamp(crop.offsetX, -maxX, maxX),
    offsetY: clamp(crop.offsetY, -maxY, maxY),
  };
}

export function zoomAvatarCrop(
  crop: AvatarCrop,
  imageWidth: number,
  imageHeight: number,
  nextZoom: number,
  anchorX = 0.5,
  anchorY = 0.5,
): AvatarCrop {
  const zoom = clamp(nextZoom, 1, AVATAR_MAX_ZOOM);
  // Keep the source pixel under the anchor fixed while zooming.
  const sourceX = (anchorX - 0.5 - crop.offsetX) / crop.zoom;
  const sourceY = (anchorY - 0.5 - crop.offsetY) / crop.zoom;
  return clampAvatarCrop(
    {
      zoom,
      offsetX: anchorX - 0.5 - sourceX * zoom,
      offsetY: anchorY - 0.5 - sourceY * zoom,
    },
    imageWidth,
    imageHeight,
  );
}

function canvasToBlob(canvas: HTMLCanvasElement, quality: number) {
  return new Promise<Blob | null>((resolve) => {
    canvas.toBlob(resolve, AVATAR_MIME, quality);
  });
}

function blobToDataUrl(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error('Could not encode the cropped image.'));
    reader.readAsDataURL(blob);
  });
}

export async function renderAvatarCrop(
  image: HTMLImageElement,
  crop: AvatarCrop,
): Promise<AvatarCropResult> {
  const imageWidth = image.naturalWidth || image.width;
  const imageHeight = image.naturalHeight || image.height;
  if (!imageWidth || !imageHeight) throw new Error('Select a valid image file.');

  const safeCrop = clampAvatarCrop(crop, imageWidth, imageHeight);
  const dimensions = avatarDimensions(imageWidth, imageHeight, safeCrop.zoom);
  const left = 0.5 + safeCrop.offsetX - dimensions.width / 2;
  const top = 0.5 + safeCrop.offsetY - dimensions.height / 2;

  const sourceWidth = Math.min(imageWidth, imageWidth / dimensions.width);
  const sourceHeight = Math.min(imageHeight, imageHeight / dimensions.height);
  const sourceX = clamp((-left / dimensions.width) * imageWidth, 0, imageWidth - sourceWidth);
  const sourceY = clamp((-top / dimensions.height) * imageHeight, 0, imageHeight - sourceHeight);

  const canvas = document.createElement('canvas');
  canvas.width = AVATAR_SIZE;
  canvas.height = AVATAR_SIZE;
  const context = canvas.getContext('2d');
  if (!context) throw new Error('Could not prepare the image for cropping.');
  context.imageSmoothingEnabled = true;
  context.imageSmoothingQuality = 'high';
  context.drawImage(
    image,
    sourceX,
    sourceY,
    sourceWidth,
    sourceHeight,
    0,
    0,
    AVATAR_SIZE,
    AVATAR_SIZE,
  );

  for (const quality of [0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3, 0.2, 0.1]) {
    const blob = await canvasToBlob(canvas, quality);
    if (!blob) throw new Error('Could not encode the cropped image.');
    if (blob.type !== AVATAR_MIME) throw new Error('This browser cannot export WebP images.');
    if (blob.size <= AVATAR_MAX_BYTES) {
      const dataUrl = await blobToDataUrl(blob);
      return {
        dataUrl,
        base64: dataUrl.slice(dataUrl.indexOf(',') + 1),
        mimeType: AVATAR_MIME,
        width: AVATAR_SIZE,
        height: AVATAR_SIZE,
        bytes: blob.size,
      };
    }
  }

  throw new Error('The cropped image is larger than 256 KB. Try a different image.');
}

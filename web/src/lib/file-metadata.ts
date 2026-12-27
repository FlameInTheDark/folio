import type { FileMetadataResponse } from './api/models/file-metadata-response';

export type MetadataStatus = 'none' | 'pending' | 'processing' | 'ready' | 'failed' | 'unsupported';

export interface MetadataCommon {
  format?: string;
  detected_mime?: string;
  mime_type_match?: boolean;
}

export interface MetadataICCProfile {
  description?: string;
  version?: string;
  class?: string;
  color_space?: string;
  size_bytes?: number;
}

export interface MetadataAnimation {
  frame_count?: number;
  duration_seconds?: number;
  loop_count?: number;
}

export interface MetadataCamera {
  make?: string;
  model?: string;
  serial_number?: string;
  owner_name?: string;
  software?: string;
  firmware?: string;
}

export interface MetadataLens {
  make?: string;
  model?: string;
  serial_number?: string;
  specification?: string;
  min_focal_length_mm?: number;
  max_focal_length_mm?: number;
  max_aperture?: number;
}

export interface MetadataExposure {
  exposure_time_seconds?: number;
  exposure_time?: string;
  f_number?: number;
  iso?: number;
  exposure_program?: string;
  exposure_mode?: string;
  exposure_bias?: number;
  metering_mode?: string;
  flash?: string;
  white_balance?: string;
  light_source?: string;
  focus_mode?: string;
  focus_distance_m?: number;
  digital_zoom?: number;
  focal_length_mm?: number;
  focal_length_35mm_mm?: number;
  max_aperture_value?: number;
}

export interface MetadataCaptureDates {
  captured_at?: string;
  created_at?: string;
  modified_at?: string;
  digitized_at?: string;
  offset_time?: string;
  offset_time_original?: string;
  offset_time_digitized?: string;
}

export interface MetadataGPS {
  latitude?: number;
  longitude?: number;
  altitude_m?: number;
  direction?: number;
  speed?: number;
  speed_ref?: string;
  accuracy_m?: number;
  timestamp?: string;
  map_datum?: string;
}

export interface MetadataLocation {
  city?: string;
  state?: string;
  country?: string;
  country_code?: string;
  sublocation?: string;
  location?: string;
}

export interface MetadataDescription {
  title?: string;
  headline?: string;
  description?: string;
  caption?: string;
  keywords?: string[];
  creator?: string;
  credit?: string;
  source?: string;
  copyright?: string;
  usage_terms?: string;
  rating?: number;
  label?: string;
  instructions?: string;
  job_id?: string;
  document_id?: string;
}

export interface MetadataImage {
  format?: string;
  width?: number;
  height?: number;
  megapixels?: number;
  aspect_ratio?: string;
  orientation?: string;
  orientation_value?: number;
  color_space?: string;
  bit_depth?: number;
  channels?: number;
  has_alpha?: boolean;
  dpi_x?: number;
  dpi_y?: number;
  print_width_in?: number;
  print_height_in?: number;
  compression?: string;
  icc_profile?: MetadataICCProfile;
  animation?: MetadataAnimation;
  camera?: MetadataCamera;
  lens?: MetadataLens;
  exposure?: MetadataExposure;
  dates?: MetadataCaptureDates;
  gps?: MetadataGPS;
  location?: MetadataLocation;
  description?: MetadataDescription;
}

export interface MetadataMediaTags {
  title?: string;
  artist?: string;
  album?: string;
  album_artist?: string;
  composer?: string;
  lyricist?: string;
  genre?: string;
  date?: string;
  track?: string;
  disc?: string;
  comment?: string;
  lyrics?: string;
  bpm?: string;
  isrc?: string;
  copyright?: string;
  publisher?: string;
  encoder?: string;
  location?: string;
  description?: string;
  extra?: Record<string, string>;
}

export interface MetadataVideoStream {
  index?: number;
  codec?: string;
  codec_long_name?: string;
  profile?: string;
  level?: number;
  codec_tag?: string;
  width?: number;
  height?: number;
  coded_width?: number;
  coded_height?: number;
  sample_aspect_ratio?: string;
  display_aspect_ratio?: string;
  pixel_format?: string;
  bit_depth?: number;
  frame_rate?: string;
  average_frame_rate?: string;
  frame_count?: number;
  duration_seconds?: number;
  bit_rate?: number;
  rotation?: number;
  field_order?: string;
  color_range?: string;
  color_space?: string;
  color_transfer?: string;
  color_primaries?: string;
  chroma_location?: string;
  hdr_format?: string;
  mastering_display?: string;
  max_content_light?: number;
  max_average_light?: number;
  language?: string;
  title?: string;
  default?: boolean;
  forced?: boolean;
  attached_picture?: boolean;
}

export interface MetadataAudioStream {
  index?: number;
  codec?: string;
  codec_long_name?: string;
  profile?: string;
  codec_tag?: string;
  sample_rate?: number;
  channels?: number;
  channel_layout?: string;
  sample_format?: string;
  bit_depth?: number;
  bit_rate?: number;
  duration_seconds?: number;
  language?: string;
  title?: string;
  default?: boolean;
  forced?: boolean;
  attached_picture?: boolean;
}

export interface MetadataSubtitleStream {
  index?: number;
  codec?: string;
  language?: string;
  title?: string;
  default?: boolean;
  forced?: boolean;
}

export interface MetadataChapter {
  index?: number;
  start_seconds?: number;
  end_seconds?: number;
  title?: string;
}

export interface MetadataVideo {
  format?: string;
  format_long_name?: string;
  duration_seconds?: number;
  bit_rate?: number;
  size_bytes?: number;
  created_at?: string;
  container_tags?: MetadataMediaTags;
  streams?: MetadataVideoStream[];
  audio_streams?: MetadataAudioStream[];
  subtitle_streams?: MetadataSubtitleStream[];
  chapters?: MetadataChapter[];
}

export interface MetadataCoverArt {
  format?: string;
  mime?: string;
  width?: number;
  height?: number;
  size_bytes?: number;
}

export interface MetadataAudio {
  format?: string;
  format_long_name?: string;
  duration_seconds?: number;
  bit_rate?: number;
  size_bytes?: number;
  codec?: string;
  codec_long_name?: string;
  profile?: string;
  sample_rate?: number;
  channels?: number;
  channel_layout?: string;
  sample_format?: string;
  bit_depth?: number;
  streams?: MetadataAudioStream[];
  tags?: MetadataMediaTags;
  cover_art?: MetadataCoverArt;
  chapters?: MetadataChapter[];
}

export interface MetadataPDFFont {
  name?: string;
  type?: string;
  encoding?: string;
  embedded?: boolean;
  subset?: boolean;
  unicode?: boolean;
}

export interface MetadataPDF {
  version?: string;
  page_count?: number;
  page_size?: string;
  page_width_pts?: number;
  page_height_pts?: number;
  page_rotation?: number;
  encrypted?: boolean;
  encryption_details?: string;
  optimized?: boolean;
  linearized?: boolean;
  tagged?: boolean;
  has_forms?: boolean;
  has_javascript?: boolean;
  user_properties?: boolean;
  suspects?: boolean;
  file_size_bytes?: number;
  title?: string;
  subject?: string;
  keywords?: string;
  author?: string;
  creator?: string;
  producer?: string;
  creation_date?: string;
  mod_date?: string;
  font_count?: number;
  embedded_font_count?: number;
  subset_font_count?: number;
  unicode_font_count?: number;
  missing_font_count?: number;
  fonts?: MetadataPDFFont[];
  image_count?: number;
  error?: string;
}

export interface MetadataOffice {
  format?: string;
  title?: string;
  subject?: string;
  creator?: string;
  last_modified_by?: string;
  keywords?: string;
  category?: string;
  description?: string;
  revision?: string;
  content_status?: string;
  language?: string;
  version?: string;
  created_at?: string;
  modified_at?: string;
  last_printed_at?: string;
  application?: string;
  app_version?: string;
  company?: string;
  manager?: string;
  template?: string;
  total_time_minutes?: number;
  pages?: number;
  words?: number;
  characters?: number;
  characters_with_spaces?: number;
  lines?: number;
  paragraphs?: number;
  slides?: number;
  hidden_slides?: number;
  notes?: number;
  worksheets?: string[];
  tables?: number;
  images?: number;
  objects?: number;
  custom?: Record<string, string>;
  error?: string;
}

export interface MetadataArchive {
  format?: string;
  file_count?: number;
  folder_count?: number;
  uncompressed_bytes?: number;
  compressed_bytes?: number;
  compression_ratio?: number;
  truncated?: boolean;
  error?: string;
}

export interface MetadataJSON {
  valid?: boolean;
  root_type?: string;
  top_level_keys?: number;
  top_level_items?: number;
}

export interface MetadataDelimited {
  delimiter?: string;
  row_count?: number;
  column_count?: number;
  header?: string[];
  truncated?: boolean;
  parse_error?: string;
}

export interface MetadataSVG {
  width?: string;
  height?: string;
  view_box?: string;
  element_count?: number;
  has_script?: boolean;
  title?: string;
  description?: string;
}

export interface MetadataText {
  encoding?: string;
  has_bom?: boolean;
  line_count?: number;
  word_count?: number;
  character_count?: number;
  non_empty_lines?: number;
  max_line_length?: number;
  analyzed_bytes?: number;
  truncated?: boolean;
  json?: MetadataJSON;
  delimited?: MetadataDelimited;
  svg?: MetadataSVG;
}

export interface FileMetadataDocument {
  schema_version?: number;
  kind?: string;
  common?: MetadataCommon;
  image?: MetadataImage;
  video?: MetadataVideo;
  audio?: MetadataAudio;
  pdf?: MetadataPDF;
  office?: MetadataOffice;
  archive?: MetadataArchive;
  text?: MetadataText;
  tags?: Record<string, Record<string, unknown>>;
  notes?: string[];
}

export type FileMetadataData = Omit<FileMetadataResponse, 'metadata'> & {
  metadata?: FileMetadataDocument;
};

export const kindLabels: Record<string, string> = {
  image: 'Image',
  video: 'Video',
  audio: 'Audio',
  pdf: 'PDF document',
  document: 'Document',
  spreadsheet: 'Spreadsheet',
  presentation: 'Presentation',
  archive: 'Archive',
  text: 'Text',
  svg: 'SVG image',
  other: 'File',
};

export const statusLabels: Record<string, string> = {
  none: 'Not analyzed',
  pending: 'Analyzing...',
  processing: 'Analyzing...',
  ready: 'Ready',
  failed: 'Failed',
  unsupported: 'Unsupported',
};

export function isWorkingStatus(status?: string) {
  return status === 'pending' || status === 'processing';
}

export function hasMetadataDocument(data?: FileMetadataData | null): data is FileMetadataData & { metadata: FileMetadataDocument } {
  const metadata = data?.metadata;
  return Boolean(metadata && typeof metadata === 'object' && Object.keys(metadata).length > 0);
}

export function formatDuration(seconds?: number): string {
  if (!seconds || seconds <= 0) return '';
  const total = Math.floor(seconds);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  const fraction = seconds - total;
  const secText = fraction >= 0.05 && total < 60 ? secs + fraction.toFixed(1).slice(1) : String(secs).padStart(2, '0');
  if (hours > 0) return `${hours}:${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  return `${minutes}:${secText}`;
}

export function formatBitrate(bps?: number): string {
  if (!bps || bps <= 0) return '';
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(2)} Mbps`;
  if (bps >= 1_000) return `${Math.round(bps / 1000)} kbps`;
  return `${bps} bps`;
}

export function formatSampleRate(hz?: number): string {
  if (!hz || hz <= 0) return '';
  if (hz % 1000 === 0) return `${hz / 1000} kHz`;
  return `${(hz / 1000).toFixed(1)} kHz`;
}

export function formatChannels(channels?: number, layout?: string): string {
  if (layout) return channels ? `${channels} (${layout})` : layout;
  if (!channels) return '';
  if (channels === 1) return '1 (mono)';
  if (channels === 2) return '2 (stereo)';
  return `${channels} channels`;
}

export function formatPercent(ratio?: number): string {
  if (ratio === undefined || ratio === null || !Number.isFinite(ratio)) return '';
  return `${Math.round(ratio * 1000) / 10}%`;
}

export function formatCoordinate(value?: number): string {
  if (value === undefined || value === null) return '';
  return `${value.toFixed(6)}°`;
}

export function formatDateTime(value?: string, timeZone?: string): string {
  if (!value) return '';
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString('en-US', {
    timeZone: timeZone || undefined,
    dateStyle: 'medium',
    timeStyle: 'medium',
  });
}

export function formatTagValue(value: unknown): string {
  if (value === null) return 'null';
  if (value === undefined) return '';
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

export function sortedTagGroups(tags?: Record<string, Record<string, unknown>>) {
  if (!tags) return [];
  return Object.entries(tags)
    .filter(([, values]) => values && Object.keys(values).length > 0)
    .sort(([left], [right]) => left.localeCompare(right));
}

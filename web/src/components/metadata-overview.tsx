import {
  formatBitrate,
  formatChannels,
  formatCoordinate,
  formatDateTime,
  formatDuration,
  formatSampleRate,
  type FileMetadataDocument,
  type MetadataAudio,
  type MetadataAudioStream,
  type MetadataImage,
  type MetadataMediaTags,
  type MetadataOffice,
  type MetadataPDF,
  type MetadataText,
  type MetadataVideo,
  type MetadataVideoStream,
} from '@/lib/file-metadata';
import { humanSize } from '@/lib/files';
import { InfoCard, SectionError, joinParts, row, type RowInput } from './metadata-parts';

function frameRate(value?: string): string {
  if (!value) return '';
  const [num, den] = value.split('/').map(Number);
  if (!Number.isFinite(num) || !Number.isFinite(den) || den === 0) return value;
  const fps = num / den;
  if (!Number.isFinite(fps) || fps <= 0) return value;
  return `${Number(fps.toFixed(3))} fps`;
}

function compressionRatioLabel(ratio?: number): string | undefined {
  if (ratio === undefined || ratio === null || !Number.isFinite(ratio)) return undefined;
  if (ratio <= 1) {
    const percent = Math.round(ratio * 100);
    return `${percent}% of original size (${100 - percent}% smaller)`;
  }
  return `${ratio.toFixed(2)}× uncompressed size`;
}

function mediaTagRows(tags?: MetadataMediaTags): RowInput[] {
  if (!tags) return [];
  const rows: RowInput[] = [
    row('Title', tags.title),
    row('Artist', tags.artist),
    row('Album', tags.album),
    row('Album artist', tags.album_artist),
    row('Composer', tags.composer),
    row('Lyricist', tags.lyricist),
    row('Genre', tags.genre),
    row('Date', tags.date),
    row('Track', tags.track),
    row('Disc', tags.disc),
    row('BPM', tags.bpm),
    row('ISRC', tags.isrc),
    row('Publisher', tags.publisher),
    row('Copyright', tags.copyright),
    row('Encoded by', tags.encoder),
    row('Location', tags.location),
    row('Description', tags.description, { wide: true }),
    row('Comment', tags.comment, { wide: true }),
    row('Lyrics', tags.lyrics, { wide: true }),
  ];
  if (tags.extra) {
    for (const [key, value] of Object.entries(tags.extra).sort(([a], [b]) => a.localeCompare(b))) {
      rows.push(row(key, value, { wide: value.length > 120 }));
    }
  }
  return rows;
}

function ImageSections({ image }: { image: MetadataImage }) {
  const icc = image.icc_profile;
  const iccText = icc
    ? joinParts([
        icc.description,
        icc.color_space,
        icc.version ? `v${icc.version}` : undefined,
        icc.class,
        icc.size_bytes ? humanSize(icc.size_bytes) : undefined,
      ])
    : '';
  const dimensions = image.width && image.height ? `${image.width} × ${image.height}` : undefined;
  const dpi =
    image.dpi_x || image.dpi_y
      ? image.dpi_x && image.dpi_y && image.dpi_x !== image.dpi_y
        ? `${image.dpi_x} × ${image.dpi_y} DPI`
        : `${image.dpi_x ?? image.dpi_y} DPI`
      : '';
  const printSize =
    image.print_width_in && image.print_height_in
      ? `${image.print_width_in} × ${image.print_height_in} in`
      : '';
  const orientation = joinParts(
    [image.orientation, image.orientation_value ? `(${image.orientation_value})` : undefined],
    ' ',
  );

  const camera = image.camera;
  const cameraRows: RowInput[] = camera
    ? [
        row('Make', camera.make),
        row('Model', camera.model),
        row('Serial number', camera.serial_number, { mono: true }),
        row('Owner', camera.owner_name),
        row('Software', camera.software),
        row('Firmware', camera.firmware),
      ]
    : [];

  const lens = image.lens;
  const lensRange =
    lens?.min_focal_length_mm || lens?.max_focal_length_mm
      ? lens.min_focal_length_mm && lens.max_focal_length_mm && lens.min_focal_length_mm !== lens.max_focal_length_mm
        ? `${lens.min_focal_length_mm}–${lens.max_focal_length_mm} mm`
        : `${lens?.max_focal_length_mm ?? lens?.min_focal_length_mm} mm`
      : '';
  const lensRows: RowInput[] = lens
    ? [
        row('Make', lens.make),
        row('Model', lens.model),
        row('Serial number', lens.serial_number, { mono: true }),
        row('Specification', lens.specification),
        row('Focal range', lensRange),
        row('Max aperture', lens.max_aperture ? `f/${lens.max_aperture}` : undefined),
      ]
    : [];

  const exposure = image.exposure;
  const exposureRows: RowInput[] = exposure
    ? [
        row('Exposure time', exposure.exposure_time),
        row('F-number', exposure.f_number ? `f/${exposure.f_number}` : undefined),
        row('ISO', exposure.iso),
        row('Exposure program', exposure.exposure_program),
        row('Exposure mode', exposure.exposure_mode),
        row(
          'Exposure bias',
          exposure.exposure_bias !== undefined
            ? `${exposure.exposure_bias > 0 ? '+' : ''}${exposure.exposure_bias} EV`
            : undefined,
        ),
        row('Metering mode', exposure.metering_mode),
        row('Flash', exposure.flash),
        row('White balance', exposure.white_balance),
        row('Light source', exposure.light_source),
        row('Focus mode', exposure.focus_mode),
        row('Focus distance', exposure.focus_distance_m ? `${exposure.focus_distance_m} m` : undefined),
        row('Digital zoom', exposure.digital_zoom ? `${exposure.digital_zoom}×` : undefined),
        row('Focal length', exposure.focal_length_mm ? `${exposure.focal_length_mm} mm` : undefined),
        row('35mm equivalent', exposure.focal_length_35mm_mm ? `${exposure.focal_length_35mm_mm} mm` : undefined),
        row('Max aperture value', exposure.max_aperture_value ? `f/${exposure.max_aperture_value}` : undefined),
      ]
    : [];

  const dates = image.dates;
  const gps = image.gps;
  const location = image.location;
  const dateRows: RowInput[] = dates
    ? [
        row('Captured at', dates.captured_at),
        row('Created at', dates.created_at),
        row('Modified at', dates.modified_at),
        row('Digitized at', dates.digitized_at),
        row('Offset time', dates.offset_time),
        row('Original offset', dates.offset_time_original),
        row('Digitized offset', dates.offset_time_digitized),
      ]
    : [];
  const gpsRows: RowInput[] = gps
    ? [
        row(
          'Coordinates',
          gps.latitude !== undefined || gps.longitude !== undefined
            ? joinParts(
                [
                  gps.latitude !== undefined ? formatCoordinate(gps.latitude) : undefined,
                  gps.longitude !== undefined ? formatCoordinate(gps.longitude) : undefined,
                ],
                ', ',
              )
            : undefined,
          {
            copy:
              gps.latitude !== undefined && gps.longitude !== undefined
                ? `${gps.latitude}, ${gps.longitude}`
                : undefined,
          },
        ),
        row('Altitude', gps.altitude_m !== undefined ? `${gps.altitude_m} m` : undefined),
        row('Direction', gps.direction !== undefined ? `${gps.direction}°` : undefined),
        row(
          'Speed',
          gps.speed !== undefined ? `${gps.speed}${gps.speed_ref ? ` ${gps.speed_ref}` : ''}` : undefined,
        ),
        row('Accuracy', gps.accuracy_m !== undefined ? `±${gps.accuracy_m} m` : undefined),
        row('GPS timestamp', gps.timestamp),
        row('Map datum', gps.map_datum),
      ]
    : [];
  const locationRows: RowInput[] = location
    ? [
        row('Location', location.location),
        row('Sublocation', location.sublocation),
        row('City', location.city),
        row('State / province', location.state),
        row('Country', location.country),
        row('Country code', location.country_code),
      ]
    : [];

  const description = image.description;
  const descriptionRows: RowInput[] = description
    ? [
        row('Title', description.title),
        row('Headline', description.headline),
        row('Description', description.description, { wide: true }),
        row('Caption', description.caption, { wide: true }),
        row('Keywords', description.keywords?.length ? description.keywords.join(', ') : undefined, {
          wide: true,
          copy: description.keywords?.join(', '),
        }),
        row('Creator', description.creator),
        row('Credit', description.credit),
        row('Source', description.source),
        row('Copyright', description.copyright),
        row('Usage terms', description.usage_terms),
        row(
          'Rating',
          description.rating !== undefined
            ? description.rating <= 5
              ? `${description.rating} / 5`
              : `${description.rating}`
            : undefined,
        ),
        row('Label', description.label),
        row('Instructions', description.instructions, { wide: true }),
        row('Job ID', description.job_id, { mono: true }),
        row('Document ID', description.document_id, { mono: true }),
      ]
    : [];

  const animation = image.animation;
  const animationRows: RowInput[] = animation
    ? [
        row('Frames', animation.frame_count),
        row(
          'Duration',
          animation.duration_seconds ? formatDuration(animation.duration_seconds) : undefined,
        ),
        row('Loop count', animation.loop_count !== undefined ? (animation.loop_count === 0 ? 'Infinite' : animation.loop_count) : undefined),
      ]
    : [];

  return (
    <>
      <InfoCard
        title="Image"
        rows={[
          row('Format', image.format),
          row('Dimensions', dimensions),
          row('Megapixels', image.megapixels ? `${image.megapixels} MP` : undefined),
          row('Aspect ratio', image.aspect_ratio),
          row('Orientation', orientation),
          row('Color space', image.color_space),
          row('Bit depth', image.bit_depth ? `${image.bit_depth}-bit` : undefined),
          row('Channels', image.channels),
          row('Alpha channel', image.has_alpha !== undefined ? image.has_alpha : undefined),
          row('Resolution', dpi),
          row('Print size', printSize),
          row('Compression', image.compression),
          row('ICC profile', iccText),
        ]}
      />
      <InfoCard title="Animation" rows={animationRows} />
      <InfoCard title="Camera" rows={cameraRows} />
      <InfoCard title="Lens" rows={lensRows} />
      <InfoCard title="Exposure" rows={exposureRows} />
      <InfoCard title="Dates" rows={dateRows} />
      <InfoCard title="GPS location" rows={gpsRows} />
      <InfoCard title="Location" rows={locationRows} />
      <InfoCard title="Description & rights" rows={descriptionRows} />
    </>
  );
}

function MediaStreamFlags(stream: { default?: boolean; forced?: boolean }): string {
  return joinParts([stream.default ? 'Default' : undefined, stream.forced ? 'Forced' : undefined]);
}

function VideoStreamCard({ stream, index }: { stream: MetadataVideoStream; index: number }) {
  const dimensions = stream.width && stream.height ? `${stream.width} × ${stream.height}` : '';
  const subtitle = joinParts([
    stream.codec?.toUpperCase(),
    dimensions,
    frameRate(stream.frame_rate || stream.average_frame_rate),
  ]);
  return (
    <InfoCard
      title={`Video stream #${stream.index ?? index}`}
      subtitle={subtitle}
      rows={[
        row('Codec', stream.codec),
        row('Codec long name', stream.codec_long_name),
        row('Profile', stream.profile),
        row('Level', stream.level, { mono: true }),
        row('Codec tag', stream.codec_tag, { mono: true }),
        row('Dimensions', dimensions),
        row(
          'Coded dimensions',
          stream.coded_width && stream.coded_height ? `${stream.coded_width} × ${stream.coded_height}` : undefined,
        ),
        row('Sample aspect ratio', stream.sample_aspect_ratio),
        row('Display aspect ratio', stream.display_aspect_ratio),
        row('Pixel format', stream.pixel_format, { mono: true }),
        row('Bit depth', stream.bit_depth ? `${stream.bit_depth}-bit` : undefined),
        row('Frame rate', frameRate(stream.frame_rate)),
        row('Average frame rate', frameRate(stream.average_frame_rate)),
        row('Frame count', stream.frame_count),
        row('Duration', stream.duration_seconds ? formatDuration(stream.duration_seconds) : undefined),
        row('Bitrate', formatBitrate(stream.bit_rate)),
        row('Rotation', stream.rotation ? `${stream.rotation}°` : undefined),
        row('Field order', stream.field_order),
        row('Color range', stream.color_range),
        row('Color space', stream.color_space),
        row('Color primaries', stream.color_primaries),
        row('Color transfer', stream.color_transfer),
        row('Chroma location', stream.chroma_location),
        row('HDR format', stream.hdr_format),
        row('Mastering display', stream.mastering_display, { wide: true, mono: true }),
        row('Max content light', stream.max_content_light),
        row('Max average light', stream.max_average_light),
        row('Language', stream.language),
        row('Title', stream.title),
        row('Flags', MediaStreamFlags(stream)),
      ]}
    />
  );
}

function AudioStreamCard({ stream, index }: { stream: MetadataAudioStream; index: number }) {
  const subtitle = joinParts([
    stream.codec?.toUpperCase(),
    formatSampleRate(stream.sample_rate),
    formatChannels(stream.channels, stream.channel_layout),
  ]);
  return (
    <InfoCard
      title={`Audio stream #${stream.index ?? index}`}
      subtitle={subtitle}
      rows={[
        row('Codec', stream.codec),
        row('Codec long name', stream.codec_long_name),
        row('Profile', stream.profile),
        row('Codec tag', stream.codec_tag, { mono: true }),
        row('Sample rate', formatSampleRate(stream.sample_rate)),
        row('Channels', formatChannels(stream.channels, stream.channel_layout)),
        row('Channel layout', stream.channel_layout),
        row('Sample format', stream.sample_format, { mono: true }),
        row('Bit depth', stream.bit_depth ? `${stream.bit_depth}-bit` : undefined),
        row('Bitrate', formatBitrate(stream.bit_rate)),
        row('Duration', stream.duration_seconds ? formatDuration(stream.duration_seconds) : undefined),
        row('Language', stream.language),
        row('Title', stream.title),
        row('Flags', MediaStreamFlags(stream)),
      ]}
    />
  );
}

function ChapterRows(chapters: { index?: number; start_seconds?: number; end_seconds?: number; title?: string }[]): RowInput[] {
  return chapters.map((chapter, index) => {
    const range = joinParts(
      [
        chapter.start_seconds !== undefined ? formatDuration(chapter.start_seconds) || '0:00' : undefined,
        chapter.end_seconds !== undefined ? formatDuration(chapter.end_seconds) || '0:00' : undefined,
      ],
      ' – ',
    );
    return row(
      `Chapter ${chapter.index ?? index}`,
      joinParts([range, chapter.title], ' · ') || 'Chapter',
    );
  });
}

function VideoSections({ video }: { video: MetadataVideo }) {
  const containerRows: RowInput[] = [
    row(
      'Format',
      joinParts([video.format_long_name, video.format ? `(${video.format})` : undefined], ' '),
    ),
    row('Duration', video.duration_seconds ? formatDuration(video.duration_seconds) : undefined),
    row('Bitrate', formatBitrate(video.bit_rate)),
    row('Size', video.size_bytes ? humanSize(video.size_bytes) : undefined),
    row('Created at', video.created_at ? formatDateTime(video.created_at) : undefined),
  ];
  const tagRows = mediaTagRows(video.container_tags);
  const chapters = video.chapters ?? [];
  const subtitleStreams = video.subtitle_streams ?? [];
  return (
    <>
      <InfoCard title="Video" rows={containerRows} />
      <InfoCard title="Container tags" rows={tagRows} />
      {(video.streams ?? []).map((stream, index) => (
        <VideoStreamCard key={`video-stream-${stream.index ?? index}`} stream={stream} index={index} />
      ))}
      {(video.audio_streams ?? []).map((stream, index) => (
        <AudioStreamCard key={`video-audio-${stream.index ?? index}`} stream={stream} index={index} />
      ))}
      {subtitleStreams.length > 0 && (
        <InfoCard
          title="Subtitle streams"
          subtitle={`${subtitleStreams.length} stream${subtitleStreams.length === 1 ? '' : 's'}`}
          rows={subtitleStreams.map((stream, index) =>
            row(
              `Subtitle #${stream.index ?? index}`,
              joinParts([
                stream.codec,
                stream.language,
                stream.title,
                stream.default ? 'Default' : undefined,
                stream.forced ? 'Forced' : undefined,
              ]),
            ),
          )}
        />
      )}
      {chapters.length > 0 && <InfoCard title="Chapters" subtitle={`${chapters.length} chapters`} rows={ChapterRows(chapters)} />}
    </>
  );
}

function AudioSections({ audio }: { audio: MetadataAudio }) {
  const cover = audio.cover_art;
  const coverText = cover
    ? joinParts([
        cover.format?.toUpperCase(),
        cover.mime,
        cover.width && cover.height ? `${cover.width} × ${cover.height}` : undefined,
        cover.size_bytes ? humanSize(cover.size_bytes) : undefined,
      ]) || 'Present'
    : undefined;
  const rows: RowInput[] = [
    row(
      'Format',
      joinParts([audio.format_long_name, audio.format ? `(${audio.format})` : undefined], ' '),
    ),
    row('Duration', audio.duration_seconds ? formatDuration(audio.duration_seconds) : undefined),
    row('Bitrate', formatBitrate(audio.bit_rate)),
    row('Size', audio.size_bytes ? humanSize(audio.size_bytes) : undefined),
    row('Codec', audio.codec),
    row('Codec long name', audio.codec_long_name),
    row('Profile', audio.profile),
    row('Sample rate', formatSampleRate(audio.sample_rate)),
    row('Channels', formatChannels(audio.channels, audio.channel_layout)),
    row('Sample format', audio.sample_format, { mono: true }),
    row('Bit depth', audio.bit_depth ? `${audio.bit_depth}-bit` : undefined),
    row('Cover art', coverText),
  ];
  const streams = audio.streams ?? [];
  const chapters = audio.chapters ?? [];
  return (
    <>
      <InfoCard title="Audio" rows={rows} />
      <InfoCard title="Media tags" rows={mediaTagRows(audio.tags)} />
      {streams.length > 1 &&
        streams.map((stream, index) => (
          <AudioStreamCard key={`audio-stream-${stream.index ?? index}`} stream={stream} index={index} />
        ))}
      {chapters.length > 0 && <InfoCard title="Chapters" subtitle={`${chapters.length} chapters`} rows={ChapterRows(chapters)} />}
    </>
  );
}

function PDFSections({ pdf }: { pdf: MetadataPDF }) {
  const pageSize =
    pdf.page_size ||
    (pdf.page_width_pts && pdf.page_height_pts ? `${pdf.page_width_pts} × ${pdf.page_height_pts} pt` : '');
  const encryption = pdf.encrypted
    ? joinParts(['Yes', pdf.encryption_details ? `(${pdf.encryption_details})` : undefined], ' ')
    : 'No';
  const fonts = pdf.fonts ?? [];
  const hasFontSummary =
    pdf.font_count !== undefined ||
    pdf.image_count !== undefined ||
    fonts.length > 0;
  return (
    <>
      <InfoCard
        title="PDF document"
        rows={[
          row('Version', pdf.version),
          row('Pages', pdf.page_count),
          row('Page size', pageSize),
          row('Page rotation', pdf.page_rotation ? `${pdf.page_rotation}°` : undefined),
          row('Encrypted', encryption),
          row('Optimized', Boolean(pdf.optimized)),
          row('Linearized', Boolean(pdf.linearized)),
          row('Tagged', Boolean(pdf.tagged)),
          row('Forms', Boolean(pdf.has_forms)),
          row('JavaScript', Boolean(pdf.has_javascript)),
          row('User properties', Boolean(pdf.user_properties)),
          row('Suspects', Boolean(pdf.suspects)),
          row('File size', pdf.file_size_bytes ? humanSize(pdf.file_size_bytes) : undefined),
          row('Title', pdf.title),
          row('Subject', pdf.subject),
          row('Keywords', pdf.keywords),
          row('Author', pdf.author),
          row('Creator', pdf.creator),
          row('Producer', pdf.producer),
          row('Created', pdf.creation_date),
          row('Modified', pdf.mod_date),
        ]}
      >
        <SectionError message={pdf.error} />
      </InfoCard>
      {hasFontSummary && (
        <InfoCard
          title="Fonts & images"
          subtitle={joinParts([
            pdf.font_count !== undefined ? `${pdf.font_count} font${pdf.font_count === 1 ? '' : 's'}` : undefined,
            pdf.image_count !== undefined ? `${pdf.image_count} image${pdf.image_count === 1 ? '' : 's'}` : undefined,
          ])}
          rows={[
            row('Font count', pdf.font_count),
            row('Embedded fonts', pdf.embedded_font_count),
            row('Missing fonts', pdf.missing_font_count),
            row('Subset fonts', pdf.subset_font_count),
            row('Unicode fonts', pdf.unicode_font_count),
            row('Images', pdf.image_count),
          ]}
        >
          {fonts.length > 0 && (
            <div className="grid gap-1.5 border-t pt-3">
              {fonts.slice(0, 60).map((font, index) => (
                <div
                  key={`${font.name ?? 'font'}-${index}`}
                  className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-[12px]"
                >
                  <span className="min-w-0 break-all font-mono">{font.name || 'Unnamed font'}</span>
                  <span className="text-muted-foreground">
                    {joinParts([
                      font.type,
                      font.encoding,
                      font.embedded ? 'embedded' : 'not embedded',
                      font.subset ? 'subset' : undefined,
                      font.unicode ? 'unicode' : undefined,
                    ])}
                  </span>
                </div>
              ))}
              {fonts.length > 60 && (
                <p className="text-[12px] text-muted-foreground">…and {fonts.length - 60} more fonts.</p>
              )}
            </div>
          )}
        </InfoCard>
      )}
    </>
  );
}

function OfficeSections({ office, kind }: { office: MetadataOffice; kind?: string }) {
  const title =
    kind === 'spreadsheet'
      ? 'Spreadsheet properties'
      : kind === 'presentation'
        ? 'Presentation properties'
        : 'Document properties';
  const customEntries = Object.entries(office.custom ?? {}).sort(([a], [b]) => a.localeCompare(b));
  return (
    <>
      <InfoCard
        title={title}
        subtitle={office.format?.toUpperCase()}
        rows={[
          row('Title', office.title),
          row('Subject', office.subject),
          row('Creator', office.creator),
          row('Last modified by', office.last_modified_by),
          row('Keywords', office.keywords),
          row('Category', office.category),
          row('Description', office.description, { wide: true }),
          row('Revision', office.revision),
          row('Content status', office.content_status),
          row('Language', office.language),
          row('Version', office.version),
          row('Created at', office.created_at),
          row('Modified at', office.modified_at),
          row('Last printed', office.last_printed_at),
        ]}
      >
        <SectionError message={office.error} />
      </InfoCard>
      <InfoCard
        title="Application"
        rows={[
          row('Application', office.application),
          row('App version', office.app_version),
          row('Company', office.company),
          row('Manager', office.manager),
          row('Template', office.template),
          row('Total editing time', office.total_time_minutes ? `${office.total_time_minutes} min` : undefined),
        ]}
      />
      <InfoCard
        title="Statistics"
        rows={[
          row('Pages', office.pages),
          row('Words', office.words),
          row('Characters', office.characters),
          row('Characters with spaces', office.characters_with_spaces),
          row('Lines', office.lines),
          row('Paragraphs', office.paragraphs),
          row('Slides', office.slides),
          row('Hidden slides', office.hidden_slides),
          row('Notes', office.notes),
          row('Worksheets', office.worksheets?.length ? office.worksheets.join(', ') : undefined, {
            wide: office.worksheets?.length ? office.worksheets.length > 4 : false,
          }),
          row('Tables', office.tables),
          row('Images', office.images),
          row('Objects', office.objects),
        ]}
      />
      <InfoCard
        title="Custom properties"
        rows={customEntries.map(([key, value]) => row(key, value, { wide: value.length > 100 }))}
      />
    </>
  );
}

function TextSections({ text }: { text: MetadataText }) {
  const json = text.json;
  const delimited = text.delimited;
  const svg = text.svg;
  return (
    <>
      <InfoCard
        title="Text"
        rows={[
          row('Encoding', text.encoding),
          row('Byte order mark', Boolean(text.has_bom)),
          row('Lines', text.line_count),
          row('Non-empty lines', text.non_empty_lines),
          row('Words', text.word_count),
          row('Characters', text.character_count),
          row('Longest line', text.max_line_length ? `${text.max_line_length} chars` : undefined),
          row('Analyzed size', text.analyzed_bytes ? humanSize(text.analyzed_bytes) : undefined),
          row('Sample truncated', Boolean(text.truncated)),
        ]}
      />
      {json && (
        <InfoCard
          title="JSON"
          rows={[
            row('Valid JSON', Boolean(json.valid)),
            row('Root type', json.root_type),
            row('Top-level keys', json.top_level_keys),
            row('Top-level items', json.top_level_items),
          ]}
        />
      )}
      {delimited && (
        <InfoCard
          title="Delimited data"
          rows={[
            row(
              'Delimiter',
              delimited.delimiter === '\t'
                ? 'Tab'
                : delimited.delimiter === ','
                  ? 'Comma'
                  : delimited.delimiter,
            ),
            row('Rows', delimited.row_count),
            row('Columns', delimited.column_count),
            row('Header', delimited.header?.length ? delimited.header.join(' · ') : undefined, { wide: true }),
            row('Sample truncated', Boolean(delimited.truncated)),
            row('Parse error', delimited.parse_error),
          ]}
        />
      )}
      {svg && (
        <InfoCard
          title="SVG"
          rows={[
            row('Width', svg.width),
            row('Height', svg.height),
            row('ViewBox', svg.view_box, { mono: true }),
            row('Elements', svg.element_count),
            row('Contains scripts', Boolean(svg.has_script)),
            row('Title', svg.title),
            row('Description', svg.description, { wide: true }),
          ]}
        />
      )}
    </>
  );
}

export function MetadataOverview({ doc }: { doc: FileMetadataDocument }) {
  const image = doc.image;
  const video = doc.video;
  const audio = doc.audio;
  const pdf = doc.pdf;
  const office = doc.office;
  const archive = doc.archive;
  const text = doc.text;
  if (!image && !video && !audio && !pdf && !office && !archive && !text) {
    return (
      <div className="rounded-xl border bg-muted/30 px-4 py-8 text-center text-[13px] text-muted-foreground">
        No additional details were extracted for this file.
      </div>
    );
  }
  return (
    <div className="grid gap-3">
      {image && <ImageSections image={image} />}
      {video && <VideoSections video={video} />}
      {audio && <AudioSections audio={audio} />}
      {pdf && <PDFSections pdf={pdf} />}
      {office && <OfficeSections office={office} kind={doc.kind} />}
      {archive && (
        <InfoCard
          title="Archive"
          subtitle={archive.format?.toUpperCase()}
          rows={[
            row('Format', archive.format),
            row('Files', archive.file_count),
            row('Folders', archive.folder_count),
            row('Uncompressed size', archive.uncompressed_bytes ? humanSize(archive.uncompressed_bytes) : undefined),
            row('Compressed size', archive.compressed_bytes ? humanSize(archive.compressed_bytes) : undefined),
            row('Compression ratio', compressionRatioLabel(archive.compression_ratio)),
            row('Truncated', Boolean(archive.truncated)),
          ]}
        >
          <SectionError message={archive.error} />
        </InfoCard>
      )}
      {text && <TextSections text={text} />}
    </div>
  );
}

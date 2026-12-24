import ReactMarkdown, { defaultUrlTransform, type Components, type UrlTransform } from 'react-markdown';
import rehypeHighlight from 'rehype-highlight';
import rehypeRaw from 'rehype-raw';
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize';
import remarkBreaks from 'remark-breaks';
import remarkGfm from 'remark-gfm';
import './markdown.css';

const baseProtocols = defaultSchema.protocols ?? {};
const schema = {
  ...defaultSchema,
  protocols: {
    ...baseProtocols,
    href: [...(baseProtocols.href ?? []), 'folio'],
    src: [...(baseProtocols.src ?? []), 'folio'],
  },
  tagNames: [
    ...(defaultSchema.tagNames ?? []),
    'abbr',
    'cite',
    'figcaption',
    'figure',
    'mark',
    'small',
    'time',
  ],
};

const baseComponents: Components = {
  a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noreferrer noopener" />,
  img: ({ node: _node, ...props }) => <img {...props} loading="lazy" decoding="async" />,
  table: ({ node: _node, ...props }) => (
    <div className="markdown-table-wrap">
      <table {...props} />
    </div>
  ),
};

const urlTransform: UrlTransform = (url) => {
  if (/^folio:\/\/(?:file|folder|breadcrumb|path|event)\/\d{1,20}$/.test(url.trim())) return url;
  return defaultUrlTransform(url);
};

function Markdown({ text, components }: { text: string; components?: Components }) {
  const merged = components ? { ...baseComponents, ...components } : baseComponents;
  return (
    <div className="markdown-body">
      <ReactMarkdown
        urlTransform={urlTransform}
        remarkPlugins={[remarkGfm, remarkBreaks]}
        rehypePlugins={[
          rehypeRaw,
          [rehypeSanitize, schema],
          [rehypeHighlight, { detect: true, ignoreMissing: true }],
        ]}
        components={merged}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}

export { Markdown };

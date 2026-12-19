import { category, type Item } from '@/lib/files';

export function hasDocumentArt(item: Item) {
  return !item.uploaded && !item.remote && (!!item.rows || category(item) === 'Presentation');
}

// Container units keep the same layout in the file grid and in the full preview.
export function DocumentArt({ item }: { item: Item }) {
  const title = item.name.replace(/\.[^.]+$/, '');
  if (item.rows) {
    return (
      <span className="sheet-page block w-full self-start bg-white text-left text-[#264536] [container-type:inline-size]">
        <span className="block px-[5%] py-[4%] text-[min(4.7cqw,28px)] leading-tight font-semibold tracking-tight">
          {title}
        </span>
        <span role="table" aria-label={title} className="block px-[5%] text-[min(2.3cqw,14px)] leading-normal">
          {item.rows.map(([first, ...values], idx) => (
            <span
              key={first}
              role="row"
              className="grid first:rounded-t-sm first:bg-[#248662] first:font-medium first:text-white even:bg-[#ebf7f0]"
              style={{ gridTemplateColumns: `1.65fr repeat(${values.length}, 1fr)` }}
            >
              {[first, ...values].map((cell, n) => (
                <span
                  role={idx === 0 ? 'columnheader' : 'cell'}
                  className="truncate border-r border-b border-black/5 p-[.72em] first:border-l"
                  key={n}
                >
                  {cell}
                </span>
              ))}
            </span>
          ))}
        </span>
      </span>
    );
  }
  return (
    <span className="block aspect-video w-full overflow-hidden bg-[#b83e1b] bg-[url('/media/fold.jpg')] bg-cover bg-center text-left text-white [container-type:inline-size]">
      <span className="flex h-full flex-col justify-between bg-linear-to-r from-[#43140588] to-transparent p-[7%]">
        <span className="text-[3cqw] leading-none font-semibold tracking-tight">
          Forma<sup>&reg;</sup>
        </span>
        <span className="max-w-[75%] text-[9.3cqw] leading-[1.01] font-medium tracking-[-.05em]">{title}</span>
      </span>
    </span>
  );
}

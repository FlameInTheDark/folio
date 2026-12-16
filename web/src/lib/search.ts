import { byRecent, category, DAY, fileCount, humanSize, totalBytes, type FileCategory, type Item } from './files';
import type { Person } from './sample';

// Small, deterministic retrieval demo: file names and sample excerpts never leave the browser.
const groups: string[][] = [
  ['finance', 'financial', 'money', 'budget', 'spend', 'expense', 'cost'],
  ['launch', 'release', 'deadline', 'milestone', 'schedule', 'timeline', 'date'],
  ['trip', 'travel', 'vacation', 'holiday'],
  ['italy', 'italian', 'alpine', 'alp', 'dolomite', 'mountain'],
  ['sea', 'ocean', 'surf', 'wave', 'coast', 'beach'],
  ['identity', 'brand', 'branding', 'logo'],
  ['font', 'typeface', 'typography'],
  ['palette', 'color', 'colour'],
  ['phone', 'mobile', 'smartphone'],
  ['note', 'meeting', 'minutes'],
  ['film', 'video', 'movie', 'footage'],
  ['guideline', 'guide'],
  ['left', 'remaining', 'available', 'leaving', 'balance'],
  ['earning', 'revenue', 'income'],
  ['responsible', 'owns', 'lead', 'manages', 'own', 'manage'],
];
const typeNames: Partial<Record<FileCategory, string>> = {
  PDF: 'pdf',
  Image: 'image photo photograph picture jpg png jpeg',
  Design: 'figma fig psd',
  Spreadsheet: 'spreadsheet excel xlsx csv sheet',
  Video: 'film movie video mp4',
  Audio: 'audio music mp3',
  Document: 'doc docx word',
  Presentation: 'pptx presentation slide deck',
  Archive: 'archive zip',
};
const ignored = new Set(
  `a about action all am an and any are as at be been by can could do did document does drive explain file find folder for from get give had has have help hi how i in indicate inside into is it item just know last latest list locate look many me more most much my name new newest of on only open or our out overview please recent related result say search share show some specific stored summarize summarise summary tell than that the their them there these they this those through to top total u up us use want was we what when where which who why will with workspace would you your`.split(
    ' ',
  ),
);
const dateText =
  /\b(?:january|february|march|april|may|june|july|august|september|october|november|december) \d+|\d{4}-\d{2}-\d{2}/i;
const assignment = /\b(?:lead|owns|manages|responsible|assigned)\b/i;

function words(text: string) {
  return text
    .toLowerCase()
    .replace(/[\u2019']/g, '')
    .split(/[^\p{L}\p{N}]+/u)
    .filter(Boolean)
    .map((term) => (term.length > 3 && !/(ss|us|this|does)$/.test(term) ? term.replace(/s$/, '') : term));
}

function excerptFor(item: Item, question: string, keywords: string[]) {
  const text = item.text?.trim();
  if (!text)
    return `This ${category(item).toLowerCase()} is ${humanSize(item.size)}. Only file details are available in the demo.`;
  const sentences = text.split(/(?<=[.?!])\s+|\n+/);
  let excerpt = text;
  if (!/summari|overview/.test(question)) {
    const match = /\b(left|remaining|available)\b/.test(question)
      ? /\b(left|remaining|available|leaving)\b/i
      : /\b(when|what date|deadline)\b/.test(question)
        ? dateText
        : /\b(who|responsible)\b/.test(question)
          ? assignment
          : /\b(fonts?|typefaces?|typography)\b/.test(question)
            ? /geist|font|typeface|type system/i
            : /\b(colou?rs?|palette)\b/.test(question)
              ? /#[0-9a-f]{6}/i
              : undefined;
    if (match) excerpt = sentences.filter((line) => match.test(line)).join(' ') || text;
    else if (text.length > 500 && keywords.length) {
      const relevant = sentences.filter((line) => words(line).some((term) => keywords.includes(term)));
      excerpt = relevant.slice(0, 3).join(' ') || text;
    }
  }
  return excerpt.length > 750 ? `${excerpt.slice(0, 747)}...` : excerpt;
}

export interface ResponseData {
  ids: string[];
  answer: string;
  citations: string[];
}

type Corpus = { files: Item[]; all: Item[]; people: Person[]; scoped: boolean; previous?: string[] };

export function retrieve(query: string, { files, all, people, scoped, previous = [] }: Corpus): ResponseData {
  const q = query.trim().toLowerCase();
  const tokens = words(q);
  const allowed = Object.entries(typeNames)
    .filter(([, names]) => names.split(' ').some((type) => tokens.includes(type)))
    .map(([type]) => type);
  if (!allowed.length && tokens.includes('document'))
    allowed.push('Document', 'PDF', 'Presentation', 'Spreadsheet');
  const person = people.find((p) => words(p.name).some((w) => tokens.includes(w)));
  const important = [
    ...new Set(
      tokens.filter(
        (w) => !ignored.has(w) && !Object.values(typeNames).some((types) => types.split(' ').includes(w)),
      ),
    ),
  ];
  const wantsDates = /\b(today|yesterday|this week|last week|last 7 days)\b/.test(q);
  const wantsSize = /\b(largest|biggest|large|big|heavy)\b/.test(q);
  const general = /^(hi|hello|help|hey|what can you do)\W*$/i.test(q);
  const followup =
    previous.length > 0 && /\b(they|them|those|these|it|its|this|that|more|remaining|left)\b/.test(q);
  const pool = files.filter((i) => {
    if (scoped && files.length === 1) return true;
    if (allowed.length && !allowed.includes(category(i))) return false;
    if (/\b(starred|favorites?|favourites?)\b/.test(q) && !i.starred) return false;
    if (/\bshared\b/.test(q) && i.owner === 'me' && !i.members?.length) return false;
    if (person && /\b(from|by|shared)\b/.test(q) && person.id !== i.owner) return false;
    if (wantsDates && Date.now() - i.modified > DAY * (/today/.test(q) ? 1 : /yesterday/.test(q) ? 2 : 7))
      return false;
    return true;
  });
  const ranked = pool
    .map((item) => {
      const name = words(item.name);
      const content = words(`${item.text || ''} ${all.find((p) => p.id === item.parent)?.name || ''}`);
      let score = item.name.toLowerCase().includes(q) ? 36 : 0;
      let hits = 0;
      for (const term of important) {
        const related = groups.find((group) => group.includes(term)) ?? [];
        if (name.includes(term)) score += 12;
        else if (term.length >= 3 && name.some((w) => w.includes(term))) score += 6;
        else if (content.includes(term)) score += 6;
        else if (name.some((w) => related.includes(w))) score += 4;
        else if (content.some((w) => related.includes(w))) score += 2;
        else continue;
        hits++;
      }
      // Prefer passages matching the full question, not just one word in the title.
      if (hits > 1) score += (hits - 1) * 5;
      if (hits && item.text && /\b(when|date|deadline)\b/.test(q) && dateText.test(item.text)) score += 10;
      if (hits && item.text && /\b(who|responsible)\b/.test(q) && assignment.test(item.text)) score += 10;
      if (followup && previous.includes(item.id)) score += 10 - Math.min(6, previous.indexOf(item.id));
      return { item, score };
    })
    .sort((a, b) => b.score - a.score || byRecent(a.item, b.item));

  const best = ranked[0]?.score ?? 0;
  const special =
    /\b(starred|favorites?|favourites?|shared|indexed)\b/.test(q) || wantsDates || wantsSize || person;
  const generalRequest = !important.length || (special && !best) || (scoped && pool.length === 1);
  const threshold = best >= 20 ? 0.54 : 0.32;
  let matches = ranked
    .filter((entry) => generalRequest || entry.score >= Math.max(1, best * threshold))
    .map((entry) => entry.item);
  if (followup && !important.length) matches = matches.filter((file) => previous.includes(file.id));
  if (wantsSize) matches.sort((a, b) => b.size - a.size);
  if (/\b(latest|recent|newest)\b/.test(q)) matches.sort((a, b) => b.modified - a.modified);
  const ids = matches.map((item) => item.id);
  const first = matches[0];
  const noResults =
    'I could not find a matching passage in your indexed files. Try a file name, a project, or a different keyword.';
  if (!scoped && general)
    return {
      ids: [],
      citations: [],
      answer:
        'I can find files, pull out relevant passages and summarize your indexed files. Try asking about the Q3 budget or the website launch.',
    };
  if (!first) return { ids: [], citations: [], answer: noResults };
  if (/\b(how many|number of|how much (storage|space)|total size)\b/.test(q)) {
    return {
      ids,
      citations: ids.slice(0, 3),
      answer: `I found ${fileCount(ids.length)} in the current search scope, using ${humanSize(totalBytes(matches))} in total.`,
    };
  }
  if (wantsSize || /\b(how (big|large)|file size)\b/.test(q))
    return {
      ids,
      citations: [first.id],
      answer: `${first.name} is ${humanSize(first.size)}${wantsSize ? ', the largest file in these results.' : '.'}`,
    };
  if (/\b(who (made|owns|created|shared)|owner)\b/.test(q)) {
    return {
      ids,
      citations: [first.id],
      answer: `${people.find((p) => p.id === first.owner)?.name ?? 'A former member'} owns ${first.name}.`,
    };
  }
  if (/\bwhere\b/.test(q) && !/taken|shot|photographed/.test(q)) {
    const parent = all.find((f) => f.id === first.parent);
    return { ids, citations: [first.id], answer: `You can find ${first.name} in ${parent?.name || 'My files'}.` };
  }
  const multi =
    matches.length > 1 && (generalRequest || /\b(compare|together|them|those|these|list|all)\b/.test(q));
  const sources = matches.slice(0, multi ? 3 : 1);
  const answer = sources
    .map((item) => {
      const text = excerptFor(item, q, important);
      return multi ? `${item.name}\n${text}` : text;
    })
    .join('\n\n');
  return { ids, answer, citations: sources.map((i) => i.id) };
}

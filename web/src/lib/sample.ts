import { MB, type Item } from './files';

export interface Person {
  id: string;
  name: string;
  email: string;
  avatar?: string;
  role: string;
  invited?: boolean;
}

export const people: Person[] = [
  { id: 'me', name: 'Alex Morgan', email: 'alex@studioforma.co', avatar: '/media/alex.jpg', role: 'Owner' },
  { id: 'mia', name: 'Mia Chen', email: 'mia@studioforma.co', avatar: '/media/mia.jpg', role: 'Admin' },
  { id: 'dan', name: 'Daniel Lee', email: 'daniel@studioforma.co', avatar: '/media/dan.jpg', role: 'Member' },
  { id: 'zoe', name: 'Zoe Ellis', email: 'zoe@studioforma.co', avatar: '/media/zoe.jpg', role: 'Member' },
];

export const defaultPreferences = {
  theme: 'Light',
  view: 'List',
  recent: true,
  aiHistory: true,
  sharedInSearch: true,
  timezone: 'Pacific Time (US)',
  shareUpdates: true,
  indexUpdates: true,
  quotaUpdates: true,
  twoStep: false,
};

export type Preferences = typeof defaultPreferences;

export const defaultAdmin = {
  workspace: 'Forma Studio',
  contact: 'admin@studioforma.co',
  region: 'US West',
  quota: '100',
  uploadSize: '500',
  trashDays: '30',
  versioning: true,
  sharing: true,
  ai: true,
  autoIndex: true,
  recognition: true,
  model: 'GPT-4o',
  embedding: 'text-embedding-3-small',
  chunk: '512',
  provider: 'Qdrant',
  retention: '90',
  requireMfa: false,
  inviteOnly: true,
  session: '24',
};

export const minutesAgo = (min: number) => Date.now() - min * 60000;

function doc(id: string, name: string, size: number, age: number, text: string, extra?: Partial<Item>): Item {
  return {
    id,
    name,
    size: Math.round(size * MB),
    parent: '',
    modified: minutesAgo(age * 60),
    owner: 'me',
    text,
    ...extra,
  };
}

function folder(id: string, name: string, color: Item['color'], icon: Item['icon'], pinned = false) {
  return doc(id, name, 0, 168, '', { color, icon, pinned });
}

function contents(parent: string, files: Array<[string, number, string, Partial<Item>?]>) {
  return files.map(([name, size, text, extra], index) =>
    doc(`${parent}-${index}`, name, size, 52 + index * 63, text, { parent, ...extra }),
  );
}

export function sampleItems(): Item[] {
  return [
    folder('projects', 'Design Projects', 'apricot', 'portfolio', true),
    folder('brand', 'Brand Assets', 'violet', 'design', true),
    folder('photos', 'Photography', 'sky', 'camera'),
    folder('docs', 'Documents', 'mint', 'papers'),
    folder('marketing', 'Marketing', 'gold', 'chart'),
    folder('personal', 'Personal', 'rose', 'heart', true),

    doc(
      'guidelines',
      'Brand Guidelines.pdf',
      8.4,
      3,
      'The Forma identity uses vermilion orange (#FF5C20), ink black (#141414) and warm white (#F7F5F0). Use Geist for headings and Inter for body copy. Keep one capital F of clear space around the logo. The tone of voice should be direct, warm and concise.',
      {
        parent: 'brand',
        cover: '/media/forma.jpg',
        opened: minutesAgo(4),
        starred: true,
        members: ['mia@studioforma.co'],
      },
    ),
    doc(
      'alps',
      'Dolomites.jpg',
      12.6,
      6,
      'A summer landscape in the Italian Alps. Sunlight hits green meadows and cabins below the Dolomite mountains in Alpe di Siusi, Italy. Selected for the travel campaign.',
      { parent: 'photos', cover: '/media/alps.jpg', opened: minutesAgo(18) },
    ),
    doc(
      'mobile',
      'Mobile App.fig',
      24.8,
      8,
      'Figma design for the mobile banking app. The overview dashboard shows balances, recent transactions and a spending chart. The cards screen pairs a lime green debit card with a black and white interface.',
      { parent: 'projects', cover: '/media/mobile.jpg', owner: 'mia', opened: minutesAgo(64) },
    ),
    doc(
      'reel',
      'Showreel.mp4',
      148.2,
      13,
      'A short cinematic film showing an aerial view of the ocean, waves and the island coastline. This is the opening shot of the studio travel showreel.',
      { parent: 'projects', cover: '/media/coast.jpg', movie: '/media/coast.webm', opened: minutesAgo(120) },
    ),

    doc(
      'brief',
      'Project Brief.pdf',
      2.4,
      0.2,
      'The Forma website redesign will launch on September 18. The goal is to increase trial sign-ups by 25% and reduce onboarding time. Alex owns the website, Mia leads design and Daniel manages engineering. Deliverables include a responsive landing page, product tour and a new design system. The project budget is $48,000.',
      { starred: true, members: ['mia@studioforma.co'] },
    ),
    doc(
      'budget',
      'Q3 Budget.xlsx',
      1.8,
      2,
      'The approved Q3 budget is $48,000. Product and design: $18,000. Engineering: $14,000. Marketing: $10,000. Contingency: $6,000. Spend to date is $29,500, leaving $18,500 available.',
      {
        owner: 'mia',
        rows: [
          ['Category', 'Allocated', 'Spent', 'Available'],
          ['Product and design', '$18,000', '$12,000', '$6,000'],
          ['Engineering', '$14,000', '$9,500', '$4,500'],
          ['Marketing', '$10,000', '$8,000', '$2,000'],
          ['Contingency', '$6,000', '$0', '$6,000'],
          ['Total', '$48,000', '$29,500', '$18,500'],
        ],
      },
    ),
    doc(
      'notes',
      'Meeting Notes.docx',
      0.846,
      5,
      'At the weekly team meeting, we approved the new home page and agreed to keep the September 18 launch date. Mia will finish the mobile prototype by Friday. Daniel will run accessibility tests. Alex will send the updated project brief to stakeholders.',
      { opened: minutesAgo(286) },
    ),
    doc(
      'strategy',
      'Marketing Strategy.pptx',
      5.6,
      26,
      'The Q3 campaign focuses on product demos and customer stories, with a $10,000 marketing budget. Our target is 2,500 trial sign-ups. Launch channels are email, social media and search.',
      { owner: 'dan', starred: true },
    ),
    doc(
      'proposal',
      'Client Proposal.pdf',
      3.6,
      29,
      'The proposal for Coast Studio includes a visual identity, a commerce site and three months of support. The project estimate is $26,500 over eight weeks.',
    ),
    doc('textures', 'Paper Textures.zip', 324, 60, 'High-resolution scanned stationery textures for packaging.', {
      indexAt: 0,
    }),
    doc(
      'summit',
      'Summit.jpg',
      8.3,
      76,
      'A close-up of the jagged peaks of the Dolomites in late afternoon light.',
      { owner: 'zoe', cover: '/media/seceda.jpg' },
    ),
    doc(
      'schedule',
      'Launch Timeline.xlsx',
      0.476,
      96,
      'The launch schedule starts with design approval August 16, beta testing September 3, final review September 12 and a public release on September 18.',
      {
        rows: [
          ['Milestone', 'Owner', 'Due date'],
          ['Design approval', 'Mia', 'August 16'],
          ['Beta testing', 'Daniel', 'September 3'],
          ['Final review', 'Alex', 'September 12'],
          ['Public release', 'Alex', 'September 18'],
        ],
      },
    ),

    ...contents('projects', [
      [
        'Website Redesign.fig',
        66,
        'Desktop and tablet wireframes, prototype and final website components for Forma.',
      ],
      [
        'User Research.pdf',
        4.7,
        'Interview findings: customers want faster search, fewer steps to upload and inline previews. Eight of ten people preferred the new navigation.',
        { owner: 'zoe' },
      ],
      [
        'Design System.fig',
        45.6,
        'The Forma product library includes buttons, form fields and a 4 px spacing scale.',
        { starred: true },
      ],
      [
        'Travel Campaign.mp4',
        122,
        'Surfers on a golden ocean at sunset. B-roll for the travel film.',
        { movie: '/media/seaside.webm', cover: '/media/seaside.jpg' },
      ],
      [
        'Prototype Feedback.docx',
        0.72,
        'Make the next action clearer and use the same button style on every screen.',
      ],
      [
        'Project Roadmap.pdf',
        2.8,
        'This year we plan to redesign the website, launch a mobile app and publish new brand resources.',
      ],
      ['Campaign Graphics.zip', 3760, 'Print and social assets for the travel campaign.', { indexAt: 0 }],
      ['Motion Studies.zip', 7400, 'Animation and video source files for the showreel.', { indexAt: 0 }],
      ['App Flow.pdf', 9.2, 'Mobile user flows from account creation to viewing balances and expenses.'],
      [
        'Component Checklist.xlsx',
        0.19,
        'Navigation and forms are approved. QA is pending for the calendar and date picker.',
      ],
    ]),
    ...contents('brand', [
      [
        'Logo Variations.fig',
        6.6,
        'Horizontal and stacked Forma wordmarks. Use only black or white marks on orange backgrounds.',
      ],
      ['Color Palette.pdf', 0.58, 'Primary orange: #FF5C20. Neutral ink: #141414. Paper: #F7F5F0.'],
      [
        'Typography.pdf',
        2.6,
        'The Forma type system uses Geist Semibold for titles and Inter Regular for paragraphs.',
      ],
      [
        'Paper Study.jpg',
        11,
        'A layered vermilion folded paper texture, part of the Forma visual identity.',
        { cover: '/media/fold.jpg' },
      ],
      [
        'Brand Voice.docx',
        0.6,
        'Speak like a trusted colleague. Use short everyday words and avoid jargon.',
        { owner: 'mia' },
      ],
      ['Icon Library.fig', 11.5, 'A set of 120 interface icons drawn on a 24 px grid.'],
      [
        'Photography Guide.pdf',
        6.2,
        'Use warm light, rich colors and natural textures. Avoid heavy filters and rigid compositions.',
      ],
    ]),
    ...contents('photos', [
      [
        'Seceda.jpg',
        13.8,
        'A sunny alpine ridge with rocky peaks in Italy.',
        { cover: '/media/ridge.jpg', starred: true },
      ],
      [
        'Sunset Surf.jpg',
        8.2,
        'Golden sunset over a group of surfers waiting for waves.',
        { cover: '/media/seaside.jpg' },
      ],
      [
        'Pacific Coast.jpg',
        9.3,
        'An aerial photo of the coastline with dark blue waves.',
        { cover: '/media/coast.jpg' },
      ],
      [
        'RAW Collection.zip',
        18600,
        'Travel photographs and camera originals from the summer trip.',
        { indexAt: 0 },
      ],
      ['Lightroom Backup.zip', 8200, 'Photo library backup and editing presets.', { indexAt: 0 }],
    ]),
    ...contents('docs', [
      [
        'Team Handbook.pdf',
        2.4,
        'The team works remotely with core hours from 10 am to 2 pm Pacific time. Team check-ins are held on Monday.',
      ],
      [
        'Q2 Financial Report.pdf',
        4.1,
        'Q2 revenue was $164,000, up 12% compared with Q1. Expenses totaled $119,000, for a profit of $45,000.',
        { owner: 'dan' },
      ],
      [
        'Q3 Goals.docx',
        0.2,
        'Increase trial sign-ups by 25%, release the new website and improve the team onboarding process.',
      ],
      ['Invoices.xlsx', 1.3, 'Invoices 101 through 105 are paid. Invoice 106 for $3,200 is outstanding.'],
      [
        'Design Contract.pdf',
        0.54,
        'A 50% deposit is due on signing. Remaining project fees are due on delivery.',
      ],
      [
        'Onboarding Checklist.docx',
        0.14,
        'Create a team account, review brand guidelines and schedule introductions.',
      ],
      ['Annual Report.pdf', 7.5, 'The studio completed 32 projects with 18 clients and expanded the design team.'],
      [
        'Expense Policy.pdf',
        0.14,
        'Expenses over $250 require prior approval. Submit receipts within 30 days of the transaction.',
      ],
      ['Content Calendar.xlsx', 0.67, 'Publish a product update on Tuesday and a customer interview on Friday.'],
      ['Contacts.csv', 0.04, 'Name,Team\nMia Chen,Design\nDaniel Lee,Engineering\nZoe Ellis,Marketing'],
    ]),
    ...contents('marketing', [
      ['Social Media Plan.pdf', 3.7, 'The launch plan includes a teaser video and three product stories.'],
      ['Email Campaign.docx', 0.66, 'The launch email will go to 12,000 subscribers on September 18.'],
      ['Ad Campaigns.zip', 3280, 'Paid media assets, exports and video edits.', { indexAt: 0 }],
    ]),
    ...contents('personal', [
      [
        'Italy Itinerary.pdf',
        2.6,
        'Our seven-day Italy trip starts in Venice and ends with four days in the Dolomites.',
      ],
      [
        'Reading List.txt',
        0.002,
        'The Design of Everyday Things, Thinking with Type, and Grid Systems in Graphic Design.',
      ],
      ['Personal Budget.xlsx', 0.35, 'The monthly household budget is $3,200, including a $450 savings goal.'],
    ]),
    doc('old', 'Old Proposal.docx', 0.85, 200, 'An earlier draft of the client proposal.', {
      trash: minutesAgo(1200),
    }),
    doc('draft', 'Unused Concepts.fig', 12.8, 260, 'Unused homepage design directions.', {
      trash: minutesAgo(4300),
    }),
  ];
}

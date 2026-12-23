export interface Person {
  id: string;
  name: string;
  email: string;
  avatar?: string;
  role: string;
  invited?: boolean;
}

export const defaultMember: Person = {
  id: 'me',
  name: 'Account',
  email: '',
  role: 'Member',
};

export const defaultPreferences = {
  theme: 'Light',
  view: 'List',
  recent: true,
  aiHistory: true,
  sharedInSearch: true,
  indexContent: false,
  generateDescriptions: false,
  reingestOnUpdate: false,
  timezone: 'Pacific Time (US)',
  shareUpdates: true,
  indexUpdates: true,
  quotaUpdates: true,
  twoStep: false,
};

export type Preferences = typeof defaultPreferences;

export const defaultAdmin = {
  workspace: 'My workspace',
  contact: 'admin@example.com',
  region: 'US West',
  quota: '100',
  uploadSize: '500',
  trashDays: '30',
  versioning: true,
  sharing: true,
  ai: true,
  autoIndex: true,
  recognition: true,
  model: 'gemma4:e4b',
  embedding: 'embeddinggemma-2:latest',
  chunk: '512',
  provider: 'Qdrant',
  retention: '90',
  requireMfa: false,
  inviteOnly: true,
  session: '24',
};

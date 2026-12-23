import { useSyncExternalStore } from 'react';

export const pages = {
  files: 'My files',
  calendar: 'Calendar',
  ai: 'AI Search',
  shared: 'Shared with me',
  recent: 'Recent',
  starred: 'Starred',
  trash: 'Trash',
  folders: 'Folders',
  folder: 'My files',
  admin: 'Admin panel',
  settings: 'Settings',
  login: 'Sign in',
  register: 'Create account',
  registration: 'Create account',
  verification: 'Verify email',
  share: 'Shared link',
  editor: 'Document editor',
};

export type Page = keyof typeof pages;
export type Navigate = (page: Page, section?: string, params?: Record<string, string>) => void;

function subscribe(change: () => void) {
  window.addEventListener('hashchange', change);
  return () => window.removeEventListener('hashchange', change);
}

function getRoute() {
  return window.location.hash.slice(1) || window.location.pathname;
}

export function useRoute() {
  const route = useSyncExternalStore(subscribe, getRoute);
  const [path, query] = route.split('?');
  const [first, section = ''] = path.replace(/^\/+/, '').split('/');
  const page = Object.prototype.hasOwnProperty.call(pages, first) ? (first as Page) : 'files';
  return { page, section, query: new URLSearchParams(query), route };
}

export const navigate: Navigate = (page, section = '', params) => {
  const paramString = params ? `?${new URLSearchParams(params)}` : '';
  window.location.hash = `/${page}${section ? `/${section}` : ''}${paramString}`;
};

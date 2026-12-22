import { UsersApi } from './api/apis/users-api';
import { Configuration } from './api/configuration';
import type { UserSettings } from './api/models/user-settings';
import type { UsersRequestUpdateUserProfile } from './api/models/users-request-update-user-profile';
import type { UsersResponseUser } from './api/models/users-response-user';
import type { UsersResponseUserSettings } from './api/models/users-response-user-settings';

const usersApi = new UsersApi(
  new Configuration({
    basePath: '/api/v1',
    baseOptions: { withCredentials: true },
  }),
);

export function userApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const response = (error as { response?: { data?: unknown } }).response;
    const data = response?.data;
    if (typeof data === 'object' && data !== null) {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
      if (typeof message === 'string' && message.trim()) return message;
    }
  }
  return fallback;
}

export async function getCurrentUser(): Promise<UsersResponseUser> {
  const response = await usersApi.getMe();
  return response.data;
}

export async function updateCurrentUserProfile(name: string): Promise<UsersResponseUser> {
  const payload: UsersRequestUpdateUserProfile = { name };
  const response = await usersApi.updateUserProfile({ usersRequestUpdateUserProfile: payload });
  return response.data;
}

export async function getCurrentUserSettings(): Promise<UsersResponseUserSettings> {
  const response = await usersApi.getSettings();
  return response.data;
}

export async function updateCurrentUserSettings(settings: UserSettings): Promise<UsersResponseUserSettings> {
  const response = await usersApi.setUserSettings({ usersRequestUserSettings: { settings } });
  return response.data;
}

export async function uploadCurrentUserAvatar(file: File): Promise<void> {
  await usersApi.uploadUserAvatar({ avatar: file });
}

export async function removeCurrentUserAvatar(): Promise<UsersResponseUser> {
  const response = await usersApi.removeUserAvatar();
  return response.data;
}

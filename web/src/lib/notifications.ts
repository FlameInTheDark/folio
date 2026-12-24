import axios from 'axios';

const client = axios.create({ baseURL: '/api/v1', withCredentials: true });

export interface NotificationTarget {
  kind?: string;
  id?: string;
}

export interface NotificationData {
  target?: NotificationTarget;
  calendar_id?: string;
  occurrence_start?: string;
  role?: string;
}

export interface BackendNotification {
  id: string;
  type: string;
  title: string;
  body: string;
  data?: NotificationData;
  created_at: string;
  read_at?: string;
}

export interface NotificationsResponse {
  items: BackendNotification[];
  unread_count: number;
  next_cursor?: string;
}

export async function listNotifications(before?: string): Promise<NotificationsResponse> {
  return (
    await client.get<NotificationsResponse>('/notifications', {
      params: before ? { before } : undefined,
    })
  ).data;
}

export async function markNotificationRead(id: string): Promise<BackendNotification> {
  return (await client.patch<BackendNotification>(`/notifications/${id}/read`)).data;
}

export async function markAllNotificationsRead(): Promise<void> {
  await client.post('/notifications/read-all');
}

export async function clearNotifications(): Promise<void> {
  await client.delete('/notifications');
}

export async function deleteNotification(id: string): Promise<void> {
  await client.delete(`/notifications/${id}`);
}

// Approving a native app's sign-in (device authorization). The types come from the
// backend's OpenAPI document.
import { apiJson } from './client';
import type { components } from '../types/generated/api';

export type DeviceAuthPending = components['schemas']['DeviceAuthPending'];

export async function getDeviceAuthRequest(userCode: string): Promise<DeviceAuthPending> {
  return apiJson(`/device-auth/request?${new URLSearchParams({ user_code: userCode })}`);
}

export async function decideDeviceAuth(userCode: string, decision: 'approve' | 'deny'): Promise<void> {
  await apiJson(`/device-auth/${decision}`, {
    method: 'POST',
    body: JSON.stringify({ user_code: userCode }),
  });
}

// Admin API calls for user management
import { apiJson, onApiWrite } from './client';
import type { components } from '../types/generated/api';
import type { User, UserUpdateInput } from '../types';

type Schemas = components['schemas'];

// Most pages read the user's preferences, so one answer serves them all until
// the next write. Login and logout are writes too, so no user sees another's.
// It is also dropped when the tab is hidden or shown and when the window gets
// the focus: the preferences, or the signed-in user, may change in another tab
// or on another device meanwhile.
let currentUser: Promise<User> | undefined;
const forgetCurrentUser = () => {
  currentUser = undefined;
};
onApiWrite(forgetCurrentUser);
document.addEventListener('visibilitychange', forgetCurrentUser);
window.addEventListener('focus', forgetCurrentUser);

// Get current authenticated user's information. Every caller gets the same
// object, frozen so that none changes it for the others.
export function getCurrentUser(): Promise<User> {
  if (!currentUser) {
    const request = apiJson<User>('/users/me', { method: 'GET' }).then(user => Object.freeze(user));
    currentUser = request;
    // A failed request is not kept.
    request.catch(() => {
      if (currentUser === request) currentUser = undefined;
    });
  }
  return currentUser;
}


// Get paginated list of all users (admin only)
export async function getUsers(
  page: number = 1,
  limit: number = 25
): Promise<Schemas['AdminUserPage']> {
  const params = new URLSearchParams({
    page: page.toString(),
    limit: limit.toString(),
  });

  return apiJson(`/admin/users?${params}`, {
    method: 'GET',
  });
}


// Update a user (admin only)
export async function updateUser(
  id: number,
  data: UserUpdateInput
): Promise<Schemas['AdminUser']> {
  return apiJson(`/admin/users/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  });
}

// Trigger reminder emails manually (admin only)
export async function triggerReminders(): Promise<void> {
  await apiJson('/admin/trigger-reminders', {
    method: 'POST',
  });
}

/**
 * Delete a user (admin only)
 */
export async function deleteUser(id: number): Promise<void> {
  await apiJson(`/admin/users/${id}`, {
    method: 'DELETE',
  });
}

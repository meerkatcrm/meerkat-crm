/**
 * What people do with Meerkat, one line per goal ("User restores a deleted contact") and not
 * per step or edge case. See docs/development/testing.md#use-cases.
 *
 * An ID is the number of the feature and of the story: `003-US5`. IDs are permanent. Set
 * `status: 'deprecated'` on a use case that is gone; never renumber or reuse one.
 */

/** P1: Meerkat is broken without it. P2: many people would notice. P3: the rest. */
export type Priority = 'P1' | 'P2' | 'P3';

export interface UseCase {
  title: string;
  priority: Priority;
  /** Why no E2E test covers it, and what does. Not for P1: those need an E2E test. */
  noE2E?: string;
  status?: 'deprecated';
}

export interface Feature {
  slug: string;
  stories: Record<string, UseCase>;
}

export const features: Record<string, Feature> = {
  '001': {
    slug: 'account',
    stories: {
      US1: { title: 'Visitor registers an account', priority: 'P1' },
      US2: { title: 'User signs in with a password', priority: 'P1' },
      US3: { title: 'User signs out', priority: 'P2' },
      US4: { title: 'User resets a forgotten password by e-mail', priority: 'P1' },
      US5: { title: 'User changes their password', priority: 'P1' },
      US6: {
        title: 'User signs in with SSO',
        priority: 'P2',
        noE2E: 'Needs an identity provider: oidc_controller_test.go, oidc_service_test.go',
      },
      US7: { title: 'Signed-out visitor is asked to sign in before they see a page', priority: 'P2' },
      US8: { title: 'User approves the sign-in of a phone app', priority: 'P2' },
    },
  },
  '002': {
    slug: 'privacy',
    stories: {
      US1: { title: 'User sees only their own data', priority: 'P1' },
    },
  },
  '003': {
    slug: 'contacts',
    stories: {
      US1: { title: 'User adds a contact', priority: 'P1' },
      US2: { title: 'User finds a contact and opens it', priority: 'P1' },
      US3: { title: 'User edits the details of a contact', priority: 'P1' },
      US4: { title: 'User deletes a contact', priority: 'P1' },
      US5: { title: 'User restores a deleted contact from the trash', priority: 'P1' },
      US6: {
        title: 'User deletes a contact in the trash for good',
        priority: 'P3',
        noE2E: 'TrashPage.test.tsx, trash_controller_test.go',
      },
      US7: { title: 'User archives a contact and brings it back', priority: 'P2' },
      US8: { title: 'User narrows down the contact list', priority: 'P2' },
      US9: { title: 'User edits several contacts at once', priority: 'P2' },
      US10: { title: 'User keeps photos of a contact', priority: 'P2' },
      US11: { title: 'User records where a contact works and worked', priority: 'P2' },
      US12: { title: 'User records how people are related', priority: 'P1' },
      US13: { title: 'User merges duplicate contacts', priority: 'P2' },
      US14: { title: 'User marks two contacts as different people', priority: 'P3' },
    },
  },
  '004': {
    slug: 'circles',
    stories: {
      US1: { title: 'User creates, renames and deletes a circle', priority: 'P1' },
      US2: { title: 'User puts contacts in a circle and takes them out', priority: 'P1' },
    },
  },
  '005': {
    slug: 'timeline',
    stories: {
      US1: { title: 'User keeps notes about a contact', priority: 'P1' },
      US2: { title: 'User records activities with contacts', priority: 'P1' },
      US3: { title: 'User adds images to notes and activities', priority: 'P2' },
      US4: { title: 'User keeps notes that belong to no contact', priority: 'P2' },
      US5: {
        title: 'User records life events of a contact',
        priority: 'P2',
        noE2E: 'LifeEventDialog.test.tsx, life_event_controller_test.go',
      },
      US6: { title: 'User keeps gift ideas and marks them as given', priority: 'P2' },
    },
  },
  '006': {
    slug: 'reminders',
    stories: {
      US1: { title: 'User sets, changes and deletes a reminder', priority: 'P1' },
      US2: { title: 'User completes or skips a reminder', priority: 'P1' },
      US3: { title: 'User gets an e-mail when a reminder is due', priority: 'P1' },
      US4: { title: 'User is reminded of a birthday', priority: 'P2' },
    },
  },
  '007': {
    slug: 'dashboard',
    stories: {
      US1: { title: 'User sees who and what needs attention soon', priority: 'P1' },
    },
  },
  '008': {
    slug: 'search',
    stories: {
      US1: { title: 'User searches contacts, notes, activities and gifts at once', priority: 'P1' },
    },
  },
  '009': {
    slug: 'network',
    stories: {
      US1: { title: 'User sees their contacts as a network', priority: 'P3' },
    },
  },
  '010': {
    slug: 'import-export',
    stories: {
      US1: { title: 'User imports contacts from a vCard file', priority: 'P1' },
      US2: { title: 'User imports contacts from a CSV file', priority: 'P1' },
      US3: { title: 'User moves from Monica to Meerkat', priority: 'P2' },
      US4: { title: 'User exports their contacts', priority: 'P1' },
    },
  },
  '011': {
    slug: 'sync',
    stories: {
      US1: { title: 'User syncs contacts with their phone', priority: 'P1' },
      US2: { title: 'User syncs contacts with another CardDAV server', priority: 'P2' },
      US3: { title: 'User imports events from a calendar', priority: 'P2' },
      US4: {
        title: 'User subscribes to their reminders and birthdays in a calendar app',
        priority: 'P2',
        noE2E: 'IcsFeedSettings.test.tsx, ics_feed_routes_test.go, ics_service_test.go',
      },
      US5: { title: 'User links contacts to people in Immich', priority: 'P2' },
    },
  },
  '012': {
    slug: 'automation',
    stories: {
      US1: { title: 'User gives a script access with an API token', priority: 'P2' },
      US2: { title: 'User sends events to a webhook', priority: 'P3' },
      US3: {
        title: 'User lets an AI assistant use their contacts (MCP)',
        priority: 'P3',
        noE2E: 'McpSettings.test.tsx, mcp_routes_test.go, mcp_controller_test.go',
      },
    },
  },
  '013': {
    slug: 'preferences',
    stories: {
      US1: { title: 'User reads dates in their own format', priority: 'P2' },
      US2: { title: 'User reads Meerkat in their own language', priority: 'P2' },
      US3: { title: 'User chooses a light or dark theme', priority: 'P3' },
      US4: { title: 'User hides contact fields they do not need', priority: 'P2' },
      US5: { title: 'User adds contact fields of their own', priority: 'P2' },
      US6: {
        title: 'User says which contact is themselves',
        priority: 'P3',
        noE2E: 'SelfContactSettings.test.tsx, self_contact_test.go',
      },
    },
  },
  '014': {
    slug: 'administration',
    stories: {
      US1: { title: 'Admin manages the users', priority: 'P2' },
      US2: {
        title: 'Admin makes and downloads a backup',
        priority: 'P2',
        noE2E: 'BackupsPage.test.tsx, backup_routes_test.go, backup_service_test.go',
      },
    },
  },
  '015': {
    slug: 'app',
    stories: {
      US1: { title: 'User opens every page without an error', priority: 'P1' },
      US2: { title: 'User uses Meerkat on a phone or a narrow window', priority: 'P1' },
      US3: { title: 'User keeps working while the server is upgraded', priority: 'P3' },
    },
  },
};

export const useCases = Object.entries(features).flatMap(([feature, { stories }]) =>
  Object.entries(stories).map(([story, useCase]) => ({ id: `${feature}-${story}`, ...useCase }))
);

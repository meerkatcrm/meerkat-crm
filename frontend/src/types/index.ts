// Types shared between the admin API module and the users page

/**
 * User profile information
 */
export interface User {
  id: number;
  email: string;
  username: string;
  language: string;
  is_admin: boolean;
  created_at: string;
  updated_at: string;
  // Present only on the /users/me response (CurrentUserResponse), not in admin lists.
  custom_field_names?: string[];
  // null means the user has never configured it; apply DEFAULT_ENABLED_CONTACT_FIELDS.
  enabled_contact_fields?: string[] | null;
  // When true, the contact detail page hides empty fields until the user expands them.
  hide_empty_contact_fields?: boolean;
  // The optional tabs of a contact's page that the user switched off.
  hidden_contact_tabs?: string[];
  // The contact marked as the user themself ("me"); null when none is.
  self_contact_id?: number | null;
  // Whether the MCP endpoint answers the user's API tokens. Off by default.
  mcp_enabled?: boolean;
  // Whether the built-in CardDAV server leaves deceased contacts out. Off by default.
  carddav_hide_deceased?: boolean;
  // Country of numbers written without "+". null: never chosen; '': chosen none.
  default_country?: string | null;
}

/**
 * Input for updating a user
 */
export interface UserUpdateInput {
  username?: string;
  email?: string;
  password?: string;
  is_admin?: boolean;
}

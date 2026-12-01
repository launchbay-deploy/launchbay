// Vocabulary shared by every page that shows secrets, so the two do not drift.
// They already had: one page capitalised the scope labels and the other did
// not. See backend/CONTEXT.md for what these words mean.

/** Where a secret lives: see Secret Scope in the glossary. */
export type Scope = 'organization' | 'application_group' | 'application';

/**
 * Scope names as prose, for reading inside a sentence. A table cell that wants
 * them capitalised should say so in CSS rather than keep a second copy.
 */
export const SCOPE_LABELS: Record<Scope, string> = {
  organization: 'organization',
  application_group: 'application group',
  application: 'application',
};

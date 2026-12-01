/**
 * A version's metadata as the text the version form edits.
 *
 * The form saves whatever is in its metadata field, so the field has to start
 * from what the version already carries: starting from `{}` both hides the
 * metadata a version was created with and wipes it on the next save.
 */
export function metadataEditorText(metadata: object | null | undefined): string {
  if (!metadata || Object.keys(metadata).length === 0) return '{}';
  return JSON.stringify(metadata, null, 2);
}

/** How many lines the metadata field needs to show its text without scrolling, within reason. */
export function metadataEditorRows(text: string, min = 5, max = 20): number {
  return Math.min(max, Math.max(min, text.split('\n').length));
}

import { describe, expect, it } from 'vitest';
import { metadataEditorRows, metadataEditorText } from './versionMetadata';

/**
 * What the version form's metadata field starts from when editing. It used to
 * start from `{}` whatever the version carried, which hid the metadata and
 * wiped it on save.
 */
describe('metadataEditorText', () => {
  it('shows the metadata the version already carries', () => {
    const text = metadataEditorText({ gitCommit: 'abc123', build: { number: 7 } });
    expect(JSON.parse(text)).toEqual({ gitCommit: 'abc123', build: { number: 7 } });
  });

  it('puts each key on its own line, so it can be read and edited', () => {
    expect(metadataEditorText({ a: '1', b: '2' })).toBe('{\n  "a": "1",\n  "b": "2"\n}');
  });

  it('is an empty object for a version without metadata', () => {
    expect(metadataEditorText(undefined)).toBe('{}');
    expect(metadataEditorText(null)).toBe('{}');
    expect(metadataEditorText({})).toBe('{}');
  });
});

describe('metadataEditorRows', () => {
  it('keeps the field at its usual height for short metadata', () => {
    expect(metadataEditorRows('{}')).toBe(5);
  });

  it('grows with the metadata, up to a limit', () => {
    expect(metadataEditorRows(Array(8).fill('x').join('\n'))).toBe(8);
    expect(metadataEditorRows(Array(100).fill('x').join('\n'))).toBe(20);
  });
});

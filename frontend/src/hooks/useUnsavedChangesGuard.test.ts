import { describe, expect, it } from 'vitest';
import { leavesPage } from './useUnsavedChangesGuard';

const here = 'https://launchbay.test/orgs/acme/application-groups/g/applications/a/variables';
const click = { button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false };

describe('leavesPage', () => {
  it('is true for a plain click on a link to another page of the app', () => {
    expect(leavesPage({ href: 'https://launchbay.test/orgs/acme/application-groups/g/applications/a/settings' }, here, click)).toBe(true);
  });

  it('is false for a link to this same page', () => {
    expect(leavesPage({ href: here }, here, click)).toBe(false);
    expect(leavesPage({ href: `${here}#top` }, here, click)).toBe(false);
  });

  it('is false when the page stays open: a new tab or window, or a download', () => {
    const settings = 'https://launchbay.test/orgs/acme/settings';
    expect(leavesPage({ href: settings, target: '_blank' }, here, click)).toBe(false);
    expect(leavesPage({ href: settings, download: true }, here, click)).toBe(false);
    expect(leavesPage({ href: settings }, here, { ...click, metaKey: true })).toBe(false);
    expect(leavesPage({ href: settings }, here, { ...click, ctrlKey: true })).toBe(false);
    expect(leavesPage({ href: settings }, here, { ...click, shiftKey: true })).toBe(false);
    expect(leavesPage({ href: settings }, here, { ...click, button: 1 })).toBe(false);
  });

  it('is false for a link to another site, which the browser’s own warning covers', () => {
    expect(leavesPage({ href: 'https://github.com/' }, here, click)).toBe(false);
  });
});

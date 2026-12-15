import { describe, expect, it } from 'vitest';
import { infoLink } from './infoUrl';

/**
 * A version's info URL as a link. The backend only passes http and https
 * addresses, but nothing reaches an href without being checked again here.
 */
describe('infoLink', () => {
  it('links an https or http address, labelled with its host', () => {
    expect(infoLink('https://github.com/acme/shop/pull/7')).toEqual({ href: 'https://github.com/acme/shop/pull/7', label: 'github.com' });
    expect(infoLink('http://ci.example.com:8080/runs/42')).toEqual({ href: 'http://ci.example.com:8080/runs/42', label: 'ci.example.com' });
  });

  it('drops a leading www. from the label', () => {
    expect(infoLink('https://www.example.com/x')?.label).toBe('example.com');
  });

  it('links nothing else', () => {
    for (const url of [undefined, '', 'javascript:alert(1)', 'data:text/html,hi', '/pull/7', '//example.com/x', 'not a url', 'ftp://example.com/x']) {
      expect(infoLink(url), String(url)).toBeUndefined();
    }
  });
});

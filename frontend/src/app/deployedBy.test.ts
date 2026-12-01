import { describe, expect, it } from 'vitest';
import { deployedBy, viaConnectedApp } from './deployedBy';

/**
 * A deploy Claude started for someone is still that person's deploy, but the
 * history has to say it came through Claude.
 */

const alice = { id: 'u1', username: 'alice', name: 'Alice' };
const claude = { id: 'c1', name: 'Claude' };

describe('deployedBy', () => {
  it('names the user who started the deploy', () => {
    expect(deployedBy({ created_by: alice })).toBe('alice');
  });

  it('adds the connected app the user went through', () => {
    expect(deployedBy({ created_by: alice, connected_app: claude })).toBe('alice via Claude');
  });

  it('says API key when no user started it', () => {
    expect(deployedBy({})).toBe('API key');
  });
});

describe('viaConnectedApp', () => {
  it('is null for a deploy made without a connected app', () => {
    expect(viaConnectedApp({ created_by: alice })).toBeNull();
  });

  it('names the connected app', () => {
    expect(viaConnectedApp({ created_by: alice, connected_app: claude })).toBe('via Claude');
  });
});
